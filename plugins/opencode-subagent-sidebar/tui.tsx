/**
 * opencode-subagent-sidebar
 *
 * Duas superfícies somente leitura no OpenCode TUI:
 *  - Sidebar ("sidebar.content"): seção colapsável "Orchestra" com a sessão raiz,
 *    um contador por família de agente (ex.: "builder  running 3") e, abaixo de
 *    cada grupo, uma sublista com cada execução rodando ("builder-1", "builder-2");
 *    e uma segunda seção colapsável, "Tarefas do maestro" (todowrite da sessão
 *    raiz — sempre a raiz, mesmo navegando num subagente).
 *  - Painel ("session.panel", aberto via /orchestra): cada filho rodando com o
 *    próprio tempo decorrido; clicar num filho abre a sessão dele; e a lista
 *    completa das tarefas do maestro, logo após as notas.
 *  - Ao clicar num subagente (na sidebar ou no painel), o plugin navega para a
 *    sessão dele e ABRE o painel Orchestra lá — o OpenCode esconde a sidebar em
 *    sessões filhas (parentID), então o painel ocupa o mesmo lugar à direita.
 *    Na sessão filha, clicar em "maestro" volta para a raiz.
 *  - Barra compacta ("session.composer.top"), só em sessões de subagente:
 *    "↩ maestro · builder-1 running 1m04s · tarefas 1/3", clicável para voltar.
 *
 * Nunca apaga, para ou arquiva sessões. Nada é logado.
 * Só exibe rótulos da whitelist / ordinais sintéticos e o conteúdo das tarefas do
 * todowrite (exceção documentada em MaestroTasks) — nunca ids, títulos ou prompts.
 */
import { Plugin } from "@opencode/plugin/tui"
import { createEffect, createMemo, createSignal, For, onCleanup, Show, type Accessor, type JSX } from "solid-js"

// ── Config ───────────────────────────────────────────────────────────────────

const TITLE = "Orchestra"
const PANEL_NAME = "orchestra.details"
const SLASH_NAME = "orchestra"
const AGENTS = ["maestro", "ranger", "designer", "builder", "scout", "researcher", "validator", "sentinel"]
const FALLBACK_AGENT = "subagente"
const ROOT_FALLBACK = "sessao"
const ORDER = [...AGENTS, FALLBACK_AGENT]
/** Agentes sempre visíveis na sidebar/painel, mesmo sem execuções. O da sessão raiz é omitido (já é a linha raiz). */
const PINNED_AGENTS = AGENTS
const MAX_CHILDREN = 64
const REFRESH_MS = 1000
const FRAME_MS = 100
/** Bolinha de idle — "•" (U+2022) ocupa a mesma célula, mas desenha menor que "●". Troque por "·" se quiser ainda menor. */
const IDLE_DOT = "•"
const FRAMES = ["⠋", "⠙", "⠹", "⠸", "⠼", "⠴", "⠦", "⠧", "⠇", "⠏"]
const TASKS_TITLE = "Tarefas do maestro"
/** Máximo de tarefas exibidas na sidebar; o restante vira "...e mais N". No painel não há limite. */
const MAX_TASK_ROWS = 6

// ── Tipos ────────────────────────────────────────────────────────────────────

type Rec = Record<string, unknown>
type Status = "running" | "idle" | "?"
type Tone = "base" | "muted" | "success" | "warning"
type Palette = Partial<Record<Tone, unknown>>
type SessionApi = Partial<Record<"get" | "root" | "family" | "list" | "status", (...args: string[]) => unknown>>
/** message.list/message.sync — aninhados em context.data.session.message. */
type MessageApi = Partial<Record<"list" | "sync", (...args: string[]) => unknown>>
type PanelApi = { open(name: string): unknown; close(): unknown; current(): unknown }
type RouterApi = { navigate(to: { type: "session"; sessionID: string }): unknown }

/** Status de um todo do todowrite; desconhecido → "pending". */
type TodoStatus = "pending" | "in_progress" | "completed" | "cancelled"
type Todo = { content: string; status: TodoStatus }
/** Par de APIs usado pelas tarefas: sessão (root/get) + session.message (list/sync). */
type TodoApi = { session?: SessionApi; message?: MessageApi }

type Child = { id: string; elapsedMs?: number; model?: string }
type Group = { agent: string; running: Child[] }
type Snapshot = {
  root: { id?: string; agent: string; status: Status; model?: string }
  groups: Group[]
  runningTotal: number
  unknown: number // filhos com status ilegível
  truncated: boolean // scan atingiu MAX_CHILDREN
  nodata: boolean // não foi possível descobrir a família
}

// ── Helpers ──────────────────────────────────────────────────────────────────

const isRec = (v: unknown): v is Rec => typeof v === "object" && v !== null
const str = (v: unknown) => (typeof v === "string" && v.length > 0 ? v : undefined)
const num = (v: unknown) => (typeof v === "number" && Number.isFinite(v) && v > 0 ? v : undefined)
/**
 * Epoch ms de um timestamp do host. No v2.5.0 SessionInfo.time.{busy,idle} chega
 * decodificado como Effect DateTime.Utc ({ epochMilliseconds }), não como número;
 * aceita também número cru e Date por segurança.
 */
const toMillis = (v: unknown) =>
  num(v) ?? (v instanceof Date ? num(v.getTime()) : isRec(v) ? num(v.epochMilliseconds) ?? num(v.epochMillis) : undefined)
const fn = (v: unknown) => (typeof v === "function" ? (v as (...a: unknown[]) => unknown) : undefined)

/** Engole exceções e rejeições de promises — o host nunca vê erro do plugin. */
function safe<T>(run: () => T): T | undefined {
  try {
    const r = run()
    if (isRec(r) && typeof r.then === "function") {
      ;(r as unknown as Promise<unknown>).then(undefined, () => {})
      return undefined // resultado assíncrono não serve para render síncrono
    }
    return r
  } catch {
    return undefined
  }
}

const agentOf = (v: unknown) => {
  const key = typeof v === "string" ? v.trim().toLowerCase() : ""
  return AGENTS.includes(key) ? key : undefined
}

function formatElapsed(ms: number): string {
  const s = Math.floor(Math.max(0, ms) / 1000)
  if (s < 60) return `${s}s`
  const m = Math.floor(s / 60)
  if (m < 60) return `${m}m${String(s % 60).padStart(2, "0")}s`
  const h = Math.floor(m / 60)
  return h < 24 ? `${h}h${String(m % 60).padStart(2, "0")}m` : ">=24h"
}

// ── Leitura de dados (síncrona, best-effort) ─────────────────────────────────

function makeReader(api: SessionApi | undefined) {
  const call = (m: keyof SessionApi, ...args: string[]) =>
    safe(() => (typeof api?.[m] === "function" ? api[m]!.apply(api, args) : undefined))

  const info = (id: string): Rec | undefined => {
    const v = call("get", id)
    return isRec(v) ? v : undefined
  }

  const status = (id: string): Status => {
    const v = call("status", id)
    const s = isRec(v) ? (v[id] ?? v.type ?? v.status) : v
    const t = isRec(s) ? s.type : s
    if (t === "running" || t === "busy") return "running"
    if (t === "idle") return "idle"
    return "?"
  }

  const rootOf = (id: string): string => {
    const v = call("root", id)
    return str(v) ?? (isRec(v) ? str(v.id) : undefined) ?? id
  }

  /** Filhos da raiz: family() quando existe, senão BFS por parentID em list(). */
  const children = (rootID: string): { items: { id: string; rec?: Rec }[]; truncated: boolean } | undefined => {
    const fam = call("family", rootID)
    if (Array.isArray(fam)) {
      const ids = [...new Set(fam.map(str).filter((x): x is string => !!x && x !== rootID))]
      return { items: ids.slice(0, MAX_CHILDREN).map((id) => ({ id })), truncated: ids.length > MAX_CHILDREN }
    }
    const list = call("list")
    if (!Array.isArray(list)) return undefined
    const byParent = new Map<string, Rec[]>()
    for (const r of list) {
      if (!isRec(r) || !str(r.id)) continue
      const parent = str(r.parentID)
      if (parent) byParent.set(parent, [...(byParent.get(parent) ?? []), r])
    }
    if (byParent.size === 0) return undefined // build não expõe parentID: indeterminável
    const items: { id: string; rec: Rec }[] = []
    const seen = new Set([rootID])
    const queue = [...(byParent.get(rootID) ?? [])]
    while (queue.length > 0 && items.length < MAX_CHILDREN) {
      const rec = queue.shift()!
      const id = str(rec.id)!
      if (seen.has(id)) continue
      seen.add(id)
      items.push({ id, rec })
      queue.push(...(byParent.get(id) ?? []))
    }
    return { items, truncated: queue.length > 0 }
  }

  return { info, status, rootOf, children }
}

/**
 * Tempo da run atual: time.busy = início da run mais recente, time.idle = fim
 * da anterior (ausente na primeira run). time.created nunca é usado.
 */
function elapsedOf(rec: Rec | undefined, now: number): number | undefined {
  const time = isRec(rec?.time) ? (rec!.time as Rec) : undefined
  const busy = toMillis(time?.busy)
  const idle = toMillis(time?.idle)
  if (busy === undefined || busy > now) return undefined
  if (idle !== undefined && busy <= idle) return undefined // busy de uma run que já terminou
  return now - busy
}

/**
 * Id do modelo da sessão (SessionInfo.model = { id, providerID, variant? } no v2.5.0).
 * Só o id é exibido ("claude-sonnet-4-5"); ausente → nenhuma linha de modelo.
 */
function modelOf(rec: Rec | undefined): string | undefined {
  const model = rec?.model
  return isRec(model) ? str(model.id) : str(model)
}

function buildSnapshot(api: SessionApi | undefined, sessionID: string | undefined, now: number): Snapshot {
  const empty: Snapshot = {
    root: { agent: ROOT_FALLBACK, status: "?" },
    groups: [],
    runningTotal: 0,
    unknown: 0,
    truncated: false,
    nodata: true,
  }
  if (!sessionID) return empty

  const read = makeReader(api)
  const rootID = read.rootOf(sessionID)
  const rootInfo = read.info(rootID)
  const root = {
    id: rootID,
    agent: agentOf(rootInfo?.agent) ?? ROOT_FALLBACK,
    status: read.status(rootID),
    model: modelOf(rootInfo),
  }

  // Grupos fixos: todo agente da whitelist (menos o da raiz) aparece desde o início
  // da sessão, mesmo com 0 execuções — não some quando o último filho termina.
  const groups = new Map<string, Group>(
    PINNED_AGENTS.filter((a) => a !== root.agent).map((agent) => [agent, { agent, running: [] }]),
  )
  const sorted = () => [...groups.values()].sort((a, b) => ORDER.indexOf(a.agent) - ORDER.indexOf(b.agent))

  const scan = read.children(rootID)
  if (!scan) return { ...empty, root, groups: sorted() }

  let unknown = 0
  let runningTotal = 0
  for (const { id, rec: listed } of scan.items) {
    const rec = read.info(id) ?? listed
    const agent = agentOf(rec?.agent) ?? FALLBACK_AGENT
    const group = groups.get(agent) ?? { agent, running: [] }
    groups.set(agent, group)
    const status = read.status(id)
    if (status === "running") {
      group.running.push({ id, elapsedMs: elapsedOf(rec, now), model: modelOf(rec) })
      runningTotal++
    } else if (status === "?") unknown++
  }

  return {
    root,
    groups: sorted(),
    runningTotal,
    unknown,
    truncated: scan.truncated,
    nodata: false,
  }
}

// ── Tarefas do maestro (todowrite da sessão raiz) ─────────────────────────────

/** Normaliza o status de um todo; desconhecido → "pending". */
const todoStatusOf = (v: unknown): TodoStatus =>
  v === "in_progress" || v === "completed" || v === "cancelled" ? v : "pending"

/** session.message.list(sessionID) — síncrono/reativo; undefined se o host não expuser. */
const messageList = (api: MessageApi | undefined, sessionID: string): unknown =>
  safe(() => (typeof api?.list === "function" ? api.list!.apply(api, [sessionID]) : undefined))

/**
 * Último state de todowrite concluído na mensagem (a última chamada vence), se
 * houver. Campos verificados do host: os items de tool vivem em message.content,
 * com item.type === "tool" e item.name === "todowrite".
 */
function lastTodoWrite(m: Rec): Rec | undefined {
  const items = m.content
  if (!Array.isArray(items)) return undefined
  let state: Rec | undefined
  for (const item of items) {
    if (!isRec(item) || item.type !== "tool") continue
    if (item.name !== "todowrite") continue
    const st = isRec(item.state) ? (item.state as Rec) : undefined
    if (st !== undefined && st.status === "completed") state = st
  }
  return state
}

/**
 * state.input.todos → Todo[]. Descarta entradas cujo content não é string
 * não-vazia; status desconhecido vira "pending". Sem lista → [].
 */
function parseTodos(state: Rec): Todo[] {
  const input = isRec(state.input) ? (state.input as Rec) : undefined
  const raw = input?.todos
  if (!Array.isArray(raw)) return []
  const out: Todo[] = []
  for (const item of raw) {
    if (!isRec(item)) continue
    const content = str(item.content)
    if (content === undefined) continue
    out.push({ content, status: todoStatusOf(item.status) })
  }
  return out
}

/**
 * Tarefas atuais do maestro — PURA: sem sync, sem efeitos. Resolve a raiz de
 * sessionID via session.root (nunca a sessão filha aberta), lê
 * session.message.list da raiz, corta no ponto de revert (só mensagens
 * anteriores a session.get(raiz).revert.messageID) e devolve os todos do último
 * todowrite concluído em mensagem com type "assistant" antes do corte — mesmo
 * se vier vazio (lista limpa é estado válido). Nada → [].
 */
function readTodos(api: TodoApi | undefined, sessionID: string | undefined): Todo[] {
  if (sessionID === undefined) return []
  const read = makeReader(api?.session)
  const rootID = read.rootOf(sessionID)
  const raw = messageList(api?.message, rootID)
  if (!Array.isArray(raw) || raw.length === 0) return []
  const msgs = raw.filter(isRec)
  const revert = read.info(rootID)?.revert
  const boundary = isRec(revert) ? str(revert.messageID) : undefined
  let cut = msgs.length
  if (boundary !== undefined) {
    const idx = msgs.findIndex((m) => str(m.id) === boundary)
    if (idx !== -1) cut = idx
  }
  for (let i = cut - 1; i >= 0; i--) {
    const m = msgs[i]
    if (m.type !== "assistant") continue
    const state = lastTodoWrite(m)
    if (state === undefined) continue
    return parseTodos(state)
  }
  return []
}

/** Raízes cujo message.sync já foi disparado — no máximo uma vez por raiz. */
const syncedRoots = new Set<string>()

/**
 * Fora do fluxo puro: se message.list da raiz está vazio/indisponível (ex.:
 * navegamos para um subagente e a raiz nunca foi carregada), dispara
 * message.sync(raiz) UMA vez por raiz, fire-and-forget (o safe engole a
 * rejeição). O ticker de 1s existente reavalia e exibe as tarefas quando o
 * sync chegar — nenhum polling extra é criado.
 */
function ensureRootSync(api: TodoApi | undefined, sessionID: string): void {
  const read = makeReader(api?.session)
  const rootID = read.rootOf(sessionID)
  if (syncedRoots.has(rootID)) return
  const raw = messageList(api?.message, rootID)
  if (Array.isArray(raw) && raw.length > 0) return
  if (typeof api?.message?.sync !== "function") return
  safe(() => api.message!.sync!.apply(api.message, [rootID]))
  syncedRoots.add(rootID)
}

// ── Derivações de exibição ───────────────────────────────────────────────────

const isPartial = (s: Snapshot) => s.truncated || s.unknown > 0
// Sem dados da família não dá para afirmar "0": o grupo fixo mostra "?".
const countText = (n: number, s: Snapshot) => (s.nodata ? "?" : `${n}${isPartial(s) ? "+" : ""}`)
const activeText = (s: Snapshot) => (s.nodata ? "?" : countText(s.runningTotal, s))
const timeMissing = (s: Snapshot) => s.groups.some((g) => g.running.some((c) => c.elapsedMs === undefined))
const hasRunning = (s: Snapshot) => s.root.status === "running" || s.runningTotal > 0
const statusTone = (s: Status): Tone => (s === "running" ? "success" : s === "idle" ? "muted" : "warning")
const activeTone = (s: Snapshot): Tone =>
  s.nodata || (s.runningTotal === 0 && isPartial(s)) ? "warning" : s.runningTotal > 0 ? "success" : "muted"
/** Ordem das tarefas: in_progress → pending → completed/cancelled (juntas). */
const TODO_RANK: Record<TodoStatus, number> = { in_progress: 0, pending: 1, completed: 2, cancelled: 2 }
/** Estável dentro de cada categoria (empate decide pelo índice original). */
const sortTodos = (todos: Todo[]): Todo[] =>
  todos.map((todo, i) => ({ todo, i })).sort((a, b) => TODO_RANK[a.todo.status] - TODO_RANK[b.todo.status] || a.i - b.i).map((x) => x.todo)
const hasTaskRunning = (todos: Todo[]): boolean => todos.some((t) => t.status === "in_progress")
const doneCount = (todos: Todo[]): number => todos.filter((t) => t.status === "completed").length

// ── Hooks ────────────────────────────────────────────────────────────────────

/** Contador que só avança enquanto `active()` for true; limpa no unmount. */
function useTicker(ms: number, active: Accessor<boolean>): Accessor<number> {
  const [n, setN] = createSignal(0)
  createEffect(() => {
    if (!active()) return
    const id = setInterval(() => setN((x) => x + 1), ms)
    onCleanup(() => clearInterval(id))
  })
  return n
}

/** Snapshot reavaliado a cada REFRESH_MS (leituras síncronas e limitadas). */
function useSnapshot(session: SessionApi | undefined, input: Accessor<unknown>): Accessor<Snapshot> {
  const tick = useTicker(REFRESH_MS, () => true)
  return createMemo(() => {
    tick()
    const i = input()
    return buildSnapshot(session, isRec(i) ? str(i.sessionID) : undefined, Date.now())
  })
}

/**
 * Tarefas do maestro, reavaliadas no mesmo ticker de 1s do snapshot. O sync da
 * raiz dispara ao lado, no createEffect — nunca dentro do readTodos puro.
 */
function useTodos(api: TodoApi | undefined, input: Accessor<unknown>): Accessor<Todo[]> {
  const tick = useTicker(REFRESH_MS, () => true)
  const sid = (): string | undefined => {
    const i = input()
    return isRec(i) ? str(i.sessionID) : undefined
  }
  const todos = createMemo(() => {
    tick()
    return readTodos(api, sid())
  })
  createEffect(() => {
    tick()
    const id = sid()
    if (id !== undefined) ensureRootSync(api, id)
  })
  return todos
}

function useFrame(active: Accessor<boolean>): Accessor<string> {
  const tick = useTicker(FRAME_MS, active)
  return () => FRAMES[tick() % FRAMES.length]
}

function resolvePalette(theme: unknown): Palette {
  const at = (...path: string[]) => path.reduce<unknown>((cur, k) => (isRec(cur) ? cur[k] : undefined), theme) ?? undefined
  const base = at("text", "base")
  return {
    base,
    muted: at("text", "muted") ?? base,
    success: at("text", "feedback", "success", "base") ?? base,
    warning: at("text", "feedback", "warning", "base") ?? base,
  }
}

// ── Componentes ──────────────────────────────────────────────────────────────

type Ctx = { pal: Palette; frame: Accessor<string> }

function Txt(p: { ctx: Ctx; tone: Tone; children: JSX.Element }) {
  return <span style={p.ctx.pal[p.tone] === undefined ? {} : { fg: p.ctx.pal[p.tone] }}>{p.children}</span>
}

function Glyph(p: { ctx: Ctx; status: Status }) {
  return (
    <Show
      when={p.status === "running"}
      fallback={<Txt ctx={p.ctx} tone={statusTone(p.status)}>{p.status === "idle" ? `${IDLE_DOT} ` : "? "}</Txt>}
    >
      <Txt ctx={p.ctx} tone="success">{`${p.ctx.frame()} `}</Txt>
    </Show>
  )
}

/** Uma linha: [indent][glyph] label ........ status — mesmo layout da sidebar MCP nativa. */
function Row(p: {
  ctx: Ctx
  label: string
  labelTone?: Tone
  right?: string
  rightTone?: Tone
  glyph?: Status
  indent?: number
  onClick?: () => void
  /** true → dispara no onMouseDown (só o cabeçalho novo usa); padrão mantém onMouseUp. */
  mouseDown?: boolean
}) {
  return (
    <box
      flexDirection="row"
      gap={1}
      width="100%"
      justifyContent="space-between"
      onMouseDown={p.mouseDown === true ? p.onClick : undefined}
      onMouseUp={p.mouseDown === true ? undefined : p.onClick}
    >
      <text flexGrow={1} flexShrink={1} minWidth={0} wrapMode="none" truncate>
        {" ".repeat(p.indent ?? 0)}
        <Show when={p.glyph}>{(g) => <Glyph ctx={p.ctx} status={g()} />}</Show>
        <Txt ctx={p.ctx} tone={p.labelTone ?? "base"}>{p.label}</Txt>
      </text>
      <Show when={p.right}>
        <text flexShrink={0} wrapMode="none">
          <Txt ctx={p.ctx} tone={p.rightTone ?? "base"}>{p.right}</Txt>
        </text>
      </Show>
    </box>
  )
}

const Spacer = () => <text>{" "}</text>

/**
 * Linha do modelo, logo abaixo da execução: alinhada à direita (embaixo do status),
 * em tom muted. Id longo é truncado; sem modelo, a linha não existe.
 * Mesmo clique da linha de cima, para a área clicável cobrir as duas.
 */
function ModelRow(p: { ctx: Ctx; model?: string; indent: number; onClick?: () => void }) {
  return (
    <Show when={p.model}>
      {(model) => (
        <box flexDirection="row" width="100%" justifyContent="flex-end" paddingLeft={p.indent} onMouseUp={p.onClick}>
          <text flexShrink={1} minWidth={0} wrapMode="none" truncate>
            <Txt ctx={p.ctx} tone="muted">{model()}</Txt>
          </text>
        </box>
      )}
    </Show>
  )
}

function Notes(p: { ctx: Ctx; snap: Snapshot; timeMissing?: boolean }) {
  return (
    <>
      <Show when={p.snap.unknown > 0}>
        <Row ctx={p.ctx} indent={2} labelTone="warning" label={`${p.snap.unknown} ? (status indisponível)`} />
      </Show>
      <Show when={p.snap.truncated}>
        <Row ctx={p.ctx} indent={2} labelTone="muted" label="(+… scan limitado)" />
      </Show>
      <Show when={p.snap.nodata}>
        <Row ctx={p.ctx} indent={2} labelTone="muted" label="(sem dados)" />
      </Show>
      <Show when={p.timeMissing}>
        <Row ctx={p.ctx} indent={2} labelTone="muted" label="(tempo indisponível)" />
      </Show>
    </>
  )
}

/**
 * Uma tarefa: indicador de estado + conteúdo — uma linha só, sem quebra; trunca na
 * largura disponível. Glyph e tons são funções lidas DENTRO do JSX, para o spinner
 * de "in_progress" acompanhar o frame (o corpo do componente roda uma vez só).
 */
function TaskRow(p: { ctx: Ctx; todo: Todo; indent: number }) {
  const glyph = () =>
    p.todo.status === "in_progress"
      ? `${p.ctx.frame()}   `
      : p.todo.status === "completed"
        ? "[✓] "
        : p.todo.status === "cancelled"
          ? "[-] "
          : "[ ] "
  const glyphTone = (): Tone =>
    p.todo.status === "in_progress" ? "success" : p.todo.status === "pending" ? "base" : "muted"
  const textTone = (): Tone => (p.todo.status === "completed" || p.todo.status === "cancelled" ? "muted" : "base")
  return (
    <box flexDirection="row" width="100%">
      <text flexGrow={1} flexShrink={1} minWidth={0} wrapMode="none" truncate>
        {" ".repeat(p.indent)}
        <Txt ctx={p.ctx} tone={glyphTone()}>{glyph()}</Txt>
        <Txt ctx={p.ctx} tone={textTone()}>{p.todo.content}</Txt>
      </text>
    </box>
  )
}

/**
 * Lista de tarefas compartilhada por sidebar e painel: ordenada (in_progress →
 * pending → completed/cancelled, estável), até `limit` linhas e, quando sobra,
 * "...e mais N" em muted.
 */
function TaskRows(p: { ctx: Ctx; todos: Todo[]; indent: number; limit: number }) {
  const sorted = () => sortTodos(p.todos)
  const rest = () => sorted().length - Math.min(sorted().length, p.limit)
  return (
    <>
      <For each={sorted().slice(0, p.limit)}>{(todo) => <TaskRow ctx={p.ctx} todo={todo} indent={p.indent} />}</For>
      <Show when={rest() > 0}>
        <Row ctx={p.ctx} indent={p.indent} labelTone="muted" label={`...e mais ${rest()}`} />
      </Show>
    </>
  )
}

/**
 * "Tarefas do maestro" — segunda seção da sidebar, em slot próprio registrado
 * depois da "Orchestra". Mostra sempre as tarefas da RAIZ, mesmo navegando
 * num subagente, e some quando não há tarefas.
 *
 * Exceção intencional à regra "nunca exibir texto livre" do cabeçalho deste
 * arquivo: esta seção mostra exclusivamente o CONTEÚDO das tarefas do
 * todowrite do maestro (state.input.todos) — nenhum id, título ou prompt, e
 * nenhum outro texto livre vaza para a UI.
 */
function MaestroTasks(p: { input: unknown; session?: SessionApi; message?: MessageApi; theme?: unknown }) {
  const [open, setOpen] = createSignal(true)
  const todos = useTodos({ session: p.session, message: p.message }, () => p.input)
  const ctx: Ctx = { pal: resolvePalette(p.theme), frame: useFrame(() => open() && hasTaskRunning(todos())) }
  const total = () => todos().length
  return (
    <Show when={total() > 0}>
      <box flexDirection="column" width="100%">
        <Spacer />
        <Row
          ctx={ctx}
          label={`${open() ? "▾" : "▸"} ${TASKS_TITLE}`}
          right={`${doneCount(todos())}/${total()}`}
          rightTone="muted"
          mouseDown={true}
          onClick={() => setOpen((v) => !v)}
        />
        <Show when={open()}>
          <TaskRows ctx={ctx} todos={todos()} indent={0} limit={MAX_TASK_ROWS} />
        </Show>
      </box>
    </Show>
  )
}

/** Grupos recolhidos, por agente. Vive no componente da superfície para sobreviver aos refreshes. */
type Collapsed = { isOpen(agent: string): boolean; toggle(agent: string): void }

function useCollapsed(): Collapsed {
  const [closed, setClosed] = createSignal<ReadonlySet<string>>(new Set())
  return {
    isOpen: (agent) => !closed().has(agent),
    toggle: (agent) =>
      setClosed((prev) => {
        const next = new Set(prev)
        if (next.has(agent)) next.delete(agent)
        else next.add(agent)
        return next
      }),
  }
}

/**
 * Linha do grupo + sublista. Clique no grupo (opção A):
 *  - 1 execução rodando  → abre a sessão dela (se houver router);
 *  - 2+ execuções        → abre/fecha a sublista (chevron ▾/▸);
 *  - 0                   → nada.
 */
function GroupBlock(p: {
  ctx: Ctx
  snap: Snapshot
  agent: string
  indent: number
  childIndent: number
  collapsed: Collapsed
  onOpen?: (sessionID: string) => void
}) {
  const group = (): Group => p.snap.groups.find((g) => g.agent === p.agent) ?? { agent: p.agent, running: [] }
  const n = () => group().running.length
  const expandable = () => n() > 1
  const expanded = () => !expandable() || p.collapsed.isOpen(p.agent)
  const onClick = () => {
    if (expandable()) return () => p.collapsed.toggle(p.agent)
    const only = group().running[0]
    return only && p.onOpen ? () => p.onOpen!(only.id) : undefined
  }
  return (
    <>
      <Row
        ctx={p.ctx}
        indent={p.indent}
        glyph={n() > 0 ? "running" : "idle"}
        label={expandable() ? `${p.agent} ${expanded() ? "▾" : "▸"}` : p.agent}
        labelTone={n() > 0 ? "base" : "muted"}
        right={`running ${countText(n(), p.snap)}`}
        rightTone={n() > 0 ? "success" : "muted"}
        onClick={onClick()}
      />
      <Show when={expanded()}>
        <ChildRows ctx={p.ctx} group={group()} indent={p.childIndent} onOpen={p.onOpen} />
      </Show>
    </>
  )
}

/**
 * Sublista do grupo: uma linha por execução rodando ("builder-1", "builder-2"…),
 * com o mesmo spinner (frame compartilhado) da linha do grupo e o próprio tempo.
 * Clicável só quando há router: abre a sessão daquele filho.
 */
function ChildRows(p: { ctx: Ctx; group: Group; indent: number; onOpen?: (sessionID: string) => void }) {
  return (
    <For each={p.group.running}>
      {(child, i) => {
        const open = p.onOpen ? () => p.onOpen!(child.id) : undefined
        return (
          <>
            <Row
              ctx={p.ctx}
              indent={p.indent}
              glyph="running"
              label={`${p.group.agent}-${i() + 1}`}
              right={child.elapsedMs === undefined ? "running" : `running ${formatElapsed(child.elapsedMs)}`}
              rightTone="success"
              onClick={open}
            />
            <ModelRow ctx={p.ctx} model={child.model} indent={p.indent + 2} onClick={open} />
          </>
        )
      }}
    </For>
  )
}

/**
 * Navega para a sessão do filho e abre o painel Orchestra NELA: o OpenCode nunca
 * mostra a sidebar numa sessão com parentID, então o painel (mesmo lugar, à
 * direita) mantém agentes e tarefas visíveis. route.navigate é síncrono e o
 * painel é preso ao sessionID, então o open logo após o navigate já mira o filho;
 * se o host recusar (open → false), tenta de novo no próximo tick.
 */
function makeOpenChild(router?: RouterApi, panel?: PanelApi) {
  if (!router) return undefined
  return (sessionID: string) => {
    const ok = safe(() => (router.navigate({ type: "session", sessionID }), true))
    if (!ok || !panel) return
    const opened = safe(() => panel.open(PANEL_NAME))
    if (opened !== true) setTimeout(() => safe(() => panel.open(PANEL_NAME)), 0)
  }
}

/**
 * Volta para a sessão raiz (maestro). Lá a sidebar volta sozinha: o painel aberto
 * pertence à sessão filha, então não cobre a raiz.
 */
function makeOpenRoot(router?: RouterApi) {
  if (!router) return undefined
  return (rootID: string) => safe(() => router.navigate({ type: "session", sessionID: rootID }))
}

function OrchestraSidebar(p: {
  input: unknown
  session?: SessionApi
  theme?: unknown
  router?: RouterApi
  panel?: PanelApi
}) {
  const [open, setOpen] = createSignal(true)
  const snap = useSnapshot(p.session, () => p.input)
  const ctx: Ctx = { pal: resolvePalette(p.theme), frame: useFrame(() => open() && hasRunning(snap())) }
  const openChild = makeOpenChild(p.router, p.panel)
  const collapsed = useCollapsed()

  return (
    <box flexDirection="column" width="100%">
      <Row
        ctx={ctx}
        label={`${open() ? "▾" : "▸"} ${TITLE}`}
        right={`[${activeText(snap())} ativos]`}
        rightTone={activeTone(snap())}
        onClick={() => setOpen((v) => !v)}
      />
      <Show when={open()}>
        <Row
          ctx={ctx}
          glyph={snap().root.status}
          label={snap().root.agent}
          right={snap().root.status}
          rightTone={statusTone(snap().root.status)}
        />
        <For each={snap().groups.map((g) => g.agent)}>
          {(agent) => (
            <GroupBlock
              ctx={ctx}
              snap={snap()}
              agent={agent}
              indent={0}
              childIndent={4}
              collapsed={collapsed}
              onOpen={openChild}
            />
          )}
        </For>
        <Notes ctx={ctx} snap={snap()} timeMissing={timeMissing(snap())} />
      </Show>
    </box>
  )
}

function OrchestraDetails(p: {
  input: unknown
  session?: SessionApi
  message?: MessageApi
  theme?: unknown
  panel?: PanelApi
  router?: RouterApi
  commandRegistered: boolean
}) {
  const snap = useSnapshot(p.session, () => p.input)
  const tasks = useTodos({ session: p.session, message: p.message }, () => p.input)
  const ctx: Ctx = {
    pal: resolvePalette(p.theme),
    frame: useFrame(() => hasRunning(snap()) || hasTaskRunning(tasks())),
  }
  const inputClose = () => (isRec(p.input) ? fn(p.input.close) : undefined)
  const openChild = makeOpenChild(p.router, p.panel)
  const openRoot = makeOpenRoot(p.router)
  const collapsed = useCollapsed()
  // Estamos numa sessão de subagente quando a sessão do painel não é a raiz.
  const inChild = (): boolean => {
    const sid = isRec(p.input) ? str(p.input.sessionID) : undefined
    const rootID = snap().root.id
    return sid !== undefined && rootID !== undefined && sid !== rootID
  }
  const backToRoot = () => {
    const rootID = snap().root.id
    if (openRoot && rootID && inChild()) openRoot(rootID)
  }
  const close = () => {
    const c = inputClose()
    safe(() => (c ? c.call(p.input) : p.panel?.close()))
  }

  return (
    <box flexDirection="column" width="100%">
      <Row ctx={ctx} label={`${TITLE} (detalhes)`} right={`[${activeText(snap())} ativos]`} rightTone={activeTone(snap())} />
      <Spacer />
      <Row
        ctx={ctx}
        glyph={snap().root.status}
        label={inChild() && openRoot ? `↩ ${snap().root.agent}` : snap().root.agent}
        right={snap().root.status}
        rightTone={statusTone(snap().root.status)}
        onClick={openRoot && inChild() ? backToRoot : undefined}
      />
      <For each={snap().groups.map((g) => g.agent)}>
        {(agent) => (
          <GroupBlock
            ctx={ctx}
            snap={snap()}
            agent={agent}
            indent={2}
            childIndent={6}
            collapsed={collapsed}
            onOpen={openChild}
          />
        )}
      </For>
      <Notes ctx={ctx} snap={snap()} timeMissing={timeMissing(snap())} />
      <Show when={tasks().length > 0}>
        <Spacer />
        <Row ctx={ctx} indent={2} label={TASKS_TITLE} right={`${doneCount(tasks())}/${tasks().length}`} rightTone="muted" />
        <TaskRows ctx={ctx} todos={tasks()} indent={2} limit={Infinity} />
      </Show>
      <Show when={p.router && snap().runningTotal > 0}>
        <Row ctx={ctx} indent={2} labelTone="muted" label="(clique num filho para abrir a sessão dele)" />
      </Show>
      <Spacer />
      <Show when={p.commandRegistered || inputClose()}>
        <Row
          ctx={ctx}
          indent={2}
          labelTone="muted"
          label={p.commandRegistered ? `(fechar: /${SLASH_NAME})` : "(fechar: clique nesta linha)"}
          onClick={inputClose() || p.panel ? close : undefined}
        />
      </Show>
    </box>
  )
}

/**
 * Barra compacta acima da caixa de texto ("session.composer.top"), SÓ em sessões de
 * subagente (sessão ≠ raiz) — onde o OpenCode esconde a sidebar. Uma linha:
 * "↩ maestro · builder-1 running 1m04s · tarefas 1/3"; clique volta para a raiz.
 * Na sessão raiz não desenha nada (a sidebar já mostra tudo).
 */
function ChildBar(p: { input: unknown; session?: SessionApi; message?: MessageApi; theme?: unknown; router?: RouterApi }) {
  const snap = useSnapshot(p.session, () => p.input)
  const todos = useTodos({ session: p.session, message: p.message }, () => p.input)
  const sid = (): string | undefined => (isRec(p.input) ? str(p.input.sessionID) : undefined)
  const inChild = (): boolean => {
    const id = sid()
    const rootID = snap().root.id
    return id !== undefined && rootID !== undefined && id !== rootID
  }
  // Ordinal sintético + tempo deste filho, achados no snapshot (nunca o id cru).
  const self = (): { label: string; status: string; running: boolean } => {
    const id = sid()
    for (const g of snap().groups) {
      const i = g.running.findIndex((c) => c.id === id)
      if (i !== -1) {
        const ms = g.running[i].elapsedMs
        return { label: `${g.agent}-${i + 1}`, status: ms === undefined ? "running" : `running ${formatElapsed(ms)}`, running: true }
      }
    }
    const rec = id !== undefined ? makeReader(p.session).info(id) : undefined
    return { label: agentOf(rec?.agent) ?? FALLBACK_AGENT, status: "idle", running: false }
  }
  const ctx: Ctx = { pal: resolvePalette(p.theme), frame: useFrame(() => inChild() && self().running) }
  const openRoot = makeOpenRoot(p.router)
  const back = () => {
    const rootID = snap().root.id
    if (openRoot && rootID) openRoot(rootID)
  }
  return (
    <Show when={inChild()}>
      <box flexDirection="row" width="100%" onMouseUp={openRoot ? back : undefined}>
        <text flexGrow={1} flexShrink={1} minWidth={0} wrapMode="none" truncate>
          <Txt ctx={ctx} tone="base">{`↩ ${snap().root.agent}`}</Txt>
          <Txt ctx={ctx} tone="muted">{" · "}</Txt>
          <Show when={self().running} fallback={<Txt ctx={ctx} tone="muted">{`${IDLE_DOT} `}</Txt>}>
            <Txt ctx={ctx} tone="success">{`${ctx.frame()} `}</Txt>
          </Show>
          <Txt ctx={ctx} tone="base">{`${self().label} `}</Txt>
          <Txt ctx={ctx} tone={self().running ? "success" : "muted"}>{self().status}</Txt>
          <Show when={todos().length > 0}>
            <Txt ctx={ctx} tone="muted">{` · tarefas ${doneCount(todos())}/${todos().length}`}</Txt>
          </Show>
        </text>
      </box>
    </Show>
  )
}

// ── APIs do host (feature-detected) ──────────────────────────────────────────

function panelApi(ui: unknown): PanelApi | undefined {
  const panel = isRec(ui) ? ui.panel : undefined
  if (!isRec(panel)) return undefined
  const [open, close, current] = [fn(panel.open), fn(panel.close), fn(panel.current)]
  if (!open || !close || !current) return undefined
  return {
    open: (name) => open.call(panel, name),
    close: () => close.call(panel),
    current: () => current.call(panel),
  }
}

function routerApi(ui: unknown): RouterApi | undefined {
  const router = isRec(ui) ? ui.router : undefined
  const navigate = isRec(router) ? fn(router.navigate) : undefined
  return navigate ? { navigate: (to) => navigate.call(router, to) } : undefined
}

function registerCommand(keymap: unknown, panel: PanelApi | undefined): boolean {
  const layer = isRec(keymap) ? fn(keymap.layer) : undefined
  if (!layer || !panel) return false
  const toggle = () =>
    safe(() => {
      const cur = panel.current()
      return isRec(cur) && cur.name === PANEL_NAME ? panel.close() : panel.open(PANEL_NAME)
    })
  try {
    safe(() =>
      layer.call(keymap, () => ({
        mode: "global",
        commands: [
          {
            id: PANEL_NAME,
            title: "Orchestra: abrir/fechar detalhes",
            palette: true,
            slash: { name: SLASH_NAME },
            run: toggle,
          },
        ],
      })),
    )
    return true
  } catch {
    return false
  }
}

// ── Setup ────────────────────────────────────────────────────────────────────

function setup(context: Rec): void {
  const ui = context?.ui
  const slot = isRec(ui) ? fn(ui.slot) : undefined
  if (!slot) return

  const data = context.data
  const sessionRec = isRec(data) && isRec(data.session) ? data.session : undefined
  const session = sessionRec as SessionApi | undefined
  // Caminho verificado do host: message.list/sync vivem aninhados em context.data.session.message.
  const message = (sessionRec !== undefined && isRec(sessionRec.message) ? sessionRec.message : undefined) as MessageApi | undefined
  const theme = context.theme
  const panel = panelApi(ui)
  const router = routerApi(ui)
  const commandRegistered = registerCommand(context.keymap, panel)

  safe(() =>
    slot.call(ui, {
      append: "sidebar.content",
      render: (input: unknown) => safe(() => <OrchestraSidebar input={input} session={session} theme={theme} router={router} panel={panel} />) ?? null,
    }),
  )

  // Segunda seção da sidebar, sempre registrada depois da "Orchestra".
  safe(() =>
    slot.call(ui, {
      append: "sidebar.content",
      render: (input: unknown) => safe(() => <MaestroTasks input={input} session={session} message={message} theme={theme} />) ?? null,
    }),
  )

  // Barra compacta acima da caixa de texto — só aparece em sessões de subagente.
  safe(() =>
    slot.call(ui, {
      append: "session.composer.top",
      render: (input: unknown) =>
        safe(() => <ChildBar input={input} session={session} message={message} theme={theme} router={router} />) ?? null,
    }),
  )

  safe(() =>
    slot.call(ui, {
      append: "session.panel",
      render: (input: unknown) => {
        if (!isRec(input) || input.name !== PANEL_NAME) return null
        return (
          safe(() => (
            <OrchestraDetails
              input={input}
              session={session}
              message={message}
              theme={theme}
              panel={panel}
              router={router}
              commandRegistered={commandRegistered}
            />
          )) ?? null
        )
      },
    }),
  )
}

export default Plugin.define({ id: "opencode-subagent-sidebar", setup })