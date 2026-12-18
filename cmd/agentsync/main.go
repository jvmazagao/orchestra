// Command orchestra validates agent kits and, as an explicit opt-in,
// installs a kit's fixed roles and starter skills into the OpenCode V2
// GLOBAL configuration or into Claude Code's user-level configuration,
// or updates the models of already installed OpenCode agents.
//
// All write commands are global-only, never touch project-level
// configuration, and never blindly overwrite existing skill assets.
// Existing global OpenCode agent files follow a fixed, user-confirmed
// rule: the model line in each of the seven agents/<id>.md files is the
// one field an install preserves — every other field is freshly
// composed under that model, so a byte-identical file is a true no-op,
// and a different regular file is REPLACED after a unique timestamped
// backup of its original bytes and mode. An installation from an older
// kit layout is migrated automatically — every changed legacy file,
// whoever wrote it, is pre-checked, backed up per file, rolled back
// on any failure — and a migrated file keeps its own model. Existing
// starter skill directories
// are preserved untouched (only missing skills are created). Every
// other conflicting, ambiguous, or unsafe state is refused instead of
// guessed. orchestra install opencode prompts interactively for an
// explicit model choice only for NEW agents — agents whose global
// file already exists keep their own files' models and are never
// prompted, so a rerun with nothing new to create needs no terminal —
// while orchestra models opencode deliberately prompts for all seven; a
// prompted run without an interactive terminal fails closed before
// any write. The Claude Code install is non-interactive: every
// agent is generated with Claude Code's documented "model: inherit",
// so no model is enumerated or prompted for; the researcher — an
// independent research principal invoked directly, never a maestro
// child — preloads its three research skills, and the scout and the
// researcher are both generated without a shell tool. The builder —
// maestro's implementation child — is generated with the Bash tool
// backing its approval-gated, filesystem-only shell and with the
// Skill tool, Claude Code's skill-invocation tool: both coarse
// availability bounds only, with the per-call user approval and the
// behavioral skill-use limit — nothing preloaded, a skill invoked
// only as the task spec grants it — stated in its generated file,
// and it never runs verification. The
// validator — a post-implementation verification child of maestro —
// is generated with the Bash tool as a conditional, approval-gated
// availability bound only, and it never runs the user's validation
// suite itself.
// Against existing
// user-level Claude Code state that install is BEST EFFORT by
// explicit user choice: a safe, cleanly identified collision is
// replaced after a unique backup, an unsafe or ambiguous one is
// skipped and reported (exit 0, PARTIAL / INCOMPLETE), while an
// invalid kit, an infeasible fixed mapping, and any failure during
// the writes stay hard failures.
package main

import (
	"bufio"
	"errors"
	"flag"
	"fmt"
	"os"
	"path/filepath"
	"strconv"
	"strings"

	"agentkit/internal/claudeinstall"
	"agentkit/internal/kit"
	"agentkit/internal/opencodeinstall"
	"agentkit/internal/orchestraupdate"
)

const usageText = `orchestra — validate an agent kit, or install it in OpenCode or Claude Code (opt-in, global-only)

Usage:
  orchestra           the interactive menu (the default when no command
                      is given; the same as "orchestra interactive")
  orchestra validate [--kit path]
  orchestra install opencode --global [--kit path] [--dry-run]
  orchestra install claude --global [--kit path] [--dry-run]
  orchestra models opencode --global [--kit path] [--dry-run]
  orchestra plugin install opencode-subagent-sidebar --global [--kit path] [--dry-run]
  orchestra update
  orchestra version

Commands:
  validate            validate the kit's schemas and cross-references
  install opencode    install the kit's fixed roles and starter skills into
                      OpenCode V2 global configuration only (never project
                      configuration)
  install claude      install the kit's fixed roles and starter skills into
                      Claude Code's user-level configuration only
                      (~/.claude/agents and ~/.claude/skills; never project
                      configuration, and never ~/.claude/settings.json)
  interactive         run the interactive menu — install, models, uninstall,
                      and update as terminal prompt flows over the exact
                      handlers the direct commands run; a real terminal is
                      required
  models opencode     change ONLY the model of the seven globally installed,
                      agentsync-managed OpenCode agents; nothing else is
                      touched
  plugin install      install one named plugin into OpenCode V2 global
                      configuration only (never project configuration, and
                      never the global config file). Exactly one plugin
                      exists today: opencode-subagent-sidebar, the
                      experimental, non-live subagent sidebar panel
  uninstall opencode  move the kit's RECORDED OpenCode agents from
                      ~/.config/opencode/agents into a unique new backup
                      directory under the same root's
                      .orchestra/backups/uninstall/ (--global required,
                      --dry-run previews); nothing is deleted and no skill,
                      plugin, configuration, or prior backup is touched
  uninstall claude    move the kit's RECORDED Claude Code agents from
                      ~/.claude/agents into a unique new backup directory
                      under the same root's .orchestra/backups/uninstall/
                      (--global required, --dry-run previews); nothing is
                      deleted and no skill, configuration, settings.json,
                      or prior backup is touched
  uninstall cli       move the orchestra command link
                      (~/.local/bin/orchestra) into a unique new backup
                      directory under ~/.local/share/orchestra/backups/
                      uninstall/ (--dry-run previews); the managed bundles
                      under ~/opt are kept, never deleted, and PATH and
                      shell startup files are never touched
  update              install the latest stable public release of the
                      jvmazagao/orchestra repository into the managed
                      layout under HOME (~/opt/orchestra-<tag>-<os>-<arch>/
                      plus the ~/.local/bin/orchestra command link), over
                      anonymous public HTTPS only; the previous bundle is
                      kept, never deleted
  version             print the build version; release builds inject it with
                      -ldflags "-X main.version=<tag>" and local builds show
                      dev

Kit source resolution (the --kit default of every command):
  1. An explicit --kit path always wins and never falls back: it must name
     an existing directory, and the command then validates the kit inside
     it exactly as before.
  2. Without --kit, the PACKAGED kit wins first: a real (non-symlink) kit/
     directory directly next to the orchestra executable's real path
     (symlinks resolved), holding the kit and marked by a
     kit/agentsync.yaml regular file. That layout — the executable beside
     the kit/ it serves — makes every command runnable from any current
     directory, which is what the packaged build provides.
  3. A kit/ that exists but is NOT a valid packaged kit — a symlink or
     non-directory kit/, or a missing or non-regular kit/agentsync.yaml
     marker — fails closed with an error instead of silently switching
     sources; repair the packaged kit or pass --kit explicitly.
  4. With no adjacent packaged kit, the current directory is used ONLY
     when it is itself a kit root (an agentsync.yaml regular file): the
     original workflow of running from a kit checkout — a local go run
     from the repository works exactly this way.
  5. Anything else — no packaged kit and a current directory that is not
     a kit root — is a clear error naming --kit <path>. No upward, home,
     or registry search is ever performed.

Flags (validate):
  --kit path          path to the kit directory to validate (default: the
                      packaged kit beside the orchestra executable, else the
                      current directory when it is a kit root)

Flags (install opencode / models opencode):
  --global            required: the only supported scope. Project configuration
                      is never read for changes or written.
  --kit path          path to the validated kit directory (install source, or
                      template source for models; default: the packaged kit
                      beside the orchestra executable, else the current
                      directory when it is a kit root)
  --dry-run           interactive preview: prompts exactly like a real run and
                      writes nothing

Flags (install claude):
  --global            required: the only supported scope. Project configuration
                      is never read for changes or written.
  --kit path          path to the validated kit directory (install source;
                      default: the packaged kit beside the orchestra
                      executable, else the current directory when it is a
                      kit root)
  --dry-run           print the full plan and write nothing

Flags (plugin install opencode-subagent-sidebar):
  --global            required: the only supported scope. Project configuration
                      is never read for changes or written, and neither is the
                      global config file.
  --kit path          path to the kit directory holding the plugin source
                      (default: the packaged kit beside the orchestra
                      executable, else the current directory when it is a
                      kit root)
  --dry-run           print the full plan and write nothing

Flags (uninstall opencode / uninstall claude):
  --global            required: the only supported scope. Project configuration
                      is never read for changes or written.
  --dry-run           print the full plan and write nothing; no terminal is
                      needed

Flags (uninstall cli):
  --dry-run           print the full plan and write nothing; no terminal is
                      needed

Flags (interactive):
  (none)              every flow renders its own terminal prompts; a run
                      without an interactive terminal fails closed

Model choices (install opencode / models opencode):
  - No default or inherited model is ever written. Who gets prompted:
    install prompts only NEW agents — the fixed roles whose global
    agents/<id>.md does not exist; an agent whose file already exists
    instead keeps the valid model line already in that file (the one
    field an install preserves — every other field is freshly
    composed), and an existing file without a valid model line refuses
    the run rather than being silently overwritten. With no new agents,
    install prompts nothing and runs non-interactively. models prompts
    all seven fixed agents: it is a model-only update, so every agent
    gets an explicit new choice.
  - The documented ` + "`opencode models`" + ` command is invoked to list your available
    models (no undocumented flags are passed; there is no documented --json).
    Pick by list number, or type a listed ID. Empty, placeholder, or malformed
    choices are rejected; every prompted choice is required before anything
    is written. If the listing cannot be run or parsed, the command fails closed.
  - A prompted run without an interactive terminal fails closed before
    any write; an install with no new agents needs no terminal.
  - --dry-run prompts the same way and is a full interactive preview; it
    writes nothing.

Install behavior (opencode):
  - The kit is re-validated first; an invalid kit installs nothing.
  - Fixed roles maestro, ranger, designer, builder, scout, researcher,
    validator become
    global agents (~/.config/opencode/agents/<id>.md) — researcher as a
    primary agent you select explicitly, with default_agent still naming
    maestro for sessions that have not chosen one; starter skills
    context-task, competitive-brief, metrics-review,
    product-brainstorming, roadmap-update, sprint-planning,
    stakeholder-update, synthesize-research, write-spec, commit-pr,
    web-research, docs-research, papers-research, react, python, go,
    project-docs, no-ai-slop are copied as global skill assets. The
    eight product-management skills (competitive-brief through
    write-spec) plus commit-pr, the task-scoped Git and pull-request
    workflow skill, are granted to the maestro alone — per-task
    working tools for the product-management tasks a request may
    name, whose outputs stay drafts, and commit-pr applied only for
    the task whose branch, commit, or pull request the user
    explicitly requests.
    project-docs, the user-supplied OKF documentation skill, backs no
    role: no generated agent's skill allowlist grants it, a kit role
    that references it fails the install, and the user opts in by
    invoking it by name in a session; its suggested eval/validator
    runs stay with the user, per the operator rule that validation
    belongs to the user. no-ai-slop, the upstream writing skill that
    edits drafts into sharper, more human writing or detects AI-slop
    patterns without rewriting, backs the builder alone: the
    builder's skill allowlist grants it beside the stack skills, for
    the writing tasks a task spec names — every other role's
    allowlist grants it not, and a kit role other than the builder
    that references it fails the install. Nothing is injected into
    agent bodies automatically.
  - Existing global agent files are neither a collision nor silently
    overwritten: the valid model line in each existing agents/<id>.md is
    the one field an install preserves — every agent is composed under
    its own file's model, so all other fields are freshly generated and
    compared against that file. A byte-identical file is a true no-op
    (no write, no backup, the existing mode untouched); a DIFFERENT
    regular file is REPLACED after a unique timestamped backup of its
    original bytes and mode (user choice: when an agent file already
    exists, replace it); each replacement is atomic and keeps the
    original mode, and each replaced agent gets its own backup, kept on
    success as your safety net. A symbolic link, a non-regular entry,
    an unreadable agent file, or an existing file whose model line is
    missing, malformed, or invalid refuses the whole run — an install
    never silently overwrites an existing agent's model — and so does
    any change detected between planning and writing. Only new agents
    are prompted (see Model choices above). On any later failure every
    replaced agent is restored (most recent first) and its backup
    removed; if a restore itself fails, that backup is kept and named
    in the error.
  - An installation from an older kit layout (for example the earlier
    five-agent layout with researcher as a subagent) is migrated
    automatically: every changed legacy file — the kit's own earlier
    output, a hand-written file, or a drifted one alike — is
    pre-checked (type, mode, and bytes re-verified immediately
    before each write), backed up uniquely per file, replaced
    atomically with the original mode preserved, and rolled back on
    any failure. The migrated file keeps the model line already in
    it — everything else is freshly composed, and the original
    survives in the unique timestamped backup beside the replaced
    file. A researcher file byte-identical to the kit's frozen
    former subagent composition is additionally announced as a
    migration warning; any other differing file is replaced just the
    same, without the notice.
  - Existing starter skill directories are PRESERVED untouched: their
    contents are never read, compared, or overwritten — only a missing
    starter skill is created. A symbolic link, a regular file, or any other
    non-directory entry at a starter skill path refuses the run.
  - Preflight fails cleanly and actionably on any remaining collision with
    existing global state: agents defined inline in the global config (also
    under a legacy "agent" object — any pre-existing setup such as
    omo-slim), legacy agent/<id>.md files, both opencode.json and
    opencode.jsonc existing, or an unreadable config. Nothing is written
    and nothing pre-existing is modified or removed for these — clean up
    first, then rerun.
  - The global config is written last: default_agent is set to "maestro". An
    existing different default_agent (or a non-string one) is REPLACED after
    a unique timestamped backup (user choice: replace with backup); the
    backup preserves the original bytes. An existing config keeps its file
    name and mode and every other key and value — plugins and
    managed/config-level permission policy are never modified, only
    reported as warnings when they may override this install.
    default_agent sets the default primary agent for NEW sessions; it
    does not change the agent or model of an existing session that has
    already selected one.
  - OPENCODE_CONFIG / OPENCODE_CONFIG_CONTENT must not be set: OpenCode
    would read a different config than the one this command manages.

Install behavior (claude):
  - The kit is re-validated first; an invalid kit installs nothing.
  - Fixed roles maestro, ranger, designer, builder, scout, researcher,
    validator become user-level Claude Code agents (~/.claude/agents/<id>.md) with
    standard Claude Code frontmatter: name, description, model
    "inherit", and — for the six non-maestro agents — a tools
    allowlist (ranger/designer: Read, Grep, Glob; builder: Read, Grep,
    Glob, Edit, Write, Bash, Skill — Bash for the approval-gated,
    filesystem-only shell, and Skill, Claude Code's skill-invocation
    tool, for on-demand skill use: both conditional availability
    bounds only, never approval enforcement, never verification, and
    Skill never a grant — nothing is preloaded for the builder, the
    tool can invoke any installed skill, and its use is behavioral,
    the writing skill no-ai-slop only for the writing tasks a task
    spec names; scout: Read,
    Grep, Glob, WebFetch, WebSearch;
    researcher: Read, Grep, Glob, WebFetch, WebSearch, Write — Write
    for the research paper's own file writes — with no Bash, and no
    shell tool, for either scout or researcher; validator: Read, Grep,
    Glob, Bash — Bash to vet and propose the verification commands, a
    conditional availability bound only, never approval enforcement).
    maestro is generated without a tools line, which per Claude Code's
    documented frontmatter semantics leaves all tools available, and
    with the documented skills field preloading ONLY context-task,
    the eight product-management skills (competitive-brief,
    metrics-review, product-brainstorming, roadmap-update,
    sprint-planning, stakeholder-update, synthesize-research,
    write-spec), and commit-pr, the task-scoped Git/PR workflow
    skill — explicit per-agent grants for maestro, whose
    product-management outputs stay drafts and whose commit-pr use
    stays scoped to the task whose branch, commit, or pull request
    the user explicitly requests. The researcher — the
    kit's independent research principal, invoked directly (for
    example "claude --agent researcher"), never a maestro child —
    preloads exactly its three research skills (web-research,
    docs-research, papers-research), likewise actual grants, and,
    like the scout, is generated without a shell tool — its role
    text's read-only shell promise is unsupported here, and its
    generated file says so. No other agent preloads anything,
    and the stack skills (react, python, go) are never preloaded for
    anyone. Role bodies are preserved verbatim.
  - Claude Code scans user agents recursively and identifies an agent
    by its frontmatter name, not its filename, so preflight scans
    ~/.claude/agents recursively (read-only, never following
    symlinks). A same-name definition anywhere in the tree — nested
    or not, whatever its filename — and a regular readable file at
    the exact managed target are the SAME collision: the original is
    backed up IN PLACE (renamed to a unique sibling whose suffix is
    never ".md", so Claude Code's scan never reads the backup as a
    duplicate definition) and the kit's agent is written, leaving
    exactly one definition of the name. An entry whose identity
    cannot be read safely (unreadable, malformed, no name, or a
    symlink) skips EVERY agent — which of the seven names it defines
    is unknowable, so no name is claimed — and a mapped name defined
    at multiple paths skips only that agent. Skip messages quote no
    file content. The scan is conditional on a safe anchor: when the
    home directory or ~/.claude itself is a symlink or non-directory,
    nothing below it is read at all — the skip reason names only the
    unsafe anchor, and an unrelated tree behind a symlink is never
    read.
  - Validation belongs to the user: no installed agent executes
    Bazel, Gazelle, format, lint, tests, or any wrapper or Make
    target that invokes them, not even via a delegated sub-agent. The
    generated maestro file carries an overriding harness-specific
    note superseding the neutral role's Make-verification
    instructions; maestro reviews read-only and hands the user the
    exact commands to run.
  - The scout and researcher role texts promise read-only shell
    investigation; under this guardrail neither agent has a shell
    tool, so that is unsupported here — each generated file says so
    in its own note (the scout's directs maestro to other means, its
    own session or the user; the researcher's, never referring to
    maestro since it is independent and user-invocable, says the
    same to whoever invoked it).
  - The builder role text describes an approval-gated, filesystem-only
    shell; under this install its Bash tool is a coarse availability
    bound only — whether a command runs, and whether anyone is asked
    first, follow the session's existing permission rules, and no
    approval ever carries over to a later call — so the per-call
    approval, the ownership containment, and the halt-and-report
    discipline stay behavioral and are stated in the builder's
    generated file, and the operator rule still reserves ALL
    validation for the user: the builder never runs any check.
  - The validator role text promises one approval of the whole check
    list, then conditional execution of only the approved checks;
    under this install its Bash tool is a coarse availability bound
    only — whether a command runs, and whether anyone is asked
    first, follow the session's existing permission rules, and the
    list's one approval never overrides them — and the operator rule
    still reserves ALL validation for the user, so the generated
    validator proposes the exact whole list and interprets
    user-provided results instead of running the validation suite
    itself; its generated file says so.
  - Starter skills context-task, the eight product-management skills
    (competitive-brief, metrics-review, product-brainstorming,
    roadmap-update, sprint-planning, stakeholder-update,
    synthesize-research, write-spec), commit-pr, web-research,
    docs-research, papers-research, react, python, go, the kit's
    user-supplied project-docs, and the upstream no-ai-slop writing
    skill are copied into ~/.claude/skills/<id>/ — the same eighteen
    starter skills the opencode install above copies, references/
    subdirectory included. No generated agent's skills field
    preloads project-docs or no-ai-slop, and a kit role that
    references either fails the install loudly; the user opts in by
    invoking them by name in a session, and project-docs's
    suggested eval and OKF-validator runs stay with the user, per
    the operator rule that validation belongs to the user. ranger,
    designer, scout, and validator cannot invoke them as skills
    (no skill-invocation tool; the files stay readable as plain
    text). maestro retains the skill-invocation tool and can invoke
    any installed skill — context-task plus the eight
    product-management skills are actually preloaded for it; every
    other installed skill stays unpreloaded, so invoking those
    remains maestro's own discipline, not a technical bound this
    install enforces. The builder carries
    the skill-invocation tool with nothing preloaded: its generated
    boundaries state honestly that the tool can invoke ANY
    installed skill, and bound its use behaviorally — the writing
    skill no-ai-slop only when the task spec calls the task a
    writing task and the skill is actually accessible. The
    researcher's three research skills arrive through its documented
    skills preload — actual grants for it.
  - ~/.claude/settings.json is never read and never modified;
    plugins and managed/project settings are never modified either,
    only reported as warnings. No permission mode is configured and
    "bypassPermissions" is never written. Permission handling
    follows the session's existing settings: prompts happen only
    where those settings permit them — no particular prompting
    behavior is guaranteed, and pre-existing tool restrictions
    (including ones that can bypass prompts) may change what these
    agents can do.
  - No default agent is configured: Claude Code documents no
    default_agent equivalent. Invoke explicitly, for example
    "claude --agent maestro" — or "claude --agent researcher" for
    the kit's independent research principal.
  - Against existing user-level state the install is BEST EFFORT, by
    explicit user choice, and may be PARTIAL: a safe collision is
    backed up and replaced (an agent file renamed to a unique non-.md
    sibling; a whole skills/<id> directory renamed to a unique slot
    under ~/.claude/.agentsync-backups/skills/ — outside the skills
    tree, so skill discovery never reads the backup — extra files
    included, never merged), and an unsafe or
    ambiguous one — a symlinked or non-directory home directory,
    ~/.claude, ~/.claude/agents, or ~/.claude/skills (the first skips
    the whole install without reading anything below the anchor; the
    last two skip that category alone), an uninspectable agents tree,
    an existing skills/<id> that is not a real fully-inspectable
    directory, or a mapped name defined at multiple paths — is
    skipped and left untouched with its reason reported. One file can
    matter to two agents at once — an existing agents/<X>.md whose
    frontmatter name is a different mapped name Y — and such a file
    is backed up exactly once, by the agent whose target it occupies,
    with Y still installing fresh; if X is itself skipped, Y is
    skipped too, so no name is ever left defined twice. A PARTIAL run
    still exits 0 with an explicit PARTIAL / INCOMPLETE report naming
    the installed and skipped items; it never says "install
    complete". Only an invalid kit, a kit that cannot compose the
    fixed mapping, and failures DURING the writes are hard failures
    (exit 1). An existing settings.json is never a conflict; it is
    never touched.
  - The command is non-interactive (no model prompt; agents carry
    "model: inherit"). All files are created exclusively (O_EXCL),
    and directories are created one level at a time under ~/.claude
    only — a symlinked or non-directory ancestor, the home directory
    itself included, fails closed, and nothing outside ~/.claude is
    ever created. Every backup rename is re-verified against what
    planning saw immediately before it happens. On any write failure
    the run exits nonzero, removes only the paths it created, AND
    restores every pre-existing path from its backup (most recent
    first); a restore that cannot complete keeps the backup and names
    both paths for manual recovery. Pre-existing content is never
    recursively deleted: the only mutation it ever suffers is being
    renamed to a unique backup path — a non-.md sibling for an agent
    file, a slot under ~/.claude/.agentsync-backups/skills/ for a
    whole skill tree.

Models behavior:
  - Only the ` + "`model`" + ` frontmatter line of the seven installed agents changes;
    the global config, skills, and every other file are untouched.
  - An agent file that is missing, was edited by hand or by another tool, or
    drifted because the kit changed since install, refuses the update —
    regenerate by cleaning up and reinstalling instead.
  - Each changed file gets a unique timestamped backup; the new content is
    written atomically and verified; any failure rolls everything back.

Plugin install behavior (plugin install opencode-subagent-sidebar):
  - A separate, opt-in command: never part of "install opencode" and never
    run as its side effect. It copies exactly one file — the kit's
    plugins/opencode-subagent-sidebar/tui.tsx, an experimental OpenCode TUI
    sidebar panel — into the OpenCode V2 global plugins directory
    (<global root>/plugins/opencode-subagent-sidebar/tui.tsx). No model is
    chosen or prompted for; the global config file is never read or
    rewritten; project configuration is never touched; nothing is
    registered anywhere — OpenCode discovers global plugins by directory,
    so no config change is needed. (The kit installer itself still never
    creates or modifies plugins and only warns about a plugins directory;
    only this separate command installs one.)
  - Safety model: the source must be a regular, non-symlink, non-empty
    file reached only through real directories from the kit root down; every
    existing ancestor of the target must be a real directory (a symlink
    or non-directory anywhere in the chain refuses the run before
    anything is read through or written through it). A missing target is
    created exclusively (O_EXCL, never overwriting) with its directory
    chain created one level at a time, and on any failure only what this
    run created is removed. An existing target that is byte-identical to
    the source is a true no-op. An existing, DIFFERENT regular target is
    REPLACED, but only when the plugin directory holds nothing besides
    tui.tsx: a unique timestamped backup of the original bytes and mode is
    written first BESIDE the plugin directory (plugins/opencode-
    subagent-sidebar.tui.tsx.agentsync.backup.<stamp>.<n> — never inside
    the auto-discovered plugin directory, so later installs, no-ops and
    dry-runs keep working), any drift between planning and writing refuses
    the run (re-checked immediately before the replacement), the new
    content is renamed into place atomically with the original mode
    preserved, and the backup is kept on success. A failed replace
    restores the original; if that restore fails, the backup is kept and
    named in the error. Extra files in the plugin directory — including
    any entry that appears between planning and writing — a symlinked
    or non-regular target, or an unreadable or ambiguous state refuse the
    run. OPENCODE_CONFIG / OPENCODE_CONFIG_CONTENT being set refuses the
    run, for the same reason as "install opencode".
  - The plugin itself is experimental and NOT a guaranteed-live status
    view: the current tui.tsx re-reads its session.panel snapshot
    roughly once a second, so panel state can lag behind real subagent
    state by up to that interval, its running indicators may animate
    based on the last observed status rather than proof of live
    execution, and it may never show a subagent even while one runs —
    no live or continuously fresh UI is claimed. See
    docs/opencode-subagent-sidebar.md.

Exit codes:
  0    kit is valid / dry-run plan printed / command succeeded — for
       "install claude" this includes a PARTIAL best-effort run, which
       reports PARTIAL / INCOMPLETE explicitly and never says complete
  1    kit is invalid; "install claude" could not compose its fixed
       mapping; or a command was refused or failed for safety (unsafe
       environment, non-interactive input, or a write failure that was
       rolled back and, where backups had been taken, restored)
  2    usage error — also returned when no kit source can be resolved: an
       unusable --kit path, an invalid packaged kit beside the executable,
       or no packaged kit with a current directory that is not a kit root

Update behavior (update):
  - orchestra update installs the latest STABLE release of the public
    repository github.com/jvmazagao/orchestra over anonymous public
    HTTPS only: one GitHub API call (releases/latest), then exactly two
    release assets — the platform tarball and the release SHA256SUMS.
    No gh, no tokens, no authentication, ever; a private repository, a
    missing release, or an auth failure is a clear error suggesting
    bootstrap (go run ./cmd/agentsync update from a public checkout) or
    a manual download from the repository's Releases page.
  - The tarball is verified against its same-release SHA256SUMS entry,
    extracted with the Go standard library only (symlinks, hardlinks,
    special entries, traversal paths, duplicates, and oversize entries
    are all refused), every extracted file is verified against the
    bundle's own stage SHA256SUMS, and the kit inside must pass
    validation. The downloaded binary is never executed.
  - The bundle is published to ~/opt/orchestra-<tag>-<goos>-<goarch>/
    with an exclusive reserve: anything already at that path is refused,
    never overwritten. The command link ~/.local/bin/orchestra is
    created when absent; when a recognized orchestra-managed link
    already exists it is switched by an atomic rename that is rechecked
    immediately before and verified immediately after — documented
    best-effort, NOT compare-and-swap: the unclosable window between
    recheck and rename is accepted by operator decision, and no CAS
    guarantee is claimed. An unknown file or unrecognized symlink at
    the link, a damaged prior bundle behind a recognized link (refused
    before any download, for every release), or a different
    'orchestra' earlier on PATH, is refused untouched.
  - The previous bundle is NEVER deleted — race-free tree deletion
    cannot be guaranteed with Go's standard-library path APIs — so it
    is kept and reported. Its contents are never verified, so no
    deletion command is suggested for it either: inspect the old
    directory yourself and remove it yourself once the new link is
    confirmed working. No shell configuration file is ever edited;
    when ~/.local/bin is missing from PATH the export line is printed
    for the user to add themselves.
  - update takes no flags and needs no kit source, so it works from a
    public checkout via: go run ./cmd/agentsync update
  - Exit codes: 0 success (including already up to date), 1 any
    failure or safety refusal, 2 usage error.

Uninstall behavior (uninstall opencode / uninstall claude / uninstall cli):
  - Uninstall is the reverse of install and never deletes: every recorded
    agent file (or, for cli, the one managed command link) is MOVED into a
    unique new backup directory — <root>/.orchestra/backups/uninstall/ for
    the harnesses, ~/.local/share/orchestra/backups/uninstall/ for the
    link — with a sidecar record of the run. The original bytes can always
    be restored by hand from that directory.
  - Only files the installer's own manifest recorded are moved, and only
    when their current bytes still match the manifest's record: a
    modified recorded file, or any fixed-role path the manifest does
    not record, refuses the WHOLE scope before any write — even a dry
    run refuses. Apply re-checks the entire candidate state after the
    confirmation and before the first move, so anything that appeared,
    drifted, or vanished in between fails the run with nothing written
    (moves already made in the same run are rolled back in place). An
    unknown, foreign, or corrupted manifest refuses the run rather
    than being overwritten or guessed from.
  - A harness uninstall never touches skills, plugins, configuration,
    prior backups, PATH, or shell startup files; OpenCode's global config
    is probed minimally to warn when default_agent names an agent being
    moved, and Claude Code's settings.json is never read. The cli
    uninstall moves only the link: the managed bundles under ~/opt are
    kept, never deleted, and a link pointing at a damaged bundle is
    refused rather than moved.
  - Exactly one target per invocation. A dry run prints the full plan and
    writes nothing, no terminal needed. A real run requires an interactive
    terminal and prints the plan in full first; only the literal word yes
    proceeds — anything else, including a ctrl-d, cancels with nothing
    written and exit 0.
  - Exit codes: 0 success, no-op (nothing recorded is present), or clean
    cancellation; 1 any refusal or operational failure; 2 usage error.

Interactive behavior (interactive):
  - The menu runs the flows the direct commands run — the same Go
    handlers, never a subprocess — so a menu run and a command run cannot
    drift in behavior.
  - A ctrl-c or escape at ANY prompt cancels the CURRENT operation
    cleanly: exit 0, a cancellation line that stops that operation
    before any of its writes — operations already completed earlier in
    the session keep their changes. Declining an apply confirm is the
    same clean exit.
  - The flows fail closed without an interactive terminal or on
    TERM=dumb, pointing at the non-interactive command forms instead.

The XDG_CONFIG_HOME environment variable relocates the OpenCode global
root ($XDG_CONFIG_HOME/opencode; it must be absolute). Otherwise the
OpenCode root is ~/.config/opencode. The Claude Code install always
targets the documented user-level root ~/.claude; no environment
override is honored.
`

func main() {
	args := commandArgs(os.Args[1:])
	switch args[0] {
	case "validate":
		os.Exit(runValidate(args[1:]))
	case "install":
		os.Exit(runInstall(args[1:]))
	case "interactive":
		os.Exit(runInteractive(args[1:]))
	case "models":
		os.Exit(runModels(args[1:]))
	case "plugin":
		os.Exit(runPlugin(args[1:]))
	case "uninstall":
		os.Exit(runUninstall(args[1:]))
	case "update":
		os.Exit(runUpdate(args[1:]))
	case "version":
		if len(args) > 1 {
			fmt.Fprintf(os.Stderr, "orchestra version: unexpected argument %q\n", args[1])
			os.Exit(2)
		}
		fmt.Printf("orchestra %s\n", version)
	case "help", "-h", "--help":
		fmt.Print(usageText)
	default:
		fmt.Fprintf(os.Stderr, "orchestra: unknown command %q; supported commands are: validate, install, interactive, models, plugin, uninstall, update, version\n\n", args[0])
		fmt.Fprint(os.Stderr, usageText)
		os.Exit(2)
	}
}

// commandArgs normalizes the command-line arguments main dispatches
// on: a bare orchestra invocation — no arguments at all — runs the
// interactive menu, the exact same runInteractive call the explicit
// "orchestra interactive" alias runs, and every other argument list
// passes through unchanged, so the bare form and the alias are
// indistinguishable below dispatch. It is deliberately the single
// seam between os.Args and the switch: pure, with no exit and no
// terminal detection, so the normalization is pinnable without
// running the binary.
func commandArgs(args []string) []string {
	if len(args) == 0 {
		return []string{"interactive"}
	}
	return args
}

// kitMarker is the file whose presence as a regular file marks a
// directory as a kit root: the same agentsync.yaml the kit schema
// requires.
const kitMarker = "agentsync.yaml"

// version is the build version reported by the version subcommand.
// Release builds inject it with -ldflags "-X main.version=<tag>"; a
// local build shows the dev placeholder.
var version = "dev"

// kitRootForCommand resolves the kit directory a real command run uses:
// the --kit flag when given, else the packaged kit beside the
// executable, else the current directory when it is itself a kit root.
// A failure to determine the executable or the current directory is not
// fatal by itself: an explicit --kit still wins, and without one the
// resolver fails closed with --kit guidance instead of guessing.
func kitRootForCommand(kitFlag string) (string, error) {
	executable, _ := os.Executable()
	cwd, _ := os.Getwd()
	return resolveKitRoot(kitFlag, executable, cwd)
}

// resolveKitRoot is the centralized kit-source resolver every command
// shares. Its inputs are injectable for tests: explicitKit is the --kit
// flag value ("" means the flag was not given), executable is the
// running executable's path (symlinks are resolved here; "" means it
// could not be determined), and cwd is the current directory (""
// likewise).
//
// Resolution order, failing closed at every step:
//
//  1. An explicit --kit path always wins and never falls back: it must
//     resolve to an existing directory, exactly as before.
//  2. Otherwise the packaged layout is checked: a real directory named
//     kit/ directly next to the executable's real path, marked by a
//     kit/agentsync.yaml regular file. A kit/ that exists but is not a
//     real directory, or whose marker is missing or not a regular file,
//     is an INVALID packaged kit: the resolver fails closed instead of
//     silently switching to the current directory.
//  3. Otherwise the current directory is used only when it is itself a
//     kit root (it holds an agentsync.yaml regular file) — the original
//     run-from-the-kit-checkout workflow. Anything else is a clear
//     error naming --kit.
//
// No upward, home, or registry search is ever performed.
func resolveKitRoot(explicitKit, executable, cwd string) (string, error) {
	if explicitKit != "" {
		root, err := filepath.Abs(explicitKit)
		if err != nil {
			return "", fmt.Errorf("resolving kit path: %v", err)
		}
		info, err := os.Stat(root)
		if err != nil || !info.IsDir() {
			return "", fmt.Errorf("kit path %s is not a directory", root)
		}
		return root, nil
	}
	if executable != "" {
		if real, err := filepath.EvalSymlinks(executable); err == nil {
			executable = real
		} else {
			// The executable that started this process can no longer be
			// resolved (for example it was removed mid-run): fall through
			// to the current-directory rule rather than guess at a
			// packaged-kit location.
			executable = ""
		}
	}
	if executable != "" {
		root, err := packagedKitRoot(executable)
		if err != nil {
			return "", err
		}
		if root != "" {
			return root, nil
		}
	}
	if cwd == "" {
		return "", errors.New("no kit found: no packaged kit next to the orchestra executable and the current directory could not be determined; pass --kit <path> to select a kit explicitly")
	}
	info, err := os.Lstat(filepath.Join(cwd, kitMarker))
	if err != nil {
		if os.IsNotExist(err) {
			return "", fmt.Errorf("no kit found: no packaged kit next to the orchestra executable and the current directory %s is not a kit root (no %s); pass --kit <path> to select a kit explicitly, or run from a kit root", cwd, kitMarker)
		}
		return "", fmt.Errorf("checking %s for the %s kit marker: %v", cwd, kitMarker, err)
	}
	if !info.Mode().IsRegular() {
		return "", fmt.Errorf("the current directory %s is not a usable kit root: %s is not a regular file; pass --kit <path> to select a kit explicitly", cwd, kitMarker)
	}
	return cwd, nil
}

// packagedKitRoot checks the packaged-kit layout beside the executable's
// real directory: a real, non-symlink directory named kit/ holding a
// regular kitMarker file — the executable sits directly next to the
// kit/ it serves. It returns the kit root when the layout is valid,
// ("", nil) when no kit/ exists beside the executable at all (the
// caller then applies its current-directory rule), and an error when a
// kit/ exists but is not a valid packaged kit: present but invalid must
// fail closed, never silently fall back.
func packagedKitRoot(executable string) (string, error) {
	dir := filepath.Join(filepath.Dir(executable), "kit")
	info, err := os.Lstat(dir)
	if err != nil {
		if os.IsNotExist(err) {
			return "", nil
		}
		return "", fmt.Errorf("checking for a packaged kit at %s: %v", dir, err)
	}
	if info.Mode()&os.ModeSymlink != 0 {
		return "", fmt.Errorf("packaged kit %s is a symbolic link, not a real directory; refusing it — repair the packaged kit (a real kit/ directory beside the orchestra executable) or pass --kit <path> to select a kit explicitly", dir)
	}
	if !info.IsDir() {
		return "", fmt.Errorf("packaged kit %s exists but is not a directory; refusing it — repair the packaged kit (a real kit/ directory beside the orchestra executable) or pass --kit <path> to select a kit explicitly", dir)
	}
	marker := filepath.Join(dir, kitMarker)
	markerInfo, err := os.Lstat(marker)
	if err != nil {
		if os.IsNotExist(err) {
			return "", fmt.Errorf("packaged kit %s is missing its %s marker; refusing it instead of falling back — repair the packaged kit or pass --kit <path> to select a kit explicitly", dir, kitMarker)
		}
		return "", fmt.Errorf("checking the packaged kit marker %s: %v", marker, err)
	}
	if !markerInfo.Mode().IsRegular() {
		return "", fmt.Errorf("packaged kit %s has a %s that is not a regular file; refusing it instead of falling back — repair the packaged kit or pass --kit <path> to select a kit explicitly", dir, kitMarker)
	}
	return dir, nil
}

func runValidate(args []string) int {
	fs := flag.NewFlagSet("validate", flag.ExitOnError)
	kitPath := fs.String("kit", "", "path to the kit directory to validate (default: the packaged kit beside the orchestra executable, else the current directory when it is a kit root)")
	// ExitOnError exits the process on a parse error, so Parse never returns
	// a non-nil error here.
	_ = fs.Parse(args)
	if fs.NArg() != 0 {
		fmt.Fprintf(os.Stderr, "orchestra validate: unexpected argument %q\n", fs.Arg(0))
		return 2
	}
	root, err := kitRootForCommand(*kitPath)
	if err != nil {
		fmt.Fprintf(os.Stderr, "orchestra: %v\n", err)
		return 2
	}
	errs := kit.Validate(root)
	if len(errs) == 0 {
		fmt.Printf("OK: %s is a valid agent kit\n", root)
		return 0
	}
	fmt.Fprintf(os.Stderr, "invalid kit: %s (%d problem%s)\n", root, len(errs), plural(len(errs)))
	for _, err := range errs {
		fmt.Fprintf(os.Stderr, "  - %v\n", err)
	}
	return 1
}

// runUpdate handles "orchestra update": the anonymous, public-HTTPS-only
// self-update that installs the latest stable release of the public
// jvmazagao/orchestra repository into the managed layout under HOME
// (~/opt/orchestra-<tag>-<goos>-<goarch>/ plus the ~/.local/bin/orchestra
// command link). It takes no flags and never resolves a kit source, so
// it works from a public checkout via go run ./cmd/agentsync update.
// Exit codes: 0 success (including already up to date), 1 any failure
// or safety refusal, 2 usage error.
func runUpdate(args []string) int {
	fs := flag.NewFlagSet("update", flag.ExitOnError)
	// ExitOnError exits the process on a parse error, so Parse never
	// returns a non-nil error here.
	_ = fs.Parse(args)
	if fs.NArg() != 0 {
		fmt.Fprintf(os.Stderr, "orchestra update: unexpected argument %q\n", fs.Arg(0))
		return 2
	}
	return updateCore()
}

// updateCore runs the self-update itself: the resolved home directory,
// the process PATH, one orchestraupdate.Run, and the result report. The
// interactive menu runs this exact core after its huh confirm, so the
// command and the menu cannot drift.
func updateCore() int {
	home, err := os.UserHomeDir()
	if err != nil {
		fmt.Fprintf(os.Stderr, "orchestra update: the home directory cannot be determined: %v\n", err)
		return 1
	}
	res, err := orchestraupdate.Run(orchestraupdate.Options{
		Home: home,
		Path: os.Getenv("PATH"),
	})
	if err != nil {
		printUpdateError(err)
		return 1
	}
	printUpdateResult(res)
	return 0
}

// printUpdateError reports a failed update. Reasons are listed one per
// line, mirroring the other commands' error reporting.
func printUpdateError(err error) {
	switch typed := err.(type) {
	case *orchestraupdate.KitInvalidError:
		fmt.Fprintf(os.Stderr, "orchestra update: %s\n", typed.Error())
		for _, problem := range typed.Problems {
			fmt.Fprintf(os.Stderr, "  - %v\n", problem)
		}
	case *orchestraupdate.RefusedError:
		fmt.Fprintf(os.Stderr, "orchestra update: %s\n", typed.Error())
		for _, reason := range typed.Reasons {
			fmt.Fprintf(os.Stderr, "  - %s\n", reason)
		}
	default:
		fmt.Fprintf(os.Stderr, "orchestra update: %v\n", err)
	}
}

// printUpdateResult reports a successful update: the installed (or
// already current) release, the command link state, the kept old
// bundle, and — printed only, never written — the PATH guidance when
// ~/.local/bin is missing from PATH.
func printUpdateResult(res *orchestraupdate.Result) {
	if res.Already {
		fmt.Printf("orchestra %s is already up to date at %s (link: %s)\n", res.Tag, res.BundleDir, res.LinkPath)
	} else {
		fmt.Printf("orchestra %s installed at %s\n", res.Tag, res.BundleDir)
	}
	if res.LinkCreated {
		fmt.Printf("command link created: %s -> %s\n", res.LinkPath, res.LinkTarget)
	}
	if res.LinkSwapped {
		fmt.Printf("command link switched: %s -> %s\n", res.LinkPath, res.LinkTarget)
	}
	for _, notice := range res.Notices {
		fmt.Printf("note: %s\n", notice)
	}
	if res.PathMissing {
		linkDir := filepath.Dir(res.LinkPath)
		fmt.Printf("note: %s is not on your PATH; add it yourself, for example in your shell profile: export PATH=\"%s:$PATH\"\n", linkDir, linkDir)
	}
}

func runInstall(args []string) int {
	if len(args) == 0 {
		fmt.Fprint(os.Stderr, usageText)
		return 2
	}
	switch args[0] {
	case "opencode", "claude":
	default:
		fmt.Fprintf(os.Stderr, "orchestra install: unknown target %q; supported targets are: opencode, claude\n\n", args[0])
		fmt.Fprint(os.Stderr, usageText)
		return 2
	}
	if args[0] == "claude" {
		return runInstallClaude(args[1:])
	}
	fs := flag.NewFlagSet("install opencode", flag.ExitOnError)
	global := fs.Bool("global", false, "required: install into OpenCode global configuration only")
	kitPath := fs.String("kit", "", "path to the validated kit directory to compose (default: the packaged kit beside the orchestra executable, else the current directory when it is a kit root)")
	dryRun := fs.Bool("dry-run", false, "interactive preview: prompts like a real run and writes nothing")
	// ExitOnError exits the process on a parse error, so Parse never returns
	// a non-nil error here.
	_ = fs.Parse(args[1:])
	if fs.NArg() != 0 {
		fmt.Fprintf(os.Stderr, "orchestra install opencode: unexpected argument %q\n", fs.Arg(0))
		return 2
	}
	if !*global {
		fmt.Fprint(os.Stderr, "orchestra install opencode: --global is required: the only supported scope is OpenCode global\nconfiguration, and project configuration is never written.\n\n")
		return 2
	}
	return installOrModels("install", *kitPath, *dryRun)
}

// runInstallClaude handles "orchestra install claude": the opt-in,
// user-level-only install into Claude Code's configuration. It is
// non-interactive — every generated agent carries Claude Code's
// documented "model: inherit", so no model is enumerated or prompted
// for — and it never reads or writes ~/.claude/settings.json. Against
// existing user-level state it is best-effort by explicit user
// choice: safe collisions are replaced after unique backups, unsafe
// or ambiguous ones are skipped and reported as PARTIAL with exit 0;
// only kit and write failures exit 1.
func runInstallClaude(args []string) int {
	fs := flag.NewFlagSet("install claude", flag.ExitOnError)
	global := fs.Bool("global", false, "required: install into Claude Code user-level configuration only")
	kitPath := fs.String("kit", "", "path to the validated kit directory to compose (default: the packaged kit beside the orchestra executable, else the current directory when it is a kit root)")
	dryRun := fs.Bool("dry-run", false, "print the full plan and write nothing")
	// ExitOnError exits the process on a parse error, so Parse never
	// returns a non-nil error here.
	_ = fs.Parse(args)
	if fs.NArg() != 0 {
		fmt.Fprintf(os.Stderr, "orchestra install claude: unexpected argument %q\n", fs.Arg(0))
		return 2
	}
	if !*global {
		fmt.Fprint(os.Stderr, "orchestra install claude: --global is required: the only supported scope is Claude Code user-level\nconfiguration, and project configuration is never written.\n\n")
		return 2
	}
	kitRoot, globalRoot, code := claudeSetup(*kitPath)
	if code != 0 {
		return code
	}
	return claudeInstallCore(kitRoot, globalRoot, *dryRun)
}

// claudeSetup resolves the kit root and the Claude Code user-level root
// for an install run — read-only and fail-closed, before any core runs.
// The interactive menu runs this exact setup with the packaged-kit
// default, so the command and the menu cannot drift.
func claudeSetup(kitPath string) (kitRoot, globalRoot string, code int) {
	kitRoot, err := kitRootForCommand(kitPath)
	if err != nil {
		fmt.Fprintf(os.Stderr, "orchestra: %v\n", err)
		return "", "", 2
	}
	home, err := os.UserHomeDir()
	if err != nil {
		fmt.Fprintf(os.Stderr, "orchestra install claude: %v\n", err)
		return "", "", 1
	}
	globalRoot, err = claudeinstall.GlobalRoot(home)
	if err != nil {
		fmt.Fprintf(os.Stderr, "orchestra install claude: %v\n", err)
		return "", "", 1
	}
	return kitRoot, globalRoot, 0
}

// claudeInstallCore runs the Claude Code install over an already
// resolved kit root and user-level root, then reports the plan, the
// writes, the kept backups, and the best-effort PARTIAL state exactly
// as the direct command does. The interactive menu runs this exact
// core, so the command and the menu cannot drift.
func claudeInstallCore(kitRoot, globalRoot string, dryRun bool) int {
	projectDir, _ := os.Getwd()
	res, err := claudeinstall.Run(claudeinstall.Options{
		KitRoot:    kitRoot,
		GlobalRoot: globalRoot,
		ProjectDir: projectDir,
		DryRun:     dryRun,
	})
	if err != nil {
		printClaudeError(err)
		return 1
	}

	fmt.Println(res.Plan.Describe())
	if res.DryRun {
		fmt.Println("dry-run: nothing was written")
		if !res.Plan.Complete() {
			fmt.Println("a real run from this exact state would be PARTIAL / INCOMPLETE: the SKIPPED items above would be left untouched (best-effort policy, exit 0 — never reported as complete)")
		}
		return 0
	}
	for _, path := range res.Written {
		fmt.Printf("wrote %s\n", path)
	}
	for _, path := range res.Backups {
		fmt.Printf("backup kept at %s\n", path)
	}
	if res.Plan.Complete() {
		fmt.Println("install complete: Claude Code user-level configuration now serves the kit")
		fmt.Println("invoke explicitly, e.g.: claude --agent maestro (no default agent is configured; Claude Code documents no default_agent equivalent)")
		return 0
	}
	fmt.Println("PARTIAL / INCOMPLETE: Claude Code user-level configuration does not yet serve the full kit")
	var skippedAgents, skippedSkills []string
	for _, a := range res.Plan.Agents {
		if a.Skipped() {
			skippedAgents = append(skippedAgents, a.ID)
		}
	}
	for _, s := range res.Plan.Skills {
		if s.Skipped() {
			skippedSkills = append(skippedSkills, s.ID)
		}
	}
	if len(skippedAgents) > 0 {
		fmt.Printf("skipped agents (left untouched): %s\n", strings.Join(skippedAgents, ", "))
	}
	if len(skippedSkills) > 0 {
		fmt.Printf("skipped skills (left untouched): %s\n", strings.Join(skippedSkills, ", "))
	}
	fmt.Println("exit 0 is this install's requested best-effort behavior, NOT completion: resolve the SKIPPED reasons above (they name the exact paths), then rerun")
	return 0
}

func runModels(args []string) int {
	if len(args) == 0 {
		fmt.Fprint(os.Stderr, usageText)
		return 2
	}
	if args[0] != "opencode" {
		fmt.Fprintf(os.Stderr, "orchestra models: unknown target %q; only 'opencode' is supported\n\n", args[0])
		fmt.Fprint(os.Stderr, usageText)
		return 2
	}
	fs := flag.NewFlagSet("models opencode", flag.ExitOnError)
	global := fs.Bool("global", false, "required: update models in OpenCode global configuration only")
	kitPath := fs.String("kit", "", "path to the kit directory that produced the installed agents (default: the packaged kit beside the orchestra executable, else the current directory when it is a kit root)")
	dryRun := fs.Bool("dry-run", false, "interactive preview: prompts like a real run and writes nothing")
	// ExitOnError exits the process on a parse error, so Parse never returns
	// a non-nil error here.
	_ = fs.Parse(args[1:])
	if fs.NArg() != 0 {
		fmt.Fprintf(os.Stderr, "orchestra models opencode: unexpected argument %q\n", fs.Arg(0))
		return 2
	}
	if !*global {
		fmt.Fprint(os.Stderr, "orchestra models opencode: --global is required: the only supported scope is OpenCode global\nconfiguration, and project configuration is never written.\n\n")
		return 2
	}
	return installOrModels("models", *kitPath, *dryRun)
}

func runPlugin(args []string) int {
	if len(args) == 0 || args[0] != "install" {
		fmt.Fprintf(os.Stderr, "orchestra plugin: expected 'install <plugin-id>'; the only supported form is 'plugin install opencode-subagent-sidebar'\n\n")
		fmt.Fprint(os.Stderr, usageText)
		return 2
	}
	if len(args) < 2 || args[1] != opencodeinstall.SidebarPluginID {
		fmt.Fprintf(os.Stderr, "orchestra plugin install: unknown plugin %q; the only supported plugin is: opencode-subagent-sidebar\n\n", pluginArg(args))
		fmt.Fprint(os.Stderr, usageText)
		return 2
	}
	fs := flag.NewFlagSet("plugin install opencode-subagent-sidebar", flag.ExitOnError)
	global := fs.Bool("global", false, "required: install into OpenCode global configuration only")
	kitPath := fs.String("kit", "", "path to the kit directory holding the plugin source (default: the packaged kit beside the orchestra executable, else the current directory when it is a kit root)")
	dryRun := fs.Bool("dry-run", false, "print the full plan and write nothing")
	_ = fs.Parse(args[2:])
	if fs.NArg() != 0 {
		fmt.Fprintf(os.Stderr, "orchestra plugin install opencode-subagent-sidebar: unexpected argument %q\n", fs.Arg(0))
		return 2
	}
	if !*global {
		fmt.Fprint(os.Stderr, "orchestra plugin install opencode-subagent-sidebar: --global is required: the only supported scope is OpenCode global\nconfiguration, and project configuration is never written.\n\n")
		return 2
	}
	if err := opencodeinstall.CheckEnvironment(os.Getenv("OPENCODE_CONFIG"), os.Getenv("OPENCODE_CONFIG_CONTENT")); err != nil {
		fmt.Fprintf(os.Stderr, "orchestra plugin install opencode-subagent-sidebar: %v\n", err)
		return 1
	}
	kitRoot, err := kitRootForCommand(*kitPath)
	if err != nil {
		fmt.Fprintf(os.Stderr, "orchestra: %v\n", err)
		return 2
	}
	home, err := os.UserHomeDir()
	if err != nil {
		fmt.Fprintf(os.Stderr, "orchestra plugin install opencode-subagent-sidebar: %v\n", err)
		return 1
	}
	globalRoot, err := opencodeinstall.GlobalRoot(os.Getenv("XDG_CONFIG_HOME"), home)
	if err != nil {
		fmt.Fprintf(os.Stderr, "orchestra plugin install opencode-subagent-sidebar: %v\n", err)
		return 1
	}
	res, err := opencodeinstall.RunSidebarInstall(opencodeinstall.SidebarOptions{
		KitRoot:    kitRoot,
		GlobalRoot: globalRoot,
		DryRun:     *dryRun,
	})
	if err != nil {
		printOpencodeError(err)
		return 1
	}
	fmt.Println(res.Plan.Describe())
	if res.DryRun {
		fmt.Println("dry-run: nothing was written")
		return 0
	}
	switch res.Plan.Action {
	case opencodeinstall.SidebarNone:
		fmt.Println("no-op: the installed plugin file is byte-identical to the kit's source; nothing was written")
	case opencodeinstall.SidebarReplace:
		fmt.Printf("replaced %s\n", res.Plan.Target)
		if res.BackupPath != "" {
			fmt.Printf("backup kept at %s\n", res.BackupPath)
		}
	default:
		fmt.Printf("created %s\n", res.Plan.Target)
	}
	return 0
}

func pluginArg(args []string) string {
	if len(args) < 2 || args[1] == "" {
		return "(none)"
	}
	return args[1]
}

// installOrModels runs the shared setup and dispatch: both commands share
// the environment refusals, the global root resolution, and the
// interactive model prompting style (listed models, explicit choice, fail
// closed); they differ in who gets prompted — models deliberately
// prompts all seven fixed agents, while install prompts only new agents
// and preserves the model line of every existing agent file — and in
// the package call.
func installOrModels(command, kitPath string, dryRun bool) int {
	kitRoot, globalRoot, code := opencodeSetup(command, kitPath)
	if code != 0 {
		return code
	}
	if command == "models" {
		// Deliberate model-only UX: every fixed agent gets an
		// explicit new choice, because the only thing this command
		// changes is the model line.
		models, err := promptModelChoices(opencodeinstall.FixedRoleIDs())
		if err != nil {
			fmt.Fprintf(os.Stderr, "orchestra %s opencode: %v\n", command, err)
			return 1
		}
		return modelsOpencodeCore(kitRoot, globalRoot, dryRun, models)
	}

	// Install: resolve, read-only and fail-closed, what the existing
	// global state says about each fixed agent's model before anything
	// is written. Existing agents keep their own files' models and are
	// never prompted; only new agents need an explicit choice. Dry-run
	// prompts too: it is a full interactive preview.
	inspected, err := opencodeinstall.InspectInstalledModels(globalRoot)
	if err != nil {
		printOpencodeError(err)
		return 1
	}
	models, err := installModels(inspected)
	if err != nil {
		fmt.Fprintf(os.Stderr, "orchestra %s opencode: %v\n", command, err)
		return 1
	}
	return installOpencodeCore(kitRoot, globalRoot, dryRun, models)
}

// opencodeSetup resolves the environment check, the kit root, and the
// OpenCode global root for an install or models run — read-only and
// fail-closed, before any collector or core runs. The interactive menu
// runs this exact setup with the packaged-kit default, so the command
// and the menu cannot drift.
func opencodeSetup(command, kitPath string) (kitRoot, globalRoot string, code int) {
	if err := opencodeinstall.CheckEnvironment(os.Getenv("OPENCODE_CONFIG"), os.Getenv("OPENCODE_CONFIG_CONTENT")); err != nil {
		fmt.Fprintf(os.Stderr, "orchestra %s opencode: %v\n", command, err)
		return "", "", 1
	}
	kitRoot, err := kitRootForCommand(kitPath)
	if err != nil {
		fmt.Fprintf(os.Stderr, "orchestra: %v\n", err)
		return "", "", 2
	}
	home, err := os.UserHomeDir()
	if err != nil {
		fmt.Fprintf(os.Stderr, "orchestra %s opencode: %v\n", command, err)
		return "", "", 1
	}
	globalRoot, err = opencodeinstall.GlobalRoot(os.Getenv("XDG_CONFIG_HOME"), home)
	if err != nil {
		fmt.Fprintf(os.Stderr, "orchestra %s opencode: %v\n", command, err)
		return "", "", 1
	}
	return kitRoot, globalRoot, 0
}

// modelsOpencodeCore runs the model-only update over an already
// resolved kit root and global root with an already collected Models
// map, then reports the result exactly as the direct command does. The
// interactive menu runs this exact core with its huh collector's map,
// so the command and the menu cannot drift.
func modelsOpencodeCore(kitRoot, globalRoot string, dryRun bool, models map[string]string) int {
	res, err := opencodeinstall.RunModelsUpdate(opencodeinstall.UpdateOptions{
		KitRoot:    kitRoot,
		GlobalRoot: globalRoot,
		DryRun:     dryRun,
		NewModels:  models,
	})
	if err != nil {
		printOpencodeError(err)
		return 1
	}
	fmt.Print(res.Describe())
	if res.DryRun {
		fmt.Println("dry-run: nothing was written")
		return 0
	}
	fmt.Println("model update complete: only managed agent model lines changed")
	return 0
}

// installOpencodeCore runs the OpenCode install over an already
// resolved kit root and global root with an already collected Models
// map, then reports the plan, the replacements, the writes, and the
// kept backups exactly as the direct command does. The interactive menu
// runs this exact core with its huh collector's map over the new
// agents alone, so the command and the menu cannot drift.
func installOpencodeCore(kitRoot, globalRoot string, dryRun bool, models map[string]string) int {
	projectDir, _ := os.Getwd()
	res, err := opencodeinstall.Run(opencodeinstall.Options{
		KitRoot:    kitRoot,
		GlobalRoot: globalRoot,
		ProjectDir: projectDir,
		DryRun:     dryRun,
		Models:     models,
	})
	if err != nil {
		printOpencodeError(err)
		return 1
	}

	fmt.Println(res.Plan.Describe())
	if res.DryRun {
		fmt.Println("dry-run: nothing was written")
		return 0
	}
	for _, path := range res.Replaced {
		fmt.Printf("replaced %s\n", path)
	}
	for _, path := range res.Written {
		fmt.Printf("wrote %s\n", path)
	}
	for _, path := range res.AgentBackupPaths {
		fmt.Printf("backup kept at %s\n", path)
	}
	if res.BackupPath != "" {
		fmt.Printf("backup kept at %s\n", res.BackupPath)
	}
	fmt.Println("install complete: OpenCode V2 global configuration now serves the kit")
	return 0
}

// installModels resolves the Models map for an install run from the
// read-only inspection of the existing global state: every preserved
// agent is announced with the model its own file keeps (it is never
// prompted — the file's model line is the one field an install
// preserves), and only the missing agents are prompted for an explicit
// choice. With no missing agents it returns an empty map without
// prompting or requiring a terminal, so rerunning an unchanged install
// works non-interactively.
func installModels(inspected *opencodeinstall.InstalledModels) (map[string]string, error) {
	for _, id := range opencodeinstall.FixedRoleIDs() {
		if model, ok := inspected.Preserved[id]; ok {
			fmt.Printf("agent %s: existing global file keeps its own model %s (the only field preserved; every other field is freshly composed)\n", id, model)
		}
	}
	if len(inspected.Missing) == 0 {
		fmt.Println("no new agents to create: no model prompt is needed")
		return map[string]string{}, nil
	}
	fmt.Printf("new agent%s to create: %s\n", plural(len(inspected.Missing)), strings.Join(inspected.Missing, ", "))
	return promptModelChoices(inspected.Missing)
}

// promptModelChoices interactively collects an explicit model choice for
// each agent in ids. It lists the available models via the documented
// `opencode models` command, accepts a list number or a listed ID, and
// requires a choice for every listed agent before returning. An empty
// ids list prompts nothing and never requires a terminal; any read
// failure or a non-interactive terminal otherwise aborts with an error
// before any write.
func promptModelChoices(ids []string) (map[string]string, error) {
	choices := map[string]string{}
	if len(ids) == 0 {
		return choices, nil
	}
	if !stdinIsTTY() {
		return nil, errors.New("stdin is not an interactive terminal; every prompted agent needs an explicit model choice before anything is written — rerun from a terminal (non-interactive runs fail closed)")
	}
	models, err := opencodeinstall.ListModels()
	if err != nil {
		return nil, err
	}
	fmt.Println("Available models (from `opencode models`):")
	for i, model := range models {
		fmt.Printf("  %3d. %s\n", i+1, model.ID)
	}
	fmt.Println("Pick a number or type a listed ID for every agent. No default model is inherited.")

	reader := bufio.NewReader(os.Stdin)
	for _, id := range ids {
		for {
			fmt.Printf("Model for agent %q: ", id)
			line, err := reader.ReadString('\n')
			if err != nil && line == "" {
				return nil, fmt.Errorf("reading the model choice for %s: %v (aborting before any write)", id, err)
			}
			model, reason := resolveModelChoice(strings.TrimSpace(line), models)
			if reason != "" {
				fmt.Printf("  %s\n", reason)
				continue
			}
			choices[id] = model
			break
		}
	}
	return choices, nil
}

// resolveModelChoice maps one prompt answer to a model ID: a 1-based list
// number or an exact listed ID. Anything else explains why it was
// rejected.
func resolveModelChoice(input string, models []opencodeinstall.ListedModel) (string, string) {
	if input == "" {
		return "", "an explicit model is required; nothing is written until every agent has a choice"
	}
	if n, err := strconv.Atoi(input); err == nil {
		if n < 1 || n > len(models) {
			return "", fmt.Sprintf("%d is out of range 1-%d", n, len(models))
		}
		return models[n-1].ID, ""
	}
	for _, model := range models {
		if model.ID == input {
			return model.ID, ""
		}
	}
	return "", "not in the list from `opencode models` — pick a listed number or ID"
}

// stdinIsTTY reports whether stdin is an interactive terminal.
func stdinIsTTY() bool {
	info, err := os.Stdin.Stat()
	return err == nil && (info.Mode()&os.ModeCharDevice) != 0
}

// printOpencodeError reports a failed run. Reasons are listed one per
// line; the package never quotes file contents, so error output cannot
// leak config or secret material.
func printOpencodeError(err error) {
	switch typed := err.(type) {
	case *opencodeinstall.KitInvalidError:
		fmt.Fprintf(os.Stderr, "orchestra opencode: %s\n", typed.Error())
		for _, problem := range typed.Problems {
			fmt.Fprintf(os.Stderr, "  - %v\n", problem)
		}
	case *opencodeinstall.RefusedError:
		fmt.Fprintf(os.Stderr, "orchestra opencode: %s\n", typed.Error())
		for _, reason := range typed.Reasons {
			fmt.Fprintf(os.Stderr, "  - %s\n", reason)
		}
	default:
		fmt.Fprintf(os.Stderr, "orchestra opencode: %v\n", err)
	}
}

// printClaudeError reports a failed claude install. Reasons are listed
// one per line; the package never quotes file contents, so error
// output cannot leak configuration or secret material.
func printClaudeError(err error) {
	switch typed := err.(type) {
	case *claudeinstall.KitInvalidError:
		fmt.Fprintf(os.Stderr, "orchestra claude: %s\n", typed.Error())
		for _, problem := range typed.Problems {
			fmt.Fprintf(os.Stderr, "  - %v\n", problem)
		}
	case *claudeinstall.RefusedError:
		fmt.Fprintf(os.Stderr, "orchestra claude: %s\n", typed.Error())
		for _, reason := range typed.Reasons {
			fmt.Fprintf(os.Stderr, "  - %s\n", reason)
		}
	default:
		fmt.Fprintf(os.Stderr, "orchestra claude: %v\n", err)
	}
}

func plural(n int) string {
	if n == 1 {
		return ""
	}
	return "s"
}
