# Runbook: `purge-omo-slim-global` — purga global do plugin `oh-my-opencode-slim`

Este runbook explica como executar `scripts/purge-omo-slim-global.sh`, o
que ele faz, o que ele se recusa a fazer, como verificar o resultado e
como reverter manualmente. O script imprime mensagens em inglês; este
documento as explica em português.

Ele complementa — não substitui — o instalador do kit documentado em
[`docs/opencode-global-install.md`](opencode-global-install.md). O
instalador (`orchestra install opencode --global` — na forma fonte, `go
run ./cmd/agentsync install opencode --global`, até você empacotar a CLI
localmente) é
**global-only** (`docs/opencode-global-install.md:17-22`), recusa-se a
rodar quando `OPENCODE_CONFIG`/`OPENCODE_CONFIG_CONTENT` estão definidos
(`:48-51`) e **nunca edita configuração de plugin** — apenas avisa sobre
ela (`:247-254`). Este script cobre exatamente a limpeza que o instalador
deliberadamente não faz: remover do root global as referências ativas ao
plugin `oh-my-opencode-slim` e tirar de circulação os diretórios com
esse nome exato. Conflitos do instalador com agents/skills antigos
herdados de uma configuração omo-slim permanecem **manuais**
(`:221-239`), como documentado. As referências de linha a arquivo são as
vigentes quando este runbook foi escrito.

## Escopo exato

O script só lê e escreve no **root global do OpenCode**:

- `$XDG_CONFIG_HOME/opencode` quando `XDG_CONFIG_HOME` está definido com
  um **caminho absoluto** (valor relativo é recusado); senão
  `~/.config/opencode` — a mesma regra de resolução do instalador
  (`internal/opencodeinstall/config.go:47-58`).
- Ele se **recusa** a rodar se `OPENCODE_CONFIG` ou
  `OPENCODE_CONFIG_CONTENT` estiverem definidos com valor não vazio
  (mesma recusa do instalador: `internal/opencodeinstall/config.go:20-33`).

Ele remove, com casamento **exato** de nome — nunca substring, nunca
"parecido":

- chaves do objeto top-level `"plugin"` iguais a `oh-my-opencode-slim` ou
  `oh-my-opencode-slim@<versão>` cujo valor não seja o literal `false`;
- elementos do array top-level `"plugins"` iguais a `oh-my-opencode-slim`
  ou `oh-my-opencode-slim@<versão>`;
- diretórios **diretamente** sob `<root>/plugins/` cujo nome base case
  exatamente um dos padrões acima (movidos para quarentena, nunca
  apagados).

Se o objeto/array ficar vazio após as remoções, a chave inteira
(`"plugin"`/`"plugins"`) sai do config; se sobrar qualquer outra entrada,
ela é preservada.

Ele **nunca** toca:

- `agents/`, `skills/`, outros plugins e outros nomes — incluindo o
  `oh-my-opencode` **sem** `-slim`, que é um plugin diferente;
- qualquer outra chave do config global (`default_agent`, `agents`,
  `$schema`, políticas de permissão etc.);
- configuração de **projeto** `.opencode/` — a entrada negativa em
  `.opencode/opencode.jsonc:4` **deste repositório** é escopo de projeto
  e permanece intocada (o instalador também apenas avisa sobre overrides
  de projeto: `docs/opencode-global-install.md:258-268`);
- subdiretórios de `plugins/` (ex.: um hipotético
  `plugins/node_modules/...`) — sem casamento no nível do topo, nada é
  movido; revise manualmente se suspeitar de instalação aninhada;
- um eventual diretório legado `plugin/` (singular): apenas reportado
  como nota.

## Como executar

A partir do clone do repositório (o script não depende de `chmod +x`;
ele é invocado através de `sh`):

```sh
sh scripts/purge-omo-slim-global.sh --dry-run
sh scripts/purge-omo-slim-global.sh
```

1. **Pré-requisitos:** `python3`, `mktemp` e `awk` no `PATH` (o script
   verifica e recusa se faltar qualquer um); um terminal interativo —
   execução via pipe/CI falha fechada, sem escrever nada.
2. Rode primeiro com `--dry-run`: imprime o plano completo (root, config,
   referências a remover, entradas preservadas, diretórios a quarentenar,
   caminhos de backup e quarentena) e **nada escreve** — nem backup.
3. Rode sem flag para aplicar. O plano é reimpresso, seguido do pedido de
   confirmação `Proceed with the purge described above? [y/N]`. Responda
   `y` ou `yes` para prosseguir; qualquer outra coisa aborta sem mudar
   nada.
4. Guarde os dois caminhos impressos no resumo final (backup e
   quarentena) — são eles que você usa para verificar e reverter.

Não há wiring de Makefile, hooks, CI ou testes: nada aqui roda
automaticamente; a execução é sempre sua, manual.

## O que o script faz, em ordem

1. **Preflight sem mutação:** coleta todas as razões de recusa de uma
   vez (como o instalador faz em `internal/opencodeinstall/install.go`) e
   só imprime o plano se nenhuma existir.
2. **Plano impresso** com tudo que será mudado e tudo que ficará
   intocado.
3. **`--dry-run` para aqui** (código 0).
4. **Confirmação interativa** (falha fechada sem TTY).
5. **Backup completo do root**, copiado para FORA do root, criado com
   nome exclusivo (`opencode.purge-omo-slim.backup.<stamp>.<n>` junto ao
   root) **antes de qualquer mutação**; o script nunca o apaga. O backup
   é **privado**: todo o script roda sob `umask 077` (nem o programa
   python extraído fica legível para outros usuários), os arquivos
   guardam seus modos originais, mas os diretórios da cópia — o
   diretório do backup inclusive — são criados e mantidos restritos a
   `0700`, de modo que um root permissivo (ex. `0755`) nunca transforma
   a cópia em algo legível por outros usuários. Symlinks dentro do root
   são recriados como links no backup — nunca seguidos (sem traversal).
6. **Quarentena:** os diretórios com nome exato são **movidos** (rename,
   não cópia) para `opencode.purge-omo-slim.quarantine.<stamp>.<n>/plugins/`,
   também fora do root, **separado do backup**.
7. **Config reescrito por último:** releitura byte a byte para provar que
   o arquivo não mudou desde o preflight; escrita atômica (arquivo
   temporário único + rename), preservando o nome e o modo do arquivo.
   Falha em qualquer ponto daqui rola de volta os renames já feitos e
   **sempre preserva o backup**.

## Recusas e o que fazer manualmente

O script falha em dois momentos distintos, e vale distingui-los:

- **Recusa de preflight** — acontece **antes** de qualquer mutação: nada
  é escrito, nada é movido, nenhum backup é criado. Toda a tabela abaixo
  é de recusas de preflight.
- **Falha em tempo de execução** — pode acontecer **depois** de o backup
  completo já ter sido criado e de diretórios já terem sido movidos para
  a quarentena (por exemplo, o config mudou no disco entre o preflight e
  a reescrita, ou uma escrita falhou no meio do caminho). Nesse caso o
  script rola de volta, no melhor esforço, os moves que fez, **sempre
  preserva o backup completo** e imprime exatamente o que restou para
  revisão manual — a recuperação está na seção "Rollback manual".

| Mensagem do script (resumo) | Causa | Ação manual |
| --- | --- | --- |
| `OPENCODE_CONFIG ... is set` | OpenCode leria config de outro lugar | `unset OPENCODE_CONFIG OPENCODE_CONFIG_CONTENT` e rode de novo |
| `XDG_CONFIG_HOME is set but is not an absolute path` | caminho relativo | defina um caminho absoluto ou desative a variável |
| `global root ... does not exist` | não há root global | nada a purgar; confira `XDG_CONFIG_HOME`/`HOME` se esperava um |
| `global root ... is a symbolic link` / `is not a directory` | root inseguro | resolva o link/caminho manualmente |
| `both opencode.json and opencode.jsonc exist` | config duplo, ambíguo | mantenha exatamente um (apague o outro) e rode de novo |
| `global config ... is a symbolic link` | nunca escreve por link | substitua o link por arquivo real |
| `is JSONC with comments or trailing commas` | o script **nunca** reescreve comentários silenciosamente | remova comentários/vírgulas finais à mão (ou converta o arquivo para JSON puro) e rode de novo |
| `is not valid JSON` | config ilegível | corrija o arquivo à mão |
| `the top-level "plugin" entry is not an object` / `"plugins" is not an array` | forma inesperada | revise o config à mão; o script não adivinha schema |
| `plugins ... is a symbolic link` / `is not a directory` | diretório de plugins inseguro | trate o link manualmente |
| `stdin is not an interactive terminal` | pipe/CI | rode de um terminal; `--dry-run` para pré-visualizar |

Notas que **não** param a execução (impressas no plano e no resumo): uma
entrada com nome omo-slim em `plugins/` que não pôde ser inspecionada,
ou que é symlink, ou que não é um diretório — nenhuma delas é movida;
revisão manual. Também vira nota a existência de um diretório legado
`plugin/` (singular), que nunca é tocado.

## Entradas de desativação são preservadas (decisão de segurança)

O script **nunca remove automaticamente** as entradas que desligam o
plugin:

- elemento `"-oh-my-opencode-slim"` (ou `"-oh-my-opencode-slim@<versão>"`)
  no array `"plugins"`;
- chave `"oh-my-opencode-slim"` com valor literal `false` no objeto
  `"plugin"`.

**Por quê:** uma entrada negativa é a *trava* que mantém o plugin
desligado. Se o plugin ainda puder ser resolvido de outra fonte — cache,
registry, outro config global — remover a trava poderia **reativar** o
que você queria purgar. O script então preserva a entrada, imprime o
motivo e deixa a decisão para você, que é a única pessoa que pode
confirmar que nenhuma outra fonte pode reativar o plugin. Esse é o
mesmo princípio do instalador: relatar o que não pode decidir sozinho,
em vez de decidir (`internal/opencodeinstall/config.go:229-261`).

**Remoção manual (opcional):** só depois de confirmar que o plugin não é
mais resolvível, edite o config à mão (remova o `"-oh..."` do array ou a
chave com `false`) e rode `sh scripts/purge-omo-slim-global.sh --dry-run`
para conferir o estado.

> **Nota de histórico (proposta superada):** uma versão de script inline
> proposta anteriormente para esta mesma limpeza removeria **também** as
> entradas de desativação e moveria os diretórios originais para **dentro**
> da cópia completa do backup, o que duplicava caminhos aninhados. Essa
> proposta foi **superada** nestes dois pontos de segurança: o script
> deste runbook **preserva** entradas de desativação e usa uma
> **quarentena separada** do backup congelado. Não execute mais nada da
> proposta antiga.

## Backup e quarentena (e por que separados)

- **Backup** — `~/.config/opencode.purge-omo-slim.backup.<stamp>.<n>`
  (ou o equivalente junto ao seu root): cópia completa do root, feita
  **antes** de qualquer mutação, **privada por decisão**: o diretório do
  backup e todos os diretórios dentro dele ficam restritos a `0700` — o
  backup **não** reproduz o modo do root (um root `0755` não vira um
  backup `0755`) — enquanto os **arquivos** mantêm seus modos originais
  e symlinks são recriados como links (nunca seguidos). O script
  **nunca** apaga esse backup — em sucesso ou em falha ele permanece.
  Apague-o você mesmo quando estiver satisfeito. Ao restaurar
  **diretórios** de lá, reconcilie os modos manualmente; na restauração
  de **arquivos**, um `cp -p` já devolve o modo original do arquivo.
- **Quarantena** — `~/.config/opencode.purge-omo-slim.quarantine.<stamp>.<n>/plugins/`:
  recebe os diretórios do plugin **movidos** (rename) para fora do root.
  Como a quarentena começa vazia e fica ao lado do root (nunca dentro do
  backup), não existe o bug da proposta anterior: mover originais para
  dentro da cópia de backup gerava caminhos duplicados aninhados. Aqui o
  backup é congelado; a quarentena é o destino único dos moves.
- O backup também contém os diretórios originais (é uma foto do estado
  pré-mudança), então depois da purga você tem **duas vias** de recuperação.

## Verificação e idempotência

- Rode `sh scripts/purge-omo-slim-global.sh --dry-run` de novo: deve
  imprimir `Nothing to do` (ou, se restarem entradas de desativação,
  `Nothing to change` com elas listadas como preservadas).
- Uma segunda execução completa também não cria backup novo quando não
  há nada a fazer.
- Inspecione manualmente, se quiser: o config global (referências
  omo-slim ativas fora) e a `<root>/plugins/` (sem os diretórios
  movidos).

## Rollback manual

O script não tem flag de rollback: a reversão é manual, a partir das
duas vias impressas no resumo.

1. **Config:** restaure do backup congelado (preserve o modo com `-p`):
   ```sh
   cp -p "<backup>/opencode.json"  "<root>/opencode.json"
   # ou, se o seu config for .jsonc:
   cp -p "<backup>/opencode.jsonc" "<root>/opencode.jsonc"
   ```
2. **Diretórios do plugin:** devolva da quarentena:
   ```sh
   mv "<quarantine>/plugins/oh-my-opencode-slim" "<root>/plugins/"
   ```
3. **Root inteiro:** não existe comando genérico de restauração completa
   — de propósito. Um comando que apaga o root e copia o backup por cima
   seria destrutivo e irreversível, e há um motivo pior: se você já
   reinstalou o kit, o root atual contém material que a foto pré-purga
   não tem — os cinco agentes (incluindo o `maestro`), as quatro skills
   e o config com `default_agent` — e uma restauração às cegas os
   destruiria. Restaurar o root inteiro é uma **reconciliação manual e
   deliberada**: abra o backup congelado e o root atual lado a lado e
   decida, item a item, o que volta. Os passos 1 e 2 acima cobrem tudo
   o que este script mudou; nada que ele não mudou precisa de
   restauração.

## Depois da purga: reinstalar o kit do repositório

Com o root limpo das referências omo-slim, o caminho de reinstalação do
kit é o documentado em `docs/opencode-global-install.md`:

```sh
orchestra validate
orchestra install opencode --global --dry-run
orchestra install opencode --global
```

Até você empacotar a CLI localmente, as formas fonte equivalentes (a
partir da raiz do repo) são `go run ./cmd/agentsync validate`, `go run
./cmd/agentsync install opencode --global --dry-run` e `go run
./cmd/agentsync install opencode --global`.

- O `validate` confirma que o kit está íntegro; o `--dry-run` é o
  *preview interativo completo* (mesmos prompts de modelo, nada escrito);
  o comando final instala de verdade.
- Lembre: o instalador **recusa** se encontrar conflitos remanescentes
  (agents/skills antigos, config que define agentes com os mesmos IDs —
  `docs/opencode-global-install.md:221-239`). Esses conflitos herdados de
  uma configuração omo-slim são **manuais por design**: limpe-os você mesmo
  e rode de novo.
- **Estes comandos não foram executados nem verificados** por quem
  escreveu este runbook — nem o script, nem qualquer comando `go`. Tudo
  aqui foi escrito a partir da leitura do código e da documentação; a
  execução e a verificação são suas.

## Limitações conhecidas

- **Mover os diretórios nomeados não é desinstalação garantida:** o
  plugin pode ser entregue por cache, registry ou outra configuração
  global que este script não enxerga. A purga remove as referências
  ativas e os diretórios exatos **no root alvo**; nada além disso.
- **Instalações aninhadas** (ex.: `plugins/node_modules/...`) não são
  tocadas — o script só casa nomes no topo de `plugins/`. Revise
  manualmente se suspeitar delas.
- **Conflitos com agents/skills antigos permanecem manuais** para o
  instalador (`docs/opencode-global-install.md:221-239`); este script não
  remove `agents/` nem `skills/`.
- **Nomes parecidos nunca são tocados:** `oh-my-opencode` (sem `-slim`)
  e qualquer nome que apenas *contenha* o padrão ficam intocados; só
  casamento exato, com `@<versão>` opcional, conta. Versões com sintaxe
  exótica (espaços, segundo `@`) não casam — trate à mão.
- **Reescrita do config normaliza formatação:** indentação vira 2 espaços
  e números podem ser re-renderizados (ex.: `0.10` → `0.1`); chaves,
  ordem e valores são preservados; o backup guarda o original byte a
  byte.
- **JSONC com comentários/vírgulas finais é recusado** (não reescrito
  silenciosamente) — limpe o arquivo à mão antes.
- **O backup não reproduz modos de diretório:** os diretórios da cópia
  ficam `0700` (privados) em vez do modo original — de propósito, para
  nunca expor um config global sensível através de ancestral
  permissivo; restaurar um diretório do backup exige reconciliar os
  modos à mão.
- Um `plugins/` vazio pode restar após os moves; removê-lo é opcional e
  manual (o script apenas sugere).
- O script não percorre diretórios pai do projeto nem configs de
  projeto — `OPENCODE_CONFIG`/`OPENCODE_CONFIG_CONTENT` definidos o fazem
  recuar antes de qualquer leitura adicional.

## Códigos de saída

| Código | Significado |
| --- | --- |
| `0` | sucesso; nada a fazer (idempotente); ou preview `--dry-run` limpo |
| `1` | recusado por segurança, ou falha (o backup completo, se chegou a ser criado, **sempre** é preservado; moves já feitos são rolados de volta no melhor esforço) |
| `2` | erro de uso (flag desconhecida) |

