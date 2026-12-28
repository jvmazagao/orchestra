# opencode-subagent-sidebar (plugin experimental do OpenCode — demonstração NÃO ao vivo)

> **⚠️ EXPERIMENTAL — demonstração NÃO ao vivo, sem paridade com o omo-slim.**
> Este plugin foi escrito a partir da documentação pública de plugins do
> OpenCode v2 (`@opencode/plugin/tui`: `Plugin.define`, `context.ui.slot`,
> `context.data.session.{list,get,root,family,status}`). A superfície foi
> **parcialmente** verificada no código-fonte da tag 2.5.0: o que esta
> pesquisa confirmou nessa tag é `SessionInfo.time.busy?`/`idle?` (epoch
> ms — início da execução mais recente e fim da anterior; `idle` fica
> ausente até uma execução terminar) e que `time.created` **não** é início
> de execução; `SessionInfo.agent` e `parentID` ainda vêm de tipos gerados
> da era 2.2.5, não confirmados nessa tag. Se a sua build divergir, o
> painel mostra `(sem dados)` / `?` — e filhos `running` sem
> `time.busy` utilizável ficam sem duração, com a nota
> `(tempo indisponível)` —
> ele nunca inventa linhas — e a remoção é reversível (seção
> *Desinstalação*).
>
> **Não é um painel de status ao vivo garantido e não substitui o
> omo-slim.** Enquanto montada, cada superfície mantém um **timer de
> snapshot de 1s** (`REFRESH_MS` = 1000) que **relê as APIs de sessão a
> cada segundo** (`session.{root,get,family,list,status}`) e recalcula
> tudo do zero — o snapshot **não depende só dos redesenhos que o host
> disparar por conta própria**. Mas **nenhuma garantia de dados ao vivo
> ou atômicos acompanha isso**: as leituras são síncronas e best-effort
> (promises contam como indisponíveis), separadas por chamada e **não
> atômicas** (o `status` e o tempo de um mesmo filho podem ficar
> mutuamente defasados), e a tela só acompanha o recálculo se a sua
> build aplicar updates reativos ao slot montado — **não verificado em
> runtime nenhum**. O painel **pode nunca mostrar os subagentes, mesmo
> com eles em execução**, e não deve ser tratado como acompanhamento de
> execução. Nenhuma API foi inventada para parecer "ao vivo".
>
> Duas superfícies, reconciliadas: (1) o **resumo no sidebar** — seção
> `Orchestra` **colapsável estilo MCP** (cabeçalho clicável `▸`/`▾`; o
> clique alterna SÓ o resumo local) com a sessão raiz, UMA linha
> agregada por família de agente observada (ex.: `builder running 3`)
> e, **sob cada grupo, uma sublista com uma linha por filho `running`
> observado** (ordinais sintéticos `builder-1`, `builder-2`, …,
> indentados, **com a duração do próprio filho**) — clique na linha do
> grupo: **1 execução rodando → navega para ela** (com rota presente),
> **2+ → alterna a sublista** (chevron `▾`/`▸` no rótulo do grupo),
> **zero → sem clique**; clique numa linha de filho abre a sessão dela
> no mesmo TUI e **nunca fecha painel nenhum** — e (2) o **painel de
> detalhes** — aberto/fechado pelo comando explícito `/orchestra`, a
> mesma árvore com indentação maior, onde um clique de navegação (numa
> linha de filho ou na linha de grupo com um único filho `running`)
> **fecha o painel próprio se a invocação síncrona de `navigate` não
> lançar** — o retorno do host (inclusive uma promise) é
> **descartado**: rejeição assíncrona **não é aguardada** e
> não impede o fechamento (contrato público confirmado na tag v2.5.0:
> `context.ui.router.navigate({ type: "session", sessionID })`,
> feature-detected — sem rota, as linhas de navegação ficam
> informativas, sem affordance falsa, sem handler; o toggle de
> sublista dos grupos com 2+ não depende de rota). Indicadores
> `running` **animam de forma
> COSMÉTICA** com base no último status observado (frames braille,
> cadência de **100ms por frame** — `FRAME_MS` = 100 —, um único timer
> de frames por superfície montada, só enquanto a superfície mostra
> algo `running`) — **não são prova de execução ao vivo**, e **o risco
> de flicker NÃO é reivindicado como mitigado** (houve um relato de
> flicker excessivo e nada aqui afirma que ele sumiu; o timer de
> snapshot de 1s também redesenha o corpo a cada varredura aplicada).
> `idle`/zero fica no `•` cinza estático; desconhecido é `?`
> (warning), nunca animado. Nada de ESC/q/Enter/hover é prometido:
> fechar é `/orchestra` — a linha de fechar só é desenhada quando um
> caminho real existe (o comando **feature-detected** ou o `close` do
> painel) e o texto dela nomeia o caminho que funciona.
>
> Antes de instalar, confirme: `opencode --version` deve imprimir uma
> versão **v2** (`2.x`) — não é exigido exatamente `2.5.0`: cada leitura é
> feature-detected e degrada honestamente. Durações por filho `running`
> exigem uma build que exponha `SessionInfo.time.busy` (epoch ms — lido
> como número cru, `Date` ou o registro `DateTime.Utc` do Effect
> (`epochMilliseconds`) que a tag 2.5.0 entrega; a v2.0.0 não fornece
> `busy`, e o painel então mostra só `running` com a nota
> `(tempo indisponível)`). `time.idle` é
> **opcional** na leitura: **ausente** (primeira execução), o decorrido é
> calculado a partir do `busy` do mesmo jeito; **presente**, um `busy`
> anterior ou igual ao `idle` é rejeitado como execução já encerrada.
> `time.created` **nunca** é usado como início. Compatibilidade
> universal entre versões v2 **não** é prometida.

Pedido original: "eu gostaria que ficasse no sidebar como o omo-slim" —
instalação **global**, plugin **experimental**, escolhidos explicitamente.
Pedido seguinte: "mostrar todos os agentes da família como o maestro na
sessão, e sempre matar os que são temporário", esclarecido como: a
entidade é UMA por agente ("builder running 3", filhos `- builder-1` …
`- builder-n`); quando o filho termina, ele sai da lista e o contador
volta a 0. A metade "sempre matar os temporários" **não é atendida e
não é implementada**: a v2.5.0 não expõe sinal reativo de conclusão nem
transação segura de exclusão/arquivamento, então a opção escolhida foi
**UI agrupada sem apagar** — o plugin é somente-leitura e **nunca
apaga, encerra nem arquiva nenhuma sessão**. O pedido de **status ao
vivo não é atendido** (ver banner acima); o que existe é o painel
honesto e limitado descrito abaixo.

Pedido seguinte: tempos de execução por filho `running` — esclarecido
pelo usuário como **fallback honesto para qualquer v2**: mostrar a
duração quando houver um sinal de tempo **confiável** e, caso contrário,
manter só `running` com uma nota de tempo indisponível, sem prometer
tempo em toda a v2. A regra final **na época** era a **segurança
estrita** (histórico — superado pela substituição literal adiante):
duração somente com `time.busy` **e** `time.idle` finitos presentes,
`busy > idle` e status `running` — logo, a **primeira execução ficava
sem tempo por escolha fail-closed** (o `idle` só existe depois que uma
execução termina), e a v2.0.0 (sem `busy`) nunca mostra duração.
`time.created` **nunca** substitui o início (sugestão rejeitada). Pedido de UI seguinte:
uma "área chamada Orchestra, dropdown opcional" — reconciliado então como
**título fixo `Orchestra` no cabeçalho, SEM dropdown e SEM interação**
(**histórico — superado depois** pelo cabeçalho colapsável estilo MCP;
ver o parágrafo adiante): na época não havia interação documentada para
slots de sidebar, e nenhum controle falsamente clicável foi desenhado
(também sem chevron — um "▾" poderia sugerir recorte/colapso; a seção
estava sempre aberta).
Pedido seguinte: "a linhas tem que ser uma só faça isso ser uma div de
tamanho 100% com space between", depois "de display grid" —
reconciliado, por escolha explícita do usuário, como o **equivalente
nativo TUI**:
UMA linha por item, `<box>` horizontal na largura total com rótulo à
esquerda/status à direita (divs HTML e CSS grid **não existem** no
slot `sidebar.content` do OpenCode v2; as props são Yoga do
`@opentui/solid`, não CSS). Na mesma mudança, removidas a pedido as
linhas visíveis `(nenhum running observado)` e `(atualiza ao
redesenhar)` — sem nenhuma nota nova no lugar delas; o aviso de
snapshot (não ao vivo) continua no banner e em *Limitações
conhecidas*.

Pedidos seguintes (histórico — parcialmente superado pela substituição
literal adiante; na época superava os trechos históricos acima):
cabeçalho **colapsável estilo MCP nativo** — o "sem chevron/sem
interação" virou histórico: o chevron virou REAL (`▸`/`▾`; clique
alterna SÓ o resumo local; na tag v2.5.0 o host entrega cliques no
slot, como a sidebar MCP nativa prova). **Indicadores animados por
linha ativa** — o "sem glifo/nada de spinner" acima virou histórico:
`running` observado anima frames braille no tom success do tema (na
época, fallback estático `●` verde quando a build não aplica updates),
`idle` fica no `●` cinza, desconhecido no `?` — sempre cosmético, na
época sem polling. Linhas de papel **planas, no mesmo nível do
maestro** — o "sem filhos no sidebar" da época (filhos `- builder-N` e
durações vivendo somente no painel de detalhes, comando `/orchestra`)
virou **histórico SUPERADO** pelo pedido seguinte: as linhas de PAPEL
continuaram planas e não clicáveis, mas os filhos `running` observados
passaram a aparecer também no sidebar expandido, INDENTADOS sob cada
papel ativo (sem duração — as durações continuaram só no painel). E,
por contrato público confirmado na tag v2.5.0: **clicar num filho no
painel de detalhes abre a sessão dele no mesmo TUI**
(`ui.router.navigate`) — o ID bruto é usado APENAS internamente, nunca
exibido nem logado.

Pedido seguinte (histórico — superado pela substituição literal
adiante; na época superava o "sem filhos no sidebar"
acima): "Um problema na uia, o ranger não me mostra embaixo quais
deles estão executando" / "ele tem que mostrar". Reconciliado na época: o
**resumo do sidebar expandido** passou a mostrar, imediatamente abaixo
de cada papel ATIVO, UMA linha de filho por membro `running`
**observado** — `  - ranger-1`, ordinal sintético, `running` à
direita, glifo animado, **sem duração** (durações por filho ficaram
somente no painel de detalhes); papel zerado ficou **sem** linhas
de filho e `idle` nunca ganhou linha. Cada linha de filho do sidebar
era **clicável com rota presente** (o mesmo contrato público
`ui.router.navigate`; o clique abria a sessão do filho no mesmo TUI e
**nunca fechava** o painel de detalhes nem nenhum outro painel; sem
rota ou sem ID verificado, a linha ficava informativa, sem
affordance falsa). Nada de "atualmente executando" era inventado: as
linhas marcavam apenas o **último status observado** no snapshot — o
aviso de que nada é ao vivo continua valendo (banner acima).

**Substituição literal pelo usuário (histórico — superado pela edição
final adiante; na época era o estado mais recente):** o usuário
substituiu manualmente `plugins/opencode-subagent-sidebar/tui.tsx` por
um trecho fornecido literal; na época, o código-fonte deste repo era
esse trecho, e este manual passou a descrever o comportamento dele. O
que a
substituição mudou em relação à narrativa histórica acima: o
**sidebar voltou a mostrar só raiz + grupos agregados** — as linhas de
filho do sidebar e o clique nelas são **histórico** (quem executa é
visível por família no sidebar e por filho apenas no painel de
detalhes); a **duração passou a usar `time.busy` mesmo sem
`time.idle`** — a primeira execução mostra tempo, e `busy <= idle` só
é rejeitado quando o `idle` existe (o "busy E idle estritos" é
histórico); o snapshot ganhou **um timer de 1s (`REFRESH_MS` = 1000)
que relê as APIs de sessão a cada segundo enquanto montado** — o "sem
polling / só quando o host redesenha" é histórico; os frames braille
passaram a rodar a **100ms (`FRAME_MS` = 100)** — o "250ms moderado" é
histórico, e **nenhuma mitigação de flicker é reivindicada**; e o
clique num filho **fecha o painel próprio se a invocação síncrona de
`navigate` não lançar** — o "espera a promise cumprir" é histórico: o
retorno do host é descartado e rejeição assíncrona não é aguardada.

**Edição final confirmada pelo usuário (o estado MAIS recente — supera
qualquer trecho acima que conflitar):** o usuário confirmou o
`tui.tsx` atual deste repo como final ("está pronto"); este manual
descreve o comportamento dele. O que a edição final mudou em relação à
substituição literal acima: o **sidebar voltou a mostrar as linhas de
filho** — uma sublista sob cada grupo, indentada, uma linha por
execução `running` observada (`builder-1`, `builder-2`, …) e **com a
duração do próprio filho** (as durações existem nas DUAS superfícies,
não só no painel); o **clique na linha do grupo** ganhou semântica
explícita — 1 execução rodando navega para ela (com rota presente),
2+ alterna a sublista (chevron `▾`/`▸` no rótulo, estado local por
superfície), zero não clica; **cliques no sidebar nunca fecham painel
nenhum** (o fechamento síncrono continua sendo só dos cliques de
navegação no painel de detalhes); o glifo de `idle`/zero virou o ponto
`•` (U+2022, que desenha menor que o `●`); e a leitura de
`time.busy`/`idle` passou a decodificar também o registro
`DateTime.Utc` do Effect (`epochMilliseconds`) que a v2.5.0 entrega,
além de número cru e `Date`. O timer de snapshot de 1s, os frames de
100ms sem mitigação de flicker reivindicada, a duração via `busy`
(com `idle` opcional) e o fechamento síncrono do painel seguem como
na substituição literal acima.

## O que faz

Duas superfícies somente-leitura, no estilo visual da seção nativa de
MCP do OpenCode — **cada item é UMA linha nativa** (um `<box>`
horizontal na **largura total disponível**, `width="100%"`, rótulo à
esquerda e status à direita, `justifyContent="space-between"` — props
Yoga aceitas pelo `@opentui/solid` 0.9.13, o equivalente nativo do
"div 100% com space between" pedido; divs HTML e CSS grid não existem
nos slots) e **cores vindas do tema do host** (no painel de detalhes há
linhas em branco após o título e antes da linha de fechar; o sidebar
renderiza contíguo, sem linhas em branco):

1. **Resumo no sidebar** (slot `sidebar.content`) — a seção
   **colapsável `Orchestra`**: o cabeçalho `▸ Orchestra [N ativos]`
   (fechado) / `▾ Orchestra` (aberto) é clicável e alterna **só o
   resumo local** — nunca o painel de detalhes. Aberto, o corpo é
   **raiz + UMA linha agregada por família de agente observada**
   (raiz primeiro; grupos na ordem da lista fixa, ativos e zerados
   juntos no mesmo nível, **sem linha em branco** entre eles) e,
   **sob cada grupo, uma sublista com uma linha por filho `running`
   observado** (`builder-1`, `builder-2`, …; indentadas, com a
   **duração do próprio filho**) mais as notas honestas. Cliques: o
   **cabeçalho** alterna a seção; a **linha do grupo** com UMA
   execução rodando **navega para a sessão dela** (só com rota
   presente), com 2+ **alterna a sublista** (chevron `▾`/`▸` no
   rótulo; padrão aberto) e com zero **não clica**; a **linha de
   filho** navega para a sessão do filho (só com rota) — **nenhum
   clique no sidebar fecha painel nenhum**. Sem rota, só a navegação
   fica indisponível: o toggle de sublista dos grupos com 2+ segue
   clicável; as linhas de navegação ficam informativas, sem handler,
   sem affordance falsa.
2. **Painel de detalhes** (slot `session.panel`, nome
   `orchestra.details`) — aberto/fechado **apenas pelo comando
   explícito `/orchestra`** (palette + slash; toggle com escopo do
   plugin via `ui.panel.current()/open()/close()`, envolto em `safe` —
   erros do host são engolidos, sem crash). Mostra a mesma árvore com
   indentação maior (grupos indentados sob a raiz): raiz, um grupo por
   agente verificado e **uma linha por filho `running` observado**
   (`builder-1`, `builder-2`, …; ordinais sintéticos, nunca IDs
   brutos), cada uma com o **seu próprio tempo decorrido** quando
   `time.busy` é utilizável (`running 1m04s`, recalculado a cada
   varredura de 1s enquanto montado; sem sinal, só `running` + a nota
   `(tempo indisponível)`). Os cliques de grupo seguem a mesma
   semântica do sidebar (1 navega, 2+ alterna, zero não clica);
   **clicar numa linha de filho abre a sessão daquele filho no mesmo
   TUI** (contrato público `ui.router.navigate({ type: "session",
   sessionID })`, confirmado na tag v2.5.0; feature-detected — sem
   rota, a linha fica informativa, sem handler) e, no painel, qualquer
   clique de navegação **fecha o painel próprio se a invocação
   síncrona de `navigate` não lançar** — o retorno do host (inclusive
   uma promise) é descartado; **rejeição assíncrona não é aguardada** e
   não impede o fechamento. A dica `(clique num filho…)` só é
   desenhada com rota presente E algo `running` observado. Fechar:
   `/orchestra` de novo (o painel só abre por esse comando);
   a linha de fechar é desenhada **apenas** quando o comando foi
   **feature-detected** **ou** o host entrega o `close` do painel — e
   o texto nomeia o caminho que funciona (`(fechar: /orchestra)`; só
   com `close`, `(fechar: clique nesta linha)`); sem nenhum dos dois,
   nenhuma linha de fechar existe — **ESC/q não é prometido**.
   Exemplos ilustrativos:

```text
SIDEBAR — raiz + grupos + filhos running sob cada grupo
       (cabeçalho alterna a seção; grupo com 1 filho: clique navega;
        com 2+: alterna a sublista; zero: sem clique; nada fecha painel)
▾ Orchestra                [3+ ativos]
maestro                         idle
builder ▾                running 3+
    builder-1     running 1m04s
    builder-2       running 0s
    builder-3          running
researcher                running 0+
  2 ? (status indisponível)
  (tempo indisponível)

PAINEL DE DETALHES — via /orchestra (mesma árvore, indentação maior)
Orchestra (detalhes)      [3+ ativos]

maestro                         idle
  builder ▾              running 3+
      builder-1     running 1m04s   ← clicável com rota presente: abre
      builder-2       running 0s      a sessão do filho no mesmo TUI;
      builder-3          running     o painel fecha se a invocação
  researcher           running 0+     síncrona de navigate não lançar
  2 ? (status indisponível)
  (tempo indisponível)

(clique num filho para abrir a sessão dele)
(fechar: /orchestra)
```

- **Título** `Orchestra` com `[N ativos]` **à direita**: N = filhos com
  status `running` observados no snapshot
  (soma dos contadores dos grupos). `[N+]` quando a varredura foi
  cortada **ou** qualquer status observado estava indisponível (N é um
  mínimo conhecido, nunca o total exato — inclusive `0+`: um filho
  ilegível pode estar `running`); `[?]` quando a família não pôde ser
  determinada (o mesmo estado do `(sem dados)`). No SIDEBAR o título é
  o **cabeçalho colapsável estilo MCP**: `▸` fechado, `▾` aberto, e o
  clique alterna **SÓ o resumo local** (na tag v2.5.0 o host entrega
  cliques no slot, como a sidebar MCP nativa prova; o estado de
  colapso é um **signal local** dentro do componente montado — padrão
  aberto, sem leitura/escrita de storage e **sem persistência entre
  reinícios prometida**; builds v2 mais antigas podem mostrar o
  chevron sem clique funcional — documentado, não detectável). No
  PAINEL o título é fixo (`Orchestra (detalhes)`) — o painel não
  colapsa.
- **Indicadores por linha — cosméticos, honestos**: `running` observado
  desenha frames braille de **uma célula** no tom `success` do tema
  (raiz, grupos com `running > 0` e cada linha de filho — no painel e
  no sidebar aberto), animados por **um único timer de frames por
  superfície montada** que existe SÓ enquanto a superfície mostra
  alguma linha `running` observada — no sidebar, aberto E com algo
  `running`; no painel, com algo `running` — parado ao
  colapsar/fechar/desmontar
  (`createSignal`/`createEffect`/`onCleanup` do `solid-js`, dentro do
  componente montado; **nunca** no callback de slot não-rastreado). O
  tick de frames **nunca re-lê dados** — só troca o glifo; a animação
  **não é prova de execução ao vivo**. **Cadência de 100ms por frame
  (`FRAME_MS` = 100)**. **O risco de flicker NÃO é reivindicado como
  mitigado**: houve um relato de flicker excessivo quando um agente
  começa a rodar, e **quanto o host repinta por atualização de signal
  NÃO é verificado em build nenhuma** — além disso, o **timer de
  snapshot (1s)** redesenha o corpo inteiro a cada varredura aplicada,
  o que também pode contribuir; se o flicker incomodar no seu runtime,
  a animação é o primeiro candidato a remover (verificação sua —
  seção *Verificação*, item 4). `idle`/zero → `•` estático no tom
  `muted`. Desconhecido → `?` no tom `warning` — a raiz com `?` e
  qualquer status desconhecido **nunca animam**. Fallback honesto:
  numa build cujo slot não aplica updates reativos, o glifo `running`
  fica **num frame braille estático** (o frame 0 é `⠋`) — nada finge
  girar; o `•` é só de `idle`/zero. O **status
  literal sempre permanece à direita** (legível em monocromático; cor
  e movimento nunca são o único sinal). O `<spinner>` nativo do host
  **não é API de plugin** e não é usado; o `onAnimationTick` do
  OpenTUI (documentado em 0.9.17) **não é assumido** no runtime v2.5.0.
- **Raiz**: a PRIMEIRA linha de dados, plana (no sidebar, no mesmo
  nível de todo o resto). Rótulo exato **somente** se o agente da raiz
  for legível e estiver na lista fixa
  (maestro/ranger/designer/builder/scout/researcher/validator/sentinel); em
  todo outro caso o
  neutro `sessao`, sem palpites. `scout` entra na lista fixa como o novo
  filho de pesquisa disparado pelo maestro; `researcher` permanece na
  lista porque agora é um agente primário independente — uma sessão
  raiz iniciada como researcher continua tendo a raiz rotulada, e o
  grupo de família researcher simplesmente fica zerado nas sessões
  iniciadas pelo maestro; `validator` entra na lista fixa como o filho
  de verificação pós-implementação disparado pelo maestro; `sentinel`
  entra na lista fixa como o filho de revisão de segurança somente
  leitura antes da PR disparado pelo maestro. O status da
  raiz fica no fim da
  linha, **à direita**; raiz `running` também anima (raiz `?` nunca).
- **Um grupo por agente verificado** observado na família: **todos os
  grupos na ordem da lista fixa** (fallback `subagente` por último) —
  ativos e zerados juntos, **sem linha em branco** entre eles (no
  painel, indentados sob a raiz; no sidebar, planos, **no mesmo nível
  da raiz**). Cada grupo é UMA entidade — a linha `builder running 3`
  é o contador de running observado daquele rótulo (**nunca um censo
  de membros**); com 2+ `running` o rótulo ganha um chevron
  (`builder ▾` aberto / `builder ▸` fechado; padrão aberto) que só
  controla a sublista local. **Sob cada grupo (nas DUAS superfícies)
  vai uma linha por filho `running` observado com a sua duração**:
  `builder-1`, `builder-2`, … `builder-n` (indentadas — mais no painel
  do que no sidebar; grupo zerado sem filhos). Rótulos dos filhos são
  **ordinais sintéticos** de 1 em diante: nunca IDs brutos de sessão,
  títulos ou prompts. O status e o contador ficam **no fim da linha,
  à direita**.
- **Todos os filhos `running` observados ganham linha** — **nas DUAS
  superfícies, com duração** — sem teto arbitrário de linhas: o único
  limite é o teto de varredura (`MAX_CHILDREN`, 64). O comprimento
  vertical de cada superfície cresce com filhos `running` observados e
  sublistas expandidas (sublista recolhida os esconde), **nunca** com
  sessões históricas (grupos zerados e `idle` não adicionam linhas).
- **Clique de grupo e de filho (sidebar E painel)**: a navegação usa o
  contrato público confirmado na tag v2.5.0
  (`ui.router.navigate({ type: "session", sessionID })` —
  `packages/plugin/src/tui/context.ts` encaminha para o
  `route.navigate` do host; a aba nativa de subagentes usa o mesmo
  padrão `onMouseUp`), sempre feature-detected. **Linha do grupo**:
  com UMA execução `running`, o clique abre a sessão dela (só com
  rota presente — sem rota, não clica); com 2+, o clique alterna a
  sublista (chevron no rótulo; **independente de rota**); com zero,
  não clica. **Linha de
  filho** (nas duas superfícies): abre a sessão **daquele filho no
  mesmo TUI** — no sidebar, o clique **nunca fecha painel nenhum**; no
  painel de detalhes, qualquer clique de navegação **fecha o painel
  próprio se a invocação síncrona de `navigate` não lançar** — a
  implementação é `safe(() => (navigate(...), true))`: o resultado da
  chamada (inclusive uma promise devolvida pelo host) é
  **descartado**, então **rejeição assíncrona não é aguardada e não
  impede o fechamento**; um throw síncrono deixa tudo como estava
  (engolido, sem crash; painéis de outros plugins
  nunca são tocados; exatamente UMA tentativa de fechar por clique).
  O ID bruto fica **apenas em
  memória**, no closure do clique — **nunca exibido nem logado**; o
  ordinal sintético é pareado, na ordem de observação, com o ID
  **verificado** do membro da família (sem palpite). Sem rota
  (`ui.router.navigate` ausente): as linhas de **navegação** ficam
  **informativas** — sem handler, sem affordance clicável falsa, sem
  crash, sem falso sucesso; o toggle de sublista dos grupos com 2+
  segue funcionando; nenhuma promessa de "toda v2 suporta".
- **Uma linha por item, largura total**: cada item (título, raiz,
  grupo, filho) é UMA única linha visual — um `<box>` nativo horizontal
  na largura total disponível da superfície (sidebar ou painel de
  detalhes), rótulo à esquerda e status à
  direita (o equivalente nativo do "div 100% com space between"
  pedido; divs HTML e CSS grid não existem nos slots). O alinhamento é
  flex (props Yoga do `@opentui/solid`, as mesmas da sidebar MCP nativa
  da tag v2.5.0), sem colunas fixas: um rótulo longo pode ser truncado
  (`...`), e o status **nunca** é comprimido para fora da linha.
- **Duração por filho `running` (sidebar E painel), fallback honesto**:
  cada filho mostra `running` seguido do seu tempo decorrido
  (`running 1m04s`) — **somente** quando o seu registro de sessão
  carrega `time.busy` finito em epoch ms — lido como número cru,
  `Date` ou o registro `DateTime.Utc` do Effect (`epochMilliseconds`)
  que a v2.5.0 entrega (a v2.0.0 não fornece `busy`) —, com
  `busy <= Date.now()` da
  varredura e status `running`. `time.idle` é **opcional**:
  **ausente** (primeira execução — o `idle` só existe depois que uma
  execução termina), o decorrido é calculado **a partir do `busy` do
  mesmo jeito**; **presente**, um `busy` anterior ou
  igual ao `idle` é rejeitado — pertence a uma execução que **já
  terminou** (leituras de `status` e `get` **não são atômicas** e
  podem ficar
  defasadas, então esse `busy` não é reaproveitado). `time.created`
  **nunca** é usado como início. Sinal ausente ou contraditório → a
  linha fica só `running`, sem tempo inventado; se qualquer filho
  `running` ficar sem duração, a nota `(tempo indisponível)` aparece.
  **Cada duração é do filho correspondente**, na ordem
  observada (nunca a mesma duração para o grupo todo); grupos, raiz e
  contadores ficam sem duração. O valor é recalculado **a cada
  varredura do snapshot (1s enquanto montado)** a partir de
  `Date.now()` — não é um relógio ao vivo por linha, e a tela só
  acompanha se a build aplicar os updates reativos do slot. Formato
  compacto: `0s`, `1m04s`, `1h02m`; a partir de 24h, o limite estável
  `>=24h`, que **não insinua conclusão** nenhuma.
- **Contador zero** (`researcher running 0`): desenhado para
  **qualquer grupo observado** sem nenhum membro `running` — o grupo
  existe assim que qualquer filho com aquele rótulo é observado na
  varredura, **mesmo que todo status dele esteja indisponível**; nesse
  caso o snapshot inteiro fica parcial e o contador vira `0+` (mínimo
  conhecido — o `+` é por-snapshot, não por-grupo). Membros observados
  como `idle` **não
  ganham linha** — no máximo sustentam o
  `agente running 0`; `idle` é apenas o status presente no snapshot,
  **não** um marcador de "histórico" ou "concluído".
- **Quem termina, sai**: cada varredura (1s enquanto montado)
  recalcula do zero a partir da
  sessão atual; o filho que não é mais visto `running` desaparece da
  lista e o contador do grupo cai — "quando o builder terminar ele sai
  dessa lista e o counter volta a 0", na medida em que um snapshot
  best-effort pode honrar isso (leituras não atômicas, sem garantia de
  update aplicado).
- **Status indisponível** é contado **à parte** em
  `N ? (status indisponível)` (`N+` quando cortada) — nunca enquadrado
  como inativo às escondidas, nunca listado como running. A nota é
  exibida no tom de aviso (`warning`) do tema.
- **Cortes honestos**: os contadores (título e grupos) ganham `N+`
  quando a varredura da família/lista foi cortada **ou** qualquer
  status observado estava indisponível — N é sempre um mínimo
  conhecido, nunca o total exato (inclusive `0+`: um filho ilegível
  pode estar `running`); `(+… scan limitado)` marca especificamente a
  varredura cortada.
- **Estados honestos**: `(sem dados)` quando a família não pode ser
  determinada nesta build (sem `family` utilizável **e** sem vínculos
  `parentID` legíveis em `list()`, ou sem `sessionID` no input do
  slot). O
  painel **nunca** desenha nenhuma linha "nenhum ativo": com uma
  varredura completa e legível que não observou **nenhum** `running`,
  ficam só a raiz e os contadores zerados; com qualquer status
  desconhecido ou varredura cortada, os contadores viram mínimos
  conhecidos (`N+`) — sem afirmação de vazio.
- Linhas de dados = raiz + grupos + **todos** os filhos `running`
  observados **nas DUAS superfícies** (com duração; teto só
  o da varredura, `MAX_CHILDREN`) — nenhuma linha ou
  agregado de sessões históricas: "eu não quero saber quantos
  membros".
- Hierarquia `parentID` é usada **apenas para encontrar** os filhos
  (via `family`, ou via `list` + `parentID` como fallback); raiz e
  grupos renderizam planos, e as linhas de filho renderizam
  indentadas sob o seu grupo. Rótulos **apenas** da lista fixa; qualquer outro
  agente vira o grupo `subagente`. Statuses **apenas**
  `running`/`idle` (o `running` de um filho pode vir seguido da sua
  duração verificada); `?` = indisponível, e `idle` NÃO significa
  "concluído" — apenas "não running".
- **Cores (tokens do tema — nada de ANSI, nada de hex fixo)**: o painel
  usa exatamente os tokens que a sidebar MCP nativa da tag v2.5.0 usa —
  `theme.text.base`/`theme.text.muted` e
  `theme.text.feedback.success.base`/`warning.base`: `running`
  observado (contadores, filhos, contagem positiva do título) em
  success; grupos zerados, `idle` e notas em muted; desconhecido (`?`)
  em warning; nomes e título em base. Os valores são passados **como o
  host os fornece** (na v2.5.0, objetos RGBA — nunca strings); o tema é
  lido **uma vez, no setup** (`context.theme` — o input do slot não
  carrega tema: na v2.5.0 é `{sessionID}` e um `context` com
  `storage`, que este plugin não usa) e
  **não há atualização ao vivo de tema**: o painel
  desenha com o que o host expuser. Token ausente degrada
  (success/warning caem para base; tom sem cor renderiza sem estilo) —
  numa build sem tema, o painel fica monocromático com o mesmo
  conteúdo, ordem e alinhamento. **Screenshot não prova cores**: a cor
  real depende do tema da sua build no momento do render, e a exibição
  real das cores não foi verificada por quem escreveu — toda
  verificação é sua.

## O que nunca mostra

Prompts, caminhos, títulos de sessão, argumentos de ferramentas, IDs brutos
de sessão ou strings arbitrárias de agente vindas do host. Nada é logado no
stderr e nenhum dado sai do processo. O plugin não altera o sidebar do host
nem faz monkey-patch — apenas usa o slot documentado — e **nunca apaga,
encerra nem arquiva sessão nenhuma**: a opção escolhida foi "UI agrupada
sem apagar"; o painel apenas desenha, ele não gerencia o ciclo de vida dos
subagentes. Cada varredura do snapshot (1s enquanto montado) recalcula do
zero a partir da sessão atual: não há
cache nem estado compartilhado, então linhas de uma família anterior nunca
vazam para a sessão nova. O único uso interno de um ID bruto é o closure
do clique "abrir a sessão do filho" — nas linhas de filho (sidebar e
painel) e na linha de grupo com um único filho `running`
(`ui.router.navigate`) — o ID **nunca é
exibido, renderizado ou logado**; na tela só existem rótulos da lista
fixa e ordinais sintéticos.

## Arquivos

- Código-fonte (este repo): `plugins/opencode-subagent-sidebar/tui.tsx`
- Destino global (descoberta automática, sem mudança de config):
  `~/.config/opencode/plugins/opencode-subagent-sidebar/tui.tsx`
  — ou, quando `$XDG_CONFIG_HOME` está definido **com caminho absoluto**:
  `$XDG_CONFIG_HOME/opencode/plugins/opencode-subagent-sidebar/tui.tsx`
  (vazio, não definido ou relativo → este manual usa o padrão
  `~/.config` — escolha de caminho deste guia, não uma garantia de que
  outras ferramentas resolvam igual; ver Instalação).

O arquivo **precisa** continuar `.tsx`: cada slot retorna **um
componente Solid montado** (ou um único elemento JSX de fallback) —
`<box>` horizontais rótulo/status na largura total, `<text>` para notas
e espaçadores em branco, `<span>`s aninhados nos textos (cores apenas
via tokens do tema do host, passados como o host os fornece) —;
renderizar string crua (JS puro) derruba o TUI, conforme os docs
oficiais. JSX e runtime vêm do host — o arquivo também importa as
primitivas padrão do `solid-js` (`createSignal`, `createMemo`,
`createEffect`, `onCleanup`, `Show`, `For`), o mesmo runtime que a sidebar MCP
nativa da tag v2.5.0 importa; **nenhuma dependência é instalada** e o
plugin continua **um único arquivo**.

## Instalação via CLI (recomendada — você executa)

Nada roda sozinho: o comando é **opt-in**, executado por você — na forma
empacotada `orchestra …` (de qualquer diretório, com o `kit/` ao lado do
executável) ou, até você empacotar a CLI localmente, na forma fonte `go
run ./cmd/agentsync …`, a partir da raiz do repo. Ele é **separado** de
`install opencode` — nunca faz parte
dele, nunca roda como efeito colateral. Não pede escolha de modelo, não lê
nem reescreve o `opencode.json`, não toca config de projeto e não registra
nada em lugar nenhum (plugins globais são descobertos por diretório;
nenhuma mudança de config é necessária). Instala exatamente um arquivo:
`plugins/opencode-subagent-sidebar/tui.tsx` do kit →
`<raiz-global>/plugins/opencode-subagent-sidebar/tui.tsx`, onde
`<raiz-global>` é `$XDG_CONFIG_HOME/opencode` (com XDG **absoluto**) ou
`~/.config/opencode`.

```bash
orchestra plugin install opencode-subagent-sidebar --global --dry-run
orchestra plugin install opencode-subagent-sidebar --global
```

Até você empacotar a CLI localmente, as formas fonte equivalentes (a
partir da raiz do repo) são `go run ./cmd/agentsync plugin install
opencode-subagent-sidebar --global --dry-run` e `go run
./cmd/agentsync plugin install opencode-subagent-sidebar --global`.

`--dry-run` é **somente-leitura**: imprime o plano — incluindo a dica de
backup quando houverá substituição — e o aviso de que o plugin é um
**snapshot experimental com varredura de 1s, sem garantia de
dados ao vivo**. Nada é escrito.

Comportamento (fail-closed; substituir uma instalação existente é o caminho
**com backup** descrito abaixo — o manual da seção seguinte é para
primeira instalação):

- **Origem**: precisa ser arquivo regular, não-symlink e não-vazio dentro
  de `plugins/opencode-subagent-sidebar/` com diretórios reais acima —
  **incluindo a própria raiz do kit** (raiz do kit como symlink →
  recusa); ausente, vazio, ilegível ou através de symlink → recusa,
  nada é copiado.
- **Ancestrais do destino**: cada diretório existente na cadeia
  (`<raiz-global>`, `plugins/`, pasta do plugin) precisa ser um diretório
  real; symlink ou não-diretório em qualquer ponto → recusa, nada é lido
  nem escrito através dele.
- **Destino novo**: criado com O_EXCL (nunca sobrescreve); a cadeia de
  diretórios é criada um nível por vez e, em qualquer falha, só o que esta
  execução criou é removido.
- **Destino idêntico byte a byte**: **no-op real** — nada é escrito, sem
  backup.
- **Destino existente e diferente** (arquivo regular, pasta contendo
  apenas `tui.tsx`): backup único com timestamp dos bytes e do modo
  originais, gravado **ao lado da pasta do plugin** —
  `plugins/opencode-subagent-sidebar.tui.tsx.agentsync.backup.<stamp>.<n>`
  — e **nunca dentro** dela (assim instalações seguintes, no-ops e
  `--dry-run` continuam funcionando; a CLI nunca apaga nem reescreve
  esse backup), conferência de drift checada antes do backup e
  **re-checada imediatamente antes da substituição** — mudou entre
  planejar e escrever → recusa e o backup recém-criado é descartado,
  nada é escrito — e substituição atômica preservando o modo original,
  **backup mantido em caso de sucesso**. Em falha, o original é
  restaurado; se a restauração falhar, o backup é **preservado** e
  nomeado no erro.
- **Recusas**: arquivos extras na pasta do destino — quaisquer entradas
  suas; o backup da própria CLI fica **fora** dela e nunca bloqueia uma
  nova execução — e também qualquer entrada que apareça entre planejar
  e escrever (re-checagem antes do backup/escrita), symlink em qualquer
  ponto, destino não-regular ou ilegível, estado ambíguo.
  `OPENCODE_CONFIG`/`OPENCODE_CONFIG_CONTENT` definidos → recusa,
  como em `install opencode`.

## Instalação manual (fallback de primeira instalação; reversível, fail-closed)

Nada foi instalado por quem escreveu este plugin. Todos os comandos abaixo
são executados **por você**, a partir da raiz do repo. Este caminho manual
serve para uma **primeira** instalação: ele recusa qualquer destino já
existente e nunca substitui nada — para substituir uma instalação
existente (com backup e modo preservado), use a CLI da seção anterior.

Passo 1 — confirme a versão; deve imprimir uma versão **v2** (`2.x`) —
se não imprimir, não instale. Não é exigido exatamente `2.5.0`: as
leituras são feature-detected e degradam honestamente (durações por
filho exigem `time.busy`, confirmado na tag 2.5.0; a
v2.0.0 não fornece `busy` — o painel mostra só `running` com a nota
`(tempo indisponível)`; `time.idle` é opcional — ausente, o tempo vem do
`busy`):

```bash
opencode --version
```

Passo 2 — cópia em um **único bloco fail-closed**: resolve o caminho de
config, **recusa symlink em qualquer ponto do caminho** (`opencode/`,
`plugins/` ou o destino — nada é lido nem copiado através dele), recusa se
o destino já existe, usa `cp -n` e aborta no primeiro erro (`set -e`). O
bloco roda em um subshell `( ... )`, então uma falha não fecha o seu shell
interativo — ele apenas para ali, sem copiar nada:

```bash
( set -eu
  src="plugins/opencode-subagent-sidebar/tui.tsx"
  test -f "$src" || { echo "ERRO: rode a partir da raiz do repo (nao achei $src)"; exit 1; }
  base="${XDG_CONFIG_HOME:-}"
  case "$base" in
    /*) ;;                        # XDG_CONFIG_HOME absoluto: usa como esta
    *)  base="$HOME/.config" ;;  # unset/vazio/relativo: escolha deste manual
  esac
  dest="$base/opencode/plugins/opencode-subagent-sidebar"
  # fail-closed: recusa symlink em qualquer ponto do caminho, sem ler nada
  for p in "$base/opencode" "$base/opencode/plugins" "$dest"; do
    if [ -L "$p" ]; then
      echo "ERRO: $p é um symlink — NADA foi copiado nem lido; resolva manualmente."
      exit 1
    fi
  done
  if [ -e "$dest" ]; then
    echo "ERRO: $dest ja existe (arquivo ou diretorio) — NADA foi copiado."
    echo "Revise o conteudo existente manualmente antes de prosseguir."
    exit 1
  fi
  mkdir -p "$dest"
  cp -n "$src" "$dest/tui.tsx"
  echo "OK: copiado sem sobrescrever -> $dest/tui.tsx"
)
```

Resolução do caminho (**escolha deste manual**, não uma garantia):
`$XDG_CONFIG_HOME` só é usado nos comandos deste manual (instalação e
desinstalação) quando está definido **e** é um caminho absoluto; se
estiver vazio, não definido ou relativo, estes comandos usam `~/.config`.
É uma decisão de conveniência deste guia — não é garantido que
corresponda a como outras ferramentas resolvem o caminho (o instalador
deste repo, por exemplo, recusa valores relativos de `XDG_CONFIG_HOME`).
Nenhuma mudança no `opencode.json` é necessária para plugins globais
(descoberta por diretório, conforme os docs oficiais).

Passo 3 — reinicie o opencode e abra o sidebar.

## Verificação (por você)

1. `opencode --version` → deve imprimir uma versão **v2** (`2.x`); não é
   exigido exatamente `2.5.0`. Durações por filho `running` exigem uma
   build que exponha `time.busy` (confirmado na tag 2.5.0;
   a v2.0.0 não fornece; `time.idle` é opcional — ausente, o tempo vem
   do `busy`). Navegação por clique exige
   `ui.router.navigate` (confirmado na tag 2.5.0; sem ele, as linhas de
   filho ficam informativas, sem handler).
2. Abra o OpenCode, abra o sidebar; o resumo `Orchestra [N ativos]`
   deve aparecer — **cabeçalho clicável** (`▸` fechado / `▾` aberto; o
   clique alterna **só o resumo local**), a linha da raiz, **uma linha
   agregada por grupo observado** (ativos e zerados juntos, ordem da
   lista fixa, **sem linhas em branco**) e, **sob cada grupo ativo, a
   sublista de filhos `running`** (indentada, com a duração de cada
   filho; chevron `▾`/`▸` no grupo com 2+, padrão aberto). **Clique
   no grupo**: 1 filho `running` → navega; 2+ → alterna a sublista;
   zero → nada. **Clique num filho** navega — **nada no sidebar fecha
   painel nenhum**. Sem rota, o toggle de sublista dos grupos com 2+
   segue clicável; só as linhas de navegação ficam informativas, sem
   handler. Rótulo à esquerda e
   status à direita, na largura total — cada item é UMA linha, mesmo
   num sidebar estreito. Não há colunas
   fixas — um rótulo longo pode aparecer truncado (`...`), mas o
   status da linha permanece visível à direita.
3. Digite `/orchestra` (ou escolha o comando na palette): o painel de
   detalhes abre/fecha — toggle com escopo do plugin, envolto em
   `safe` (erros do host engolidos, sem crash). `/orchestra` de novo
   fecha. **Não conte com ESC/q** — use o comando (ou a linha de
   fechar, desenhada só quando o comando foi **feature-detected**
   (`keymap.layer` + `ui.panel` presentes) ou há `close` do
   painel — clicável apenas com caminho real; o texto nomeia o caminho
   que funciona). Nota honesta: o registro em si é best-effort —
   se falhar apesar das features presentes, o plugin não tem como
   observar; nenhuma promessa além da detecção.
4. Indicadores: linha com `running` observado anima frames braille no
   tom success (um timer de frames por superfície montada, só
   enquanto a superfície mostra algo `running`;
   cadência de **100ms por frame**); `idle`/zero fica no `•`
   cinza estático; desconhecido no `?`
   (warning), nunca animado. **Cosmético**: baseado no último status
   observado; o tick de frames não re-lê dados — não é prova de
   execução ao vivo. Se a
   sua build não aplicar updates reativos no slot, o glifo fica num
   frame braille estático (fallback honesto — nada finge girar).
   **Verifique também o flicker no SEU runtime**: houve um relato de
   flicker excessivo quando um agente começa a rodar; **nada é
   reivindicado como mitigado** — o timer de frames (100ms) e o timer
   de snapshot (1s, que redesenha o corpo a cada varredura aplicada)
   são os primeiros candidatos; quanto o host repinta por
   atualização de signal **não é
   verificável por quem escreveu** (sem runtime trace); se o flicker
   persistir na sua build, o caminho honesto é remover o plugin (a
   animação é cosmética — nada mais depende dela).
5. Clique numa linha de filho (`builder-N`) **no painel de detalhes
   ou no sidebar**: a sessão **daquele filho** abre no mesmo TUI — se
   o host navegar de fato. **No sidebar, nenhum clique fecha painel
   nenhum.** No painel, o painel próprio **fecha se a invocação
   síncrona de `navigate` não lançar** — vale para o clique na linha de
   filho e para o clique na linha de grupo com um único filho
   `running`: o retorno do host (inclusive uma promise) é descartado —
   **rejeição assíncrona não é aguardada** e não impede o fechamento;
   um throw síncrono deixa tudo como estava
   (painéis de outros plugins nunca são tocados; exatamente UMA
   tentativa de fechar por clique). Sem rota, as linhas de navegação
   ficam informativas — sem affordance falsa, sem handler (o toggle
   de sublista dos grupos com 2+ não exige rota). O ID bruto nunca
   aparece na tela.
6. Filhos `running` mostram o **seu tempo decorrido** (`running
   1m04s`) sempre que `time.busy` é utilizável — inclusive na primeira
   execução (sem `idle` ainda, o decorrido vem do `busy`). Se em vez
   disso aparecem só `running`, com a nota
   `(tempo indisponível)`? **Limitação conhecida, não um travamento**:
   sem `time.busy` (a v2.0.0 não expõe) ou com timestamp que não
   passou na checagem de coerência (`busy > now`, ou `busy <= idle`
   quando o `idle` existe — leituras `status`/`get` não são atômicas e
   podem ficar defasadas). O painel não inventa tempo — sem `busy`
   utilizável, não há duração.
7. Painel mostra `[?]` / `(sem dados)` o tempo todo? **Limitação
   conhecida, não um travamento**: sua build expõe leituras de sessão
   apenas assíncronas (promises — que o plugin descarta) ou não aplica
   updates reativos ao slot (a varredura de 1s acontece, mas a tela não
   acompanha). As
   linhas marcam apenas `running` **observado** no último snapshot
   aplicado.
   Trocar de sessão/foco pode forçar um novo render; se nada mudar,
   remova o plugin.
8. Painel não aparece? Uma config **de projeto** pode desabilitar ou
   sobrescrever plugins globais — revise a config do OpenCode do
   projeto. Também pode ser que a build não suporte `ui.slot`; nesse
   caso o plugin simplesmente não registra nada (sem crash) — remova-o
   se for o caso.

## Desinstalação

Reversível e mínima — **nenhum `rm -rf`**: a remoção faz um **preflight**
que inspeciona **todas** as entradas da pasta e **para antes de remover
qualquer coisa** se encontrar algo inesperado (qualquer entrada sua, ou um
`tui.tsx` que não seja arquivo regular não-symlink). Só quando a pasta
contém exatamente o `tui.tsx` regular instalado por este plugin ele é
removido e a pasta (agora vazia) é apagada. Symlink em qualquer ponto do
caminho (`opencode/`, `plugins/` ou destino) → recusa, como na instalação —
nada é lido nem removido por ele; revise manualmente.

**Se você substituiu uma instalação anterior pela CLI**, o backup dela
ficou **ao lado** da pasta do plugin —
`plugins/opencode-subagent-sidebar.tui.tsx.agentsync.backup.<stamp>.<n>`
— e **não** bloqueia o preflight abaixo (a pasta do plugin segue
contendo só o `tui.tsx`). Ele é a **sua** cópia de segurança: a CLI
nunca o apaga. Revise-o e guarde-o ou descarte-o **manualmente** quando
quiser.

Passo 1 — inspecione antes de remover qualquer coisa (nada é seguido nem
listado através de symlink):

```bash
( base="${XDG_CONFIG_HOME:-}"
  case "$base" in /*) ;; *) base="$HOME/.config" ;; esac
  for p in "$base/opencode" "$base/opencode/plugins" \
           "$base/opencode/plugins/opencode-subagent-sidebar"; do
    if [ -L "$p" ]; then
      echo "AVISO: $p é um symlink — nao sigo nem listo por ele; revise manualmente."
      exit 1
    fi
  done
  dest="$base/opencode/plugins/opencode-subagent-sidebar"
  if [ -d "$dest" ]; then
    ls -la "$dest"
  else
    echo "$dest nao existe — nada instalado."
  fi
)
```

Passo 2 — depois de revisar a listagem acima, o preflight remove só o
arquivo instalado (o bloco resolve o caminho de novo, não depende de
variáveis do passo 1):

```bash
( set -eu
  base="${XDG_CONFIG_HOME:-}"
  case "$base" in /*) ;; *) base="$HOME/.config" ;; esac
  dest="$base/opencode/plugins/opencode-subagent-sidebar"
  # mesmas recusas da instalação: symlink em qualquer ponto do caminho
  for p in "$base/opencode" "$base/opencode/plugins" "$dest"; do
    if [ -L "$p" ]; then
      echo "ERRO: $p é um symlink — nada lido nem removido; revise manualmente."
      exit 1
    fi
  done
  if [ ! -d "$dest" ]; then
    echo "nada a remover: $dest nao existe"
    exit 0
  fi
  # preflight: inspeciona TUDO antes de remover qualquer coisa
  entries="$(ls -A "$dest")"
  if [ -z "$entries" ]; then
    rmdir "$dest"
    echo "pasta ja estava vazia — removida: $dest"
    exit 0
  fi
  if [ "$entries" != "tui.tsx" ]; then
    echo "AVISO: $dest contem entradas alem do tui.tsx instalado — NADA foi removido."
    echo "Conteudo atual (revise manualmente e decida):"
    ls -la "$dest"
    exit 1
  fi
  if [ ! -f "$dest/tui.tsx" ] || [ -L "$dest/tui.tsx" ]; then
    echo "AVISO: $dest/tui.tsx nao é um arquivo regular (nao-symlink) — NADA foi removido; revise manualmente."
    exit 1
  fi
  rm "$dest/tui.tsx"
  echo "removido APENAS o arquivo regular instalado: $dest/tui.tsx"
  rmdir "$dest"
  echo "pasta (agora vazia) removida: $dest"
)
```

Nenhum outro arquivo foi criado ou alterado por este plugin, então nada
mais precisa ser revertido.

## Limitações conhecidas (sem garantias falsas)

- **NÃO é ao vivo garantido.** Enquanto montada, cada superfície
  **relê as APIs de sessão a cada segundo** (timer `REFRESH_MS` =
  1000) e recalcula do zero — não depende só dos redesenhos que o host
  disparar por conta própria. Mas **sem garantia de leitura ao vivo ou
  atômica**: as leituras são síncronas e best-effort (promises contam
  como indisponíveis), separadas por chamada (o `status` e o tempo de
  um mesmo filho podem ficar defasados entre si), e a tela só acompanha
  o recálculo se a build aplicar updates reativos ao slot montado —
  **não verificado em runtime nenhum**. As superfícies **podem nunca
  mostrar os subagentes, mesmo em execução**. Não é paridade com o
  omo-slim e não deve ser usado como status de execução.
- **Somente leituras síncronas.** Cada varredura lê
  `session.{root,family,get,list,status}` de forma síncrona, como no
  exemplo oficial; se a sua build devolver promises, cada valor conta como
  indisponível: `(sem dados)` / `?` — as linhas `builder-1 running`
  marcam apenas `running` **observado**, nunca um estado de carregamento
  prometido; sem cache, sem invenção.
- **Durações: opcionais, recalculadas por varredura, nunca prometidas
  em toda a v2.** O sinal é `time.busy` (epoch ms — decodificado de
  número cru, `Date` ou do registro `DateTime.Utc` do Effect
  (`epochMilliseconds`) que a tag 2.5.0 entrega; confirmado nessa tag —
  início da execução mais recente; a v2.0.0 não fornece
  `busy`). Duração somente com `busy` finito presente,
  `busy <= Date.now()` da varredura e status `running`.
  `time.idle` é **opcional**: **ausente** (primeira execução — o
  `idle` só existe após uma execução terminar), o decorrido é
  calculado a partir do `busy` do mesmo jeito; **presente**, um
  `busy` anterior/igual ao `idle` (execução já encerrada; leituras
  `status`/`get` não atômicas podem ficar defasadas) é rejeitado e
  nunca é
  reaproveitado. `time.created` **nunca** é usado como início. Sem sinal
  utilizável, o filho fica só `running` e a nota `(tempo indisponível)`
  aparece. O valor mostrado é recalculado **a cada varredura de 1s
  enquanto montado** (um `Date.now()` por varredura; a tela acompanha
  só se a build aplicar os updates reativos — não é um relógio ao vivo
  por linha); a partir de
  24h, o display fica no limite estável `>=24h`, sem insinuar conclusão.
- **Animação COSMÉTICA — nunca prova de execução.** Os frames braille
  por linha `running` observada são desenhos baseados no ÚLTIMO status
  observado no snapshot: o tick de frames **nunca re-lê dados de
  sessão** — só troca o glifo — e a animação **não** torna o painel ao
  vivo. Note que um **outro** timer, o de snapshot (1s), **relê as APIs
  de sessão a cada segundo enquanto montado** — polling declarado,
  sem fingir "sem polling". Um
  único timer de frames por superfície montada existe só enquanto a
  superfície mostra alguma linha `running` observada, e é parado ao
  colapsar/fechar (o cleanup depende de o host desmontar a árvore do
  slot — padrão assumido da sidebar MCP nativa, não verificado em
  execução). A cadência é **100ms por frame (`FRAME_MS` = 100)** — e
  **o risco de flicker NÃO é reivindicado como mitigado**: houve um
  relato de flicker excessivo quando um agente começa a rodar, e
  **quanto o host
  repinta por atualização de signal não é verificado em build
  nenhuma** (sem runtime trace) — nenhuma correção estrutural é
  afirmada; se o flicker persistir no seu runtime, o caminho honesto é
  remover o plugin (a animação é cosmética; nada mais depende dela).
  Fallback honesto: numa
  build cujo slot não aplica updates reativos, o glifo fica num frame
  braille estático — nada anima e nada finge
  girar. `idle`/zero (`•` cinza), raiz com `?` e qualquer status
  desconhecido **nunca animam**. O `<spinner>` nativo do host não é API
  de plugin e não é usado.
- **Colapso e cliques dependem de a build entregar eventos de mouse ao
  slot.** Na tag v2.5.0 a sidebar MCP nativa prova a entrega
  (`<box onMouseDown>`, `storage.store` como semente do estado, e
  `onMouseUp` na aba nativa de subagentes); builds v2 mais antigas
  podem mostrar o chevron sem clique funcional — documentado, não
  detectável (não há sonda para isso). Há DOIS níveis de colapso,
  ambos num **signal local** do componente montado (o
  `storage.store` da tag v2.5.0 devolve uma tupla `[Store, updater]`,
  caminho de escrita desnecessário para uma preferência de view por
  sessão; nada é lido nem escrito, padrão aberto, **sem persistência
  entre reinícios prometida**): o cabeçalho do sidebar (abre/fecha a
  seção inteira) e o chevron do grupo com 2+ `running` (abre/fecha a
  sublista local; padrão aberto; o estado sobrevive às varreduras de
  1s e não é compartilhado entre as superfícies). Carregam handlers: o
  cabeçalho (sempre), a linha de grupo (1 filho navega com rota; 2+
  alterna a sublista, independente de rota; zero nunca) e as linhas
  de filho (só com rota presente — sem rota, ficam informativas, sem
  handler); a raiz e o título do painel nunca são clicáveis.
- **Navegação por clique: feature-detected, sem promessa universal.**
  Clicar num filho — **nas duas superfícies; no sidebar o clique nunca
  fecha painel nenhum** — usa o contrato público confirmado na tag
  v2.5.0 (`ui.router.navigate({ type: "session", sessionID })` —
  `packages/plugin/src/tui/context.ts` encaminha ao `route.navigate` do
  host; a aba nativa de subagentes usa o mesmo padrão `onMouseUp`);
  sem `ui.router` na sua build, as linhas de navegação ficam
  informativas — sem crash, sem affordance falsa, sem falso sucesso,
  sem handler (o toggle de sublista dos grupos com 2+ não exige
  rota), e nenhuma promessa de "toda v2 suporta". No painel de detalhes, o
  painel próprio **fecha se a invocação síncrona de `navigate` não
  lançar** — a implementação é `safe(() => (navigate(...), true))`: o
  retorno do host (inclusive uma promise) é **descartado**, então
  **rejeição assíncrona não é aguardada** e não impede o fechamento;
  um throw síncrono deixa tudo como estava
  (engolido — sem crash, sem falso sucesso, exatamente UMA tentativa de
  fechar por clique; painéis de outros plugins nunca são tocados). O
  clique na linha de grupo com um único filho `running` segue a mesma
  navegação e, no painel, a mesma regra de fechamento síncrono. Nada
  de ESC/q/Enter/hover é prometido: fechar é `/orchestra` — a linha
  de fechar só é desenhada quando o comando foi **feature-detected**
  (`keymap.layer` + `ui.panel` presentes; o registro em si é
  best-effort — uma falha dele não é observável pelo plugin, nenhuma
  promessa além da detecção) ou o host
  entrega o `close` do painel (sem caminho real, nenhuma linha);
  erros do host no toggle são engolidos (`safe`), sem crash.
- **Sem exclusão — UI agrupada sem apagar.** O pedido "sempre matar os
  que são temporário" **não é implementado**: a v2.5.0 não expõe sinal
  reativo de conclusão nem transação segura de exclusão/arquivamento,
  e o plugin **nunca** apaga, encerra nem arquiva sessão nenhuma
  (também não lê nem escreve logs). Filhos que terminam apenas saem
  do próximo snapshot e o contador do grupo volta a 0 — exibição, não
  gerenciamento de ciclo de vida.
- **Raiz honesta, sem palpite**: a linha de raiz usa rótulo da lista fixa
  apenas quando o agente é legível e está na lista; todo outro caso mostra
  `sessao` — o plugin nunca adivinha o agente da raiz (a sessão atual pode
  ser de qualquer agente, não necessariamente o maestro).
- **Cores dependem do tema do host**: os tokens (`theme.text.*`,
  `theme.text.feedback.*`) são lidos **uma vez no setup** via
  `context.theme` e passados como o host os fornece (objetos RGBA na
  v2.5.0, nunca strings); **não há atualização ao vivo de tema** e
  nenhuma cor é fixada no código (sem ANSI, sem hex). Sem tema, o
  painel renderiza monocromático — mesmo conteúdo, ordem e alinhamento.
  A exibição real das cores não foi verificada por quem escreveu; toda
  verificação é sua.
- **API parcialmente verificada**: `SessionInfo.time.{busy,idle}` e o
  contrato público de navegação `ui.router.navigate({ type: "session",
  sessionID })` (`packages/plugin/src/tui/context.ts`) foram confirmados
  na tag 2.5.0 (o que sustenta as durações — via `busy`, com `idle`
  opcional — e o clique num filho);
  `ui.panel`, `keymap.layer` e a entrega de cliques ao slot vêm do
  padrão das features nativas da mesma tag (sidebar MCP, aba de
  subagentes) — tudo é validado em runtime e degrada sem crash;
  `session.family/root/status`, `SessionInfo.agent` e `parentID` **não**
  foram confirmados nessa tag. Se `family` faltar, há
  fallback via `session.list()` + `parentID`; se nem isso for possível,
  fica só a raiz com `(sem dados)` — sem linhas inventadas. O fallback
  **nunca** afirma "nenhum running": sem nenhum filho atribuído à raiz,
  o painel mostra `(sem dados)` (sessões sem vínculo podem ser filhos
  não atribuídos).
- **Bounded e cortes honestos**: cada linha é UMA linha visual (um
  rótulo longo trunca, o status nunca é comprimido — inclusive as
  linhas de filho, UMA por membro `running` observado mesmo numa
  superfície estreita); linhas de dados =
  raiz + grupos + **todos** os filhos `running` observados **nas DUAS
  superfícies** (com duração) —
  sem teto arbitrário
  de linhas, o único limite é o da varredura. As varreduras de
  `family` e de `list` têm teto (`MAX_CHILDREN`, 64; dedup via Set);
  título e contadores dos
  grupos ganham `N+`
  (mínimo conhecido, inclusive `0+`) quando a varredura foi cortada
  **ou** qualquer status observado estava indisponível (um filho
  ilegível pode estar `running`) — com a nota
  `N ? (status indisponível)` à parte e `(+… scan limitado)` marcando
  especificamente o corte — e **nenhuma** linha de "nada rodando"
  existe no painel: entradas não lidas ou ilegíveis são
  desconhecidas. Membros observados como `idle` **não ganham linha** —
  só sustentam o contador
  `agente running 0`; `idle` é o status presente no snapshot, **não**
  um marcador de "histórico" ou "concluído", e o contador zero é
  desenhado para **qualquer grupo observado** sem membros `running` —
  inclusive com status indisponível no snapshot (aí o `+` aparece:
  `0+`). Hierarquia `parentID` é
  usada apenas para **encontrar** filhos; as linhas de raiz e de papel
  renderizam planas, e as linhas de filho renderizam indentadas
  imediatamente abaixo do seu grupo (uma por
  membro `running` observado — nunca sob grupo zerado), nas DUAS
  superfícies.

## Relação com o resto do repo

- **omo-slim**: separado e intocado — este plugin não altera arquivos,
  config ou comportamento do omo-slim.
- **Instalador do repo** (`internal/opencodeinstall`): o comando principal
  `install opencode` continua **sem criar nem modificar plugins** — apenas
  **avisa** quando existe um diretório global `plugins/` (função
  `overrideWarnings`, `internal/opencodeinstall/config.go:229-262`).
  Instalar este plugin é um comando **separado e opt-in** —
  `orchestra plugin install opencode-subagent-sidebar` — conforme a
  decisão registrada em `docs/design/decisions.md` (o instalador do kit
  não mexe em config de plugin; comando de plugin é opt-in à parte). Ele
  gerencia **somente** o arquivo `tui.tsx` dentro de
  `<raiz-global>/plugins/opencode-subagent-sidebar/`, com o modelo de
  segurança da seção de instalação via CLI.
- **Dependências**: nenhuma instalada; o JSX/runtime vêm do host.
- **Validação**: quem escreveu não rodou format, lint, testes, Bazel nem
  nenhum wrapper — toda verificação é sua.
- Se a API da sua build tornar a renderização segura impossível, a resposta
  certa é remover o plugin — ele nunca inventa dados para parecer funcional.
