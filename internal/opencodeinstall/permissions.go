package opencodeinstall

import (
	"bytes"
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"gopkg.in/yaml.v3"
)

const (
	permAllow = "allow"
	permAsk   = "ask"
	permDeny  = "deny"
)

var actionIDs = []string{
	"read",
	"glob",
	"grep",
	"edit",
	"shell",
	"webfetch",
	"websearch",
	"skill",
	"subagent",
	"question",
	"todowrite",
	"external_directory",
}

type permRule struct {
	key   string
	value any
}

func baseDeny() permRule {
	return permRule{key: "*", value: permDeny}
}

func readRules() []permRule {
	return []permRule{
		{key: "*", value: permAllow},
		{key: "*.env", value: permAsk},
		{key: "*.env.*", value: permAsk},
		{key: "*.env.example", value: permAllow},
	}
}

func allowlistRules(ids []string) []permRule {
	rules := []permRule{{key: "*", value: permDeny}}
	for _, id := range ids {
		rules = append(rules, permRule{key: id, value: permAllow})
	}
	return rules
}

// maestroShellAllowedCommands is the narrow, ordered command list the
// maestro's shell rules set to allow after the broad ask base. It
// exists for the task-scoped Git and pull-request flow (the commit-pr
// skill, applied only on the user's explicit request): each pattern
// ends in " *", which per OpenCode V2's documented matching also
// covers the bare command before the wildcard. The list is
// deliberately literal and narrow — no "git *" or "gh *" wildcard —
// and it is a static convenience only: broader than any single task's
// authorization, never task enforcement, never a guarantee the host
// skips its prompt, and never complete argument validation. The base
// ask still gates every other command.
var maestroShellAllowedCommands = []string{
	"git status *",
	"git diff *",
	"git log *",
	"git switch -c *",
	"git add *",
	"git commit *",
	"git push *",
	"gh pr create *",
}

// maestroShellDeniedCommands denies the obvious dangerous forms of
// the allowed commands, emitted after the allows so the last
// matching entry wins. This is NOT complete argument validation: the
// patterns are prefix-shaped, so a flag reordered past other arguments
// (a trailing "--force", say) is not caught by them — the role
// text's Never list, the task's authorization, and the operator's
// rules remain the real boundary. Branch deletion, reset, clean, and
// every other unlisted command stay on the broad ask base,
// behaviorally prohibited where the role text says so.
var maestroShellDeniedCommands = []string{
	"git push --force *",
	"git push --force-with-lease *",
	"git push -f *",
	"git push --mirror *",
	"git push --delete *",
	"git push --no-verify *",
	"git commit --amend *",
	"git commit --no-verify *",
}

// validatorShellDeniedCommands are the commands the validator never
// runs even though its shell is otherwise allowed: destructive forms
// and the project-listed ones (plinky). Static and prefix-shaped, so
// not complete argument validation — the role text's Never list and
// the project's own rules remain the real boundary.
var validatorShellDeniedCommands = []string{
	"make migrate-reset *",
	"make down-local-stack *",
	"rm -rf *",
	"git push *",
	"git reset --hard *",
	"git clean *",
	"cat *.env",
	"cat .env *",
}

// validatorShellRules lets the validator run the checks maestro asked
// for without a per-call prompt: the request is the approval.
func validatorShellRules() []permRule {
	rules := []permRule{{key: "*", value: permAllow}}
	for _, cmd := range validatorShellDeniedCommands {
		rules = append(rules, permRule{key: cmd, value: permDeny})
	}
	return rules
}

func maestroShellRules() []permRule {
	rules := []permRule{{key: "*", value: permAsk}}
	for _, cmd := range maestroShellAllowedCommands {
		rules = append(rules, permRule{key: cmd, value: permAllow})
	}
	for _, cmd := range maestroShellDeniedCommands {
		rules = append(rules, permRule{key: cmd, value: permDeny})
	}
	return rules
}

// builderTempDirCandidates lists the candidate global temporary
// directories for the builder's narrow outside-the-project exception,
// in a fixed order for deterministic output: the conventional shared
// "/tmp", then the canonical temporary directory the host reports
// through os.TempDir (already expanded by the runtime — never the
// literal "$TMPDIR" string, which would never match a real path).
func builderTempDirCandidates() []string {
	return []string{"/tmp", os.TempDir()}
}

// canonicalTempDirs canonicalizes candidate directories, best
// effort: filepath.Abs and Clean, then filepath.EvalSymlinks where it
// succeeds (on macOS this resolves "/tmp" to "/private/tmp"); a
// candidate that cannot be resolved is kept in its cleaned absolute
// form rather than dropped. Duplicates collapse in first-seen order,
// and the root directory is never included — there is no "/" fallback.
func canonicalTempDirs(candidates ...string) []string {
	var dirs []string
	seen := make(map[string]bool)
	for _, candidate := range candidates {
		if candidate == "" {
			continue
		}
		dir, err := filepath.Abs(candidate)
		if err != nil {
			continue
		}
		dir = filepath.Clean(dir)
		if resolved, err := filepath.EvalSymlinks(dir); err == nil {
			dir = filepath.Clean(resolved)
		}
		if dir == string(filepath.Separator) {
			continue
		}
		if seen[dir] {
			continue
		}
		seen[dir] = true
		dirs = append(dirs, dir)
	}
	return dirs
}

// tempDirAllowKeys returns the "/*"-boundary resource patterns for the
// canonical global temporary directories, in the same deterministic
// order. Only paths under those directories match a key — the bare
// directory does not.
func tempDirAllowKeys() []string {
	keys := make([]string, 0, 2)
	for _, dir := range canonicalTempDirs(builderTempDirCandidates()...) {
		keys = append(keys, filepath.ToSlash(dir)+"/*")
	}
	return keys
}

// builderExternalDirRules is the builder's narrow
// outside-the-project exception: a broad deny first, then allow
// entries for exactly the canonical global temporary directories the
// host offers. The allows cover only the user-requested output the
// task names under those directories; every other path outside the
// working directory stays denied — there is no all-external wildcard
// allow. The rule is a permission to save a file there through file
// tools, not a write-only sandbox and not authority over the
// directory: execution and deletion are separate permissions this
// list never grants, and unrelated files there stay off-limits.
func builderExternalDirRules() []permRule {
	rules := []permRule{{key: "*", value: permDeny}}
	for _, key := range tempDirAllowKeys() {
		rules = append(rules, permRule{key: key, value: permAllow})
	}
	return rules
}

// builderEditRules keeps the builder's broad approval-gated edit and
// adds the same narrow temporary-directory allows, then — after
// those, because the last matching entry wins — re-states the .env
// posture: V2's "*" matches "/", so an absolute path under a
// temporary directory still matches the "*.env" patterns, keeping
// .env files approval-gated (and .env.example plain allowed)
// everywhere, temporary directories included.
func builderEditRules() []permRule {
	rules := []permRule{{key: "*", value: permAsk}}
	for _, key := range tempDirAllowKeys() {
		rules = append(rules, permRule{key: key, value: permAllow})
	}
	rules = append(rules,
		permRule{key: "*.env", value: permAsk},
		permRule{key: "*.env.*", value: permAsk},
		permRule{key: "*.env.example", value: permAllow},
	)
	return rules
}

func permissionsFor(spec roleSpec) []permRule {
	maestro := spec.id == RoleMaestro
	builder := spec.id == RoleBuilder
	researcher := spec.id == RoleResearcher
	scout := spec.id == RoleScout
	validator := spec.id == RoleValidator

	editRule := permRule{key: "edit", value: permDeny}
	if builder {
		editRule = permRule{key: "edit", value: builderEditRules()}
	} else if researcher {

		editRule = permRule{key: "edit", value: []permRule{{key: "*", value: permAsk}}}
	}

	var shell any = permDeny
	if maestro {
		// The maestro's shell keeps a broad ask base with a narrow,
		// static Git/PR allowlist on top and deny entries for its
		// obvious dangerous forms — a convenience that never replaces
		// the per-task authorization the role text demands, and never
		// a guarantee the host skips its prompt; see
		// maestroShellAllowedCommands. Every other command still asks.
		shell = maestroShellRules()
	} else if validator {
		// maestro's "run all necessary validations" is the approval;
		// only the denies in validatorShellDeniedCommands still stop it.
		shell = validatorShellRules()
	} else if builder || researcher || scout {
		// Every ask is a broad runtime gate, not a per-command
		// sandbox: what the shell may do is the role text's
		// discipline — the builder's is filesystem-only, each call
		// under the user's explicit approval, and never
		// verification.
		shell = permAsk
	}

	subagentRule := permRule{key: "subagent", value: permDeny}
	if maestro {
		subagentRule = permRule{key: "subagent", value: allowlistRules([]string{RoleRanger, RoleDesigner, RoleBuilder, RoleScout, RoleValidator})}
	}

	question := permDeny
	if maestro || researcher {
		question = permAllow
	}

	todowrite := permDeny
	if maestro {
		todowrite = permAllow
	}

	web := permDeny
	if researcher || scout {
		web = permAllow
	}

	skillRule := permRule{key: "skill", value: permDeny}
	if len(spec.grantedSkills) > 0 {
		skillRule = permRule{key: "skill", value: allowlistRules(spec.grantedSkills)}
	}

	var externalDir any = permDeny
	if researcher {
		// The research-paper workflow keeps its interim draft at a
		// temporary location outside the working directory. The ask
		// is the runtime permission gate every such access passes
		// through: the role text pre-approves the draft workflow
		// itself and asks no additional conversational question per
		// draft access, but it never bypasses this gate.
		externalDir = permAsk
	} else if builder {
		// The builder's narrow exception: everything outside the
		// working directory stays denied except the canonical global
		// temporary directories, where exactly the user-requested
		// output the task names may be saved through file tools. Not
		// a write-only sandbox — see builderExternalDirRules.
		externalDir = builderExternalDirRules()
	}

	baseRule := baseDeny()
	if maestro || scout || researcher {
		baseRule = permRule{key: "*", value: permAsk}
	}
	rules := []permRule{baseRule}
	rules = append(rules,
		permRule{key: "read", value: readRules()},
		permRule{key: "glob", value: permAllow},
		permRule{key: "grep", value: permAllow},
		editRule,
		permRule{key: "shell", value: shell},
		permRule{key: "webfetch", value: web},
		permRule{key: "websearch", value: web},
		skillRule,
		subagentRule,
		permRule{key: "question", value: question},
		permRule{key: "todowrite", value: todowrite},
		permRule{key: "external_directory", value: externalDir},
	)
	return rules
}

func strScalar(v string) *yaml.Node {
	return &yaml.Node{Kind: yaml.ScalarNode, Tag: "!!str", Value: v}
}

func appendPair(m *yaml.Node, key string, val *yaml.Node) {
	m.Content = append(m.Content, strScalar(key), val)
}

func permissionsListNode(rules []permRule) *yaml.Node {
	list := &yaml.Node{Kind: yaml.SequenceNode}
	appendEntry := func(action, resource, effect string) {
		entry := &yaml.Node{Kind: yaml.MappingNode}
		appendPair(entry, "action", strScalar(action))
		appendPair(entry, "resource", strScalar(resource))
		appendPair(entry, "effect", strScalar(effect))
		list.Content = append(list.Content, entry)
	}
	for _, rule := range rules {
		switch value := rule.value.(type) {
		case string:
			appendEntry(rule.key, "*", value)
		case []permRule:
			for _, nested := range value {
				effect, ok := nested.value.(string)
				if !ok {

					panic(fmt.Sprintf("opencodeinstall: unexpected permRule value %T", nested.value))
				}
				appendEntry(rule.key, nested.key, effect)
			}
		default:

			panic(fmt.Sprintf("opencodeinstall: unexpected permRule value %T", rule.value))
		}
	}
	return list
}

// legacyGuardrailsText is the "Boundaries enforced by this agent
// file" section exactly as this kit shipped it before the builder's
// narrow temporary-directory exception was composed into the live
// text. It is frozen, not dead weight: the legacy researcher
// snapshot (rolespec.go) composes through agentMarkdownRules, and
// that snapshot must stay byte-stable so a global researcher file
// written by an older kit is still recognized as the kit's own
// former composition. Do not edit it; edit guardrailsText instead.
const legacyGuardrailsText = `
---

## Boundaries enforced by this agent file

The "permissions" block in this file's frontmatter is the technical
enforcement of the role above. Treat every rule as binding:

- "deny" rules are hard boundaries: never attempt the action, and never
  route around it (through a subagent, a script, or any other means).
- The runtime applies "ask" rules and every prompt they raise is
  honored, never bypassed or presumed answered. Where the host
  recognizes a persisted approval (an "Allow always" choice) for a
  call the role's own text authorizes, no redundant conversational
  question is added on top — but a stricter effective rule still
  requiring explicit approval for each use keeps asking for each
  use, and a task's authorization never converts an "ask" rule
  into "allow".
- Only the skills listed under "skill" are granted for a run. A skill that
  is merely present, discovered, or described elsewhere is not loaded;
  never act on a skill that is not granted.
- Only the subagents listed under "subagent" may be started; this agent
  never delegates to anything else.
- Stay inside the working directory you were given:
  "external_directory" access is denied for every role except the
  researcher, whose research-paper workflow keeps its interim draft
  outside the project; the researcher's "external_directory" rule is
  "ask", so every access outside the working directory requires
  explicit user approval.
- ".env" files are never read or changed without approval;
  ".env.example" files are safe to read.
- The permissions list is ordered: the broad default deny comes first
  and specific carve-outs follow it, so a later, more specific rule
  wins for its action and resource pattern.

Where the role text above is more ambitious than these permissions, the
permissions win.
`

// guardrailsText is the current section appended to every composed
// agent file. It drifts deliberately from the frozen
// legacyGuardrailsText above: the external_directory bullet now
// carries the builder's narrow temporary-directory exception beside
// the researcher's ask, and a new bullet states what narrow allow
// entries are and are not. The frozen half stays untouched so older
// installs remain recognizable.
const guardrailsText = `
---

## Boundaries enforced by this agent file

The "permissions" block in this file's frontmatter is the technical
enforcement of the role above. Treat every rule as binding:

- "deny" rules are hard boundaries: never attempt the action, and never
  route around it (through a subagent, a script, or any other means).
- The runtime applies "ask" rules and every prompt they raise is
  honored, never bypassed or presumed answered. Where the host
  recognizes a persisted approval (an "Allow always" choice) for a
  call the role's own text authorizes, no redundant conversational
  question is added on top — but a stricter effective rule still
  requiring explicit approval for each use keeps asking for each
  use, and a task's authorization never converts an "ask" rule
  into "allow".
- Narrow "allow" entries, where a role carries them, are static
  conveniences this installer emits — never task authorization,
  never exhaustive validation of commands, arguments, or paths, and
  never a security boundary. The role text's own discipline stays
  binding on top of them, and any stricter effective rule still
  asks.
- Only the skills listed under "skill" are granted for a run. A skill that
  is merely present, discovered, or described elsewhere is not loaded;
  never act on a skill that is not granted.
- Only the subagents listed under "subagent" may be started; this agent
  never delegates to anything else.
- Stay inside the working directory you were given:
  "external_directory" access is denied for every role except the
  researcher and a narrow builder exception. The researcher's
  research-paper workflow keeps its interim draft outside the
  project; the researcher's "external_directory" rule is "ask", so
  every access outside the working directory requires explicit
  user approval. The builder alone carries static allows for the
  machine's global temporary directories — the conventional /tmp
  and the canonical temporary directory the host reports — and
  they cover only the exact output file the task names and the
  user requests, saved with file tools: no executing anything
  there, no deleting, no inspecting unrelated files, no
  overwriting an existing file without explicit authorization, and
  no write-only sandbox. Every other path outside the working
  directory stays denied for the builder.
- ".env" files are never read or changed without approval;
  ".env.example" files are safe to read.
- The permissions list is ordered: a broad default rule comes first
  — ask for maestro, scout, and researcher, deny for every other
  role — and specific carve-outs follow it, so a later, more
  specific rule wins for its action and resource pattern.

Where the role text above is more ambitious than these permissions, the
permissions win.
`

func agentMarkdown(role *roleDoc, spec roleSpec, model string) (string, error) {
	return agentMarkdownGuardrails(role, spec.mode, permissionsFor(spec), guardrailsText, model)
}

// agentMarkdownRules composes under the frozen legacy guardrails: it
// is the entry point the frozen legacy researcher snapshot composes
// through (rolespec.go), and that snapshot must stay byte-stable.
// Current compositions go through agentMarkdown, which carries the
// live guardrails text.
func agentMarkdownRules(role *roleDoc, mode string, rules []permRule, model string) (string, error) {
	return agentMarkdownGuardrails(role, mode, rules, legacyGuardrailsText, model)
}

func agentMarkdownGuardrails(role *roleDoc, mode string, rules []permRule, guardrails string, model string) (string, error) {
	front := &yaml.Node{Kind: yaml.MappingNode}
	appendPair(front, "description", strScalar(role.Description))
	appendPair(front, "mode", strScalar(mode))
	appendPair(front, "model", strScalar(model))
	appendPair(front, "permissions", permissionsListNode(rules))
	doc := &yaml.Node{Kind: yaml.DocumentNode, Content: []*yaml.Node{front}}

	var buf bytes.Buffer
	enc := yaml.NewEncoder(&buf)
	enc.SetIndent(2)
	if err := enc.Encode(doc); err != nil {
		return "", fmt.Errorf("composing %s: %w", role.ID, err)
	}
	if err := enc.Close(); err != nil {
		return "", fmt.Errorf("composing %s: %w", role.ID, err)
	}

	body := normalizeBody(role.Body)
	return "---\n" + buf.String() + "---\n\n" + body + guardrails, nil
}

func normalizeBody(body string) string {
	b := strings.TrimLeft(body, "\n")
	if b == "" {
		return ""
	}
	if !strings.HasSuffix(b, "\n") {
		b += "\n"
	}
	return b
}
