# Runbook de branch, commit e pull request (skill `commit-pr`)

Runbook operatório, em português, do fluxo **por tarefa** de branch,
commit e pull request da
skill `commit-pr` ([`skills/commit-pr/SKILL.md`](../skills/commit-pr/SKILL.md)),
concedida apenas ao maestro. Ele fixa o gatilho exato, os passos
estreitos, os sinais de parada, por onde a validação corre e o que
pode — e o que não pode — ser prometido sobre prompts de permissão
nos dois hosts
com instalador (OpenCode e Claude Code). Documentação apenas: nada aqui
é executado por agente algum, e nada aqui edita configuração de host —
a configuração manual futura descrita abaixo é sua, feita por você.

## O que esta skill é — e o que não é

- **Por tarefa, sob pedido explícito — nunca brief.**
  `context-task` continua sendo a única brief inicial; `commit-pr`
  nunca monta brief, nunca é passo padrão de finalização e nunca
  roda por inferência ou especulação. Sob pedido explícito seu, ela
  percorre a tarefa: o branch pode nascer no início, a partir da
  base acordada; o commit segue a revisão; push e pull request
  seguem a conclusão.
- **Fluxo de execução, não rascunho.** `commit-pr` roteia um fluxo
  de execução (revisão, stage, commit, push, PR) sob as regras
  efetivas da execução.
- **Nada concede.** A skill e qualquer instrução
  global não ampliam permissão alguma: toda aprovação de execução vem
  das regras
  efetivas do projeto, da sessão e do operador. O instalador do
  OpenCode passou a compor no shell do maestro gerado um allowlist
  estático e estreito sobre uma base `ask` — conveniência apenas,
  nunca aplicação de tarefa nem promessa de ausência de prompt
  (ver
  [docs/opencode-global-install.md](opencode-global-install.md));
  o instalador do Claude Code não escreve regra de permissão alguma
  ([docs/claude-code-global-install.md](claude-code-global-install.md)).
  Todo prompt que o runtime levanta é honrado, e as regras do
  projeto podem continuar exigindo aprovação por chamada. Este
  runbook não propõe mudar nada disso.

## Gatilho — pedido explícito, e só ele

O fluxo começa somente quando o usuário pede, explicitamente, um
branch, um commit, um push ou um pull request para uma tarefa — ou
frase equivalente nomeando o fluxo. Nunca por inferência, nunca
porque a tarefa simplesmente terminou, nunca especulativamente.
Aprovado o pedido, cada passo corre no momento que lhe é próprio: o
branch pode nascer no início da tarefa, a partir da base acordada
com o usuário; o commit segue a revisão; push e pull request
seguem a conclusão.

- **Autorização por tarefa:** o pedido cobre exatamente a tarefa que
  ele nomeia — a base acordada dela, os arquivos dela, o branch
  dela, o commit dela, o push dela, o PR dela. Uma tarefa seguinte
  precisa do seu próprio pedido; nada carrega para outra sessão nem
  para chamadas de subagentes. Um pedido de abrir PR inclui o push
  do branch da tarefa que ele pressupõe — não se pede escopo
  separado e redundante para esse push; um pedido apenas de commit
  não autoriza push nem PR.

## Passos estreitos

Cada passo é uma chamada de shell separada, proposta exatamente como
será executada, e sujeita às regras efetivas de permissão do host
(abaixo). Em caso de dúvida, pare e reporte — nunca improvise, nunca
"conserte" em silêncio.

1. **Revisar antes de tudo.** Inspecione o diff real contra a
   ownership confirmada da tarefa e os critérios de aceite — por
   exemplo `git status --short`, `git diff` (e `git log --oneline -5`
   quando útil). Não avance diante de diff inesperado, estado
   ambíguo do repositório ou instruções conflitantes.
2. **Branch (quando o pedido o nomeia — pode ser no início da
   tarefa).** Confirme primeiro, por leitura, a base acordada com o
   usuário e o estado dela; crie então o branch a partir dessa
   base, com nome descritivo e ligado à tarefa. A chamada é
   proposta exatamente como será executada e corre sob as regras
   efetivas do host — nada de aprovação presumida, nada de prompt
   contornado.
3. **Stage deliberado.** Adicione apenas os arquivos que a ownership
   confirmada da tarefa nomeia — nunca `dist/`, `.env`, segredos ou
   arquivos fora da tarefa. Depois de stage, inspecione por leitura
   o conjunto exato (`git diff --cached`) antes de qualquer commit;
   um conjunto que não bate com a tarefa é sinal de parada, não
   algo para ajustar por conta própria.
4. **Commit honesto.** A mensagem diz o que mudou e para qual tarefa;
   nunca afirma verificação que não rodou. A mensagem não sugere que
   validação alguma correu ou passou antes do commit — a validação
   corre pelo validator (abaixo), e o commit não a substitui.
5. **Push — incluído no pedido de PR; fora do pedido só de commit.**
   Um pedido de abrir PR carrega o push do branch da tarefa — não
   se pede escopo separado e redundante para ele. Um pedido apenas
   de commit não autoriza push. Como toda chamada, o push corre
   sob a permissão efetiva do host.
6. **Pull request — só quando pedido.** Somente quando o pedido
   nomeia o PR, pelo mecanismo de PR do host (por exemplo
   `gh pr create`, quando disponível no seu ambiente), com a
   permissão efetiva permitindo a chamada. Antes, confirme por
   leitura o remote e o branch alvo, conforme necessário. Com
   resultados de checks desconhecidos, a descrição do PR declara
   explicitamente que não foram verificados.

Ao final, reporte de volta ao usuário: nome do branch, commit(s), a
referência do pull request — e o estado honesto dos checks: com
resultados desconhecidos, reporte o PR como **não verificado**;
nunca afirme sucesso.

## Comandos elegíveis — escopo conceitual, não configuração

O fluxo nunca precisa de mais do que isto, cada passo uma chamada
separada: `git status`, `git diff`, `git log` (leituras); criação
do branch da tarefa a partir da base acordada; `git add` dos
caminhos da ownership confirmada; `git commit`; `git push` do
branch da tarefa para o remote acordado; e, quando pedido,
`gh pr create`. Nada além disso é elegível — nenhum glob
`git*`/`gh*`, nenhuma configuração copy-paste; qualquer allowlist
manual futura é sua, exata e inspecionada, e nunca amplia este
escopo.

- **Composição de shell e flags perigosas:** nenhuma chamada
  composta (`&&`, `;`, pipe), nenhuma forma não-canônica (`git -C`,
  `git -c`) e nenhuma flag destrutiva (`--force`,
  `--force-with-lease`, `reset --hard`, `clean`) — composições e
  formas não-canônicas escapam de padrões exatos e ampliam o que
  roda.
- **Hooks que validam:** um hook (pre-commit, pre-push) pode rodar
  validação automática — validação corre pelo validator, nunca dentro
  deste fluxo; pare e reporte, nunca contorne nem desative o hook
  (`--no-verify` é proibido).

## Sinais de parada

Pare e reporte — nunca "resolva" sozinho — quando:

- o diff não bate com a ownership confirmada ou com os critérios de
  aceite da tarefa;
- o estado do repositório estiver ambíguo (branch errado, mudanças de
  terceiros no working tree, merge/rebase pendente no caminho);
- instruções efetivas conflitarem entre si;
- o conjunto staged não corresponder exatamente à tarefa;
- o remote ou o branch alvo do pull request não puderem ser
  determinados com segurança;
- a permissão efetiva de uma chamada não puder ser determinada, ou um
  prompt do runtime não puder ser atendido.

**Nunca, em nenhuma circunstância:** force push (com ou sem
`--force-with-lease`), deletar branch, merge ou auto-merge, rebase
de histórico compartilhado, operações destrutivas ou de reescrita
de histórico, passos de release, manipulação de segredos — e nunca
executar testes, lint, format ou qualquer validação.

## A validação corre pelo validator — nunca pelo fluxo

O fluxo commit-pr não roda Bazel, Gazelle, format, lint, testes ou
qualquer wrapper/Make target que os invoque — o maestro tampouco os
roda por conta deste fluxo: a validação corre pelo validator,
despachado pelo maestro fora do fluxo, e o dispatch autoriza os
checks pertinentes — o validator dita a lista exata uma vez para o
registro e a roda sem pergunta conversacional; todo prompt que o
runtime ou as instruções efetivas levantam é honrado. Onde as regras
efetivas do operador reservam a execução a você, o validator entrega
os comandos exatos e interpreta os resultados que você fornecer.
Neste repositório, os checks pós-fluxo vão ao validator, por exemplo:

```sh
make changed                       # fmt-check + vet + test (alvo padrão)
go run ./cmd/agentsync validate    # valida o kit no diretório atual
```

Nenhum commit afirma verificação que não rodou.

## Permissões: o que é verdade hoje

- **Autorização da operação ≠ aprovação técnica de execução.** Seu
  pedido explícito é uma autorização única para a operação inteira
  da tarefa nomeada — base acordada, arquivos, branch, commit,
  push, PR: o fluxo não re-pergunta conversacionalmente cada passo
  que essa autorização já cobre. Ela não converte `ask` em `allow`
  nem aprova chamadas de shell por si mesma: cada chamada corre sob
  as regras efetivas do projeto/sessão/operador. Onde elas exigem
  aprovação prévia por chamada — cada chamada, sem carryover —
  pede-se exatamente assim; onde o runtime aceita a chamada sem
  prompt novo (um padrão "Allow always" que o host reconheceu, ou
  um allowlist efetivo que já cobre a chamada exata), não se soma
  pergunta conversacional redundante. Nenhum prompt levantado pelo
  runtime é contornado e nenhuma aprovação é presumida.
- **A skill existir no código-fonte não a concede no host em
  execução.** Nesta sessão, cada chamada de shell exige aprovação
  explícita por chamada; nenhum Git/PR automático acontece aqui.
  Alterar o código-fonte do kit não muda as permissões de um host já
  instalado.
- **O que o instalador do OpenCode agora gera — ainda não instalado
  em hosts antigos.** O maestro gerado carrega uma base `shell: ask`
  com um allowlist estático e estreito por cima: exatamente os oito
  padrões literais `git status *`, `git diff *`, `git log *`,
  `git switch -c *`, `git add *`, `git commit *`, `git push *` e
  `gh pr create *` — os mesmos comandos elegíveis da seção acima —
  cada um terminando em ` *`, forma que, pela documentação oficial
  do V2, cobre também o comando puro; e, depois deles, negações
  prefixadas das formas perigosas (`git push --force *`,
  `--force-with-lease`, `-f`, `--mirror`, `--delete`, `--no-verify`;
  `git commit --amend *`, `--no-verify`), emitidas por último porque
  no V2 vence a última entrada que casa. Nenhum glob `git *`/`gh *`,
  nenhum allow genérico de shell; os demais agentes gerados seguem
  `ask` ou `deny` como antes. Um host instalado por uma versão
  anterior do kit mantém os bytes antigos até a reinstalação
  explícita; a sessão em execução não muda sozinha.
- Chamadas Git/PR "automáticas" continuam sem promessa daqui. O
  allowlist é estático e prefixado, não validação exaustiva de
  flags — uma flag perigosa reordenada para o fim da chamada pode
  escapar dos padrões — e não é aplicação de tarefa: a autorização
  explícita por tarefa do fluxo continua valendo, todo prompt que
  o runtime levanta é honrado, e as regras do projeto podem
  continuar exigindo aprovação por chamada. Conflito entre
  allowlist desejado e regra efetiva mais estrita é reportado ao
  usuário, nunca contornado, numa improvisação, num bypass ou numa
  alegação de override.
- **Allowlist técnica agora existe, estreita — e não é proposta aqui
  ampliá-la.** Os oito padrões literais e suas negações (acima) são
  tudo; nada de glob `git*`/`gh*`, nada de configuração copy-paste.
  A semântica é a documentada do V2 — lista ordenada, vence a
  última entrada que casa, regras do agente se somam às globais —
  em https://opencode.ai/v2/docs/permissions e na página de
  migração https://opencode.ai/v2/docs/migrate-v1. Este runbook
  prescreve apenas os comandos elegíveis, como escopo conceitual.

## Configuração manual futura do host — OpenCode

Futura, opcional, manual e só sua: nada aqui edita configurações
globais, nenhum agente as edita por você, e o instalador compõe a
base `ask` com o allowlist estreito descrito acima (ver
[docs/opencode-global-install.md](opencode-global-install.md)).

- **Estado instalado hoje:** o maestro composto pelo instalador
  carrega a base `shell: ask` com os oito padrões literais e as
  negações de formas perigosas descritos acima. Cada chamada fora
  desses padrões passa pelo gate de permissão do runtime; um prompt
  sobe onde nenhuma permissão efetiva cobre a chamada, e nenhuma
  aprovação é presumida. Um maestro instalado por uma versão
  anterior do kit mantém os bytes antigos até a reinstalação
  explícita — a sessão em execução não muda sozinha.
- **O que a documentação oficial localiza**
  (https://opencode.ai/v2/docs/permissions e a página de migração
  https://opencode.ai/v2/docs/migrate-v1): a lista de permissões é
  ordenada e vence a última entrada que casa; as regras do agente
  se somam às globais; um recurso terminando em ` *` casa também o
  comando puro; e uma entrada `deny` não é sobrescrita por uma
  aprovação "Allow always" salva.
- **O que a documentação NÃO localiza:** a precedência entre um
  padrão `allow` salvo pelo "Allow always" e uma entrada `ask` do
  agente (o `deny` bloqueando aprovações salvas está documentado; o
  `ask`, não). Nada é afirmado aqui — nenhum comportamento é
  prometido antes de observação.
- **Ordem contra um allowlist global — agora documentada:** no V2 as
  regras do agente se somam às globais e vence a última entrada que
  casa, então um `allow` global de mesmo padrão não sobrepõe o
  `ask` do agente. Onde o resultado efetivo continuar pedindo,
  pede-se — nada de bypass.
- **Teste seguro proposto — você executa; o fluxo não testa por conta
  própria:** no projeto em questão, peça ao maestro duas leituras
  read-only `git status --short` (com o allowlist gerado presente,
  essas leituras podem correr sem prompt — o observado é o que
  vale). Na primeira, observe o prompt e — se você escolher "Allow
  always" — inspecione o padrão salvo e onde ele foi salvo,
  conferindo que ele é estrito antes de aceitá-lo. Na segunda,
  observe o comportamento com o padrão salvo presente. Registre o
  observado.
- **Sem probe de push/PR:** o teste acima é read-only; nada de
  `git push` nem `gh pr create` durante o teste.
- **Escolhas manuais só entram nesta documentação com evidência
  observada.** Nenhum exemplo copy-paste sem guarda, nenhuma permissão
  "allow anything", nenhuma alegação não observada.

## Configuração manual futura do host — Claude Code

Futura, opcional, manual e só sua: o instalador nunca lê nem escreve
`~/.claude/settings.json` (ver
[docs/claude-code-global-install.md](claude-code-global-install.md)),
e nada aqui instrui um agente a editá-la por você.

- **O que a documentação oficial localiza**
  (https://code.claude.com/docs/en/permissions e
  https://code.claude.com/docs/en/settings): regras de permissão
  `allow`/`ask`/`deny` com padrões `Bash(...)`; precedência dentro
  das regras `deny` > `ask` > `allow`; regras mescladas entre
  arquivos de settings; **qualquer regra `ask` que bata continua
  pedindo aprovação**; padrões como `Bash(git commit *)` ampliam o
  coberto; comandos compostos exigem todos os subcomandos
  permitidos; formas não-canônicas (`git -C ...`, `git -c ...`)
  ficam fora do padrão.
- **Ilustração, não receita** — confira a sintaxe na documentação
  oficial antes de salvar qualquer coisa. Um exemplo estrito seria uma
  forma exata e read-only, como `Bash(git status --short)`. As
  leituras do fluxo — `git diff`, `git diff --cached` — seguem o
  mesmo princípio: forma exata, read-only. Já um
  padrão largo como `Bash(git commit *)` cobre mais do que talvez você
  queira; formas `git -C`/`git -c` escapam dele; comandos compostos
  precisam de cada subcomando permitido; e uma regra `ask` em
  qualquer arquivo mesclado continua gerando prompt.
- **Nunca:** `Bash` sem padrão (allow-all de shell),
  `bypassPermissions`, ou qualquer política de bypass. Existe um
  modo "dontAsk" — mas este runbook nunca o recomenda: nele, uma
  chamada que geraria um `ask` pendente é negada em vez de
  perguntada, e o fluxo falha em silêncio em vez de receber sua
  aprovação.
- **Nenhuma promessa de ausência de prompt** antes de você inspecionar
  as settings efetivas da sessão (`deny` > `ask` > `allow`, mescladas
  entre arquivos: uma `ask` em qualquer nível continua pedindo).

## O que este runbook não promete

Este runbook **não promete ausência de prompts** em nenhum host:

- no OpenCode, a precedência documentada é a lista ordenada em que
  vence a última entrada que casa; o que não foi localizado na
  documentação oficial é a precedência entre um "Allow always"
  salvo e uma entrada `ask` do agente — nada é afirmado sobre essa;
- no Claude Code, a precedência documentada é `deny` > `ask` >
  `allow`: qualquer regra `ask` que bata continua pedindo
  aprovação, e as settings efetivas precisam ser inspecionadas antes
  de qualquer afirmação.

O que ele promete é só isto: o fluxo só começa com pedido explícito
seu; os passos são estreitos e auditáveis; os sinais de parada são
respeitados; a validação corre pelo validator, nunca pelo fluxo; e
nenhum prompt levantado pelo runtime é contornado. Se um prompt que
você gostaria de evitar permanece, isso é uma lacuna a reportar — não
um bypass a improvisar.
