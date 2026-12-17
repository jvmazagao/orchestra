package opencodeinstall

import (
	"bytes"
	"fmt"
	"strings"

	"gopkg.in/yaml.v3"
)

// Permission values used in generated agent frontmatter.
const (
	permAllow = "allow"
	permAsk   = "ask"
	permDeny  = "deny"
)

// actionIDs is the closed set of OpenCode V2 action IDs this installer emits
// policies for. Every generated permissions block lists all of them plus the
// broad base "*" rule, which covers any action outside this list, so no
// role can accidentally receive an unlisted capability.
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

// permRule is one ordered entry of a permissions block: either a flat
// value (allow/ask/deny) or a nested pattern mapping.
type permRule struct {
	key   string
	value any // string or []permRule
}

// baseDeny is the broad base rule every agent starts from.
func baseDeny() permRule {
	return permRule{key: "*", value: permDeny}
}

// readRules grants reading with the .env posture preserved: .env and .env.*
// require approval, .env.example stays readable.
func readRules() []permRule {
	return []permRule{
		{key: "*", value: permAllow},
		{key: "*.env", value: permAsk},
		{key: "*.env.*", value: permAsk},
		{key: "*.env.example", value: permAllow},
	}
}

// allowlistRules denies everything and then allows exactly the listed IDs.
func allowlistRules(ids []string) []permRule {
	rules := []permRule{{key: "*", value: permDeny}}
	for _, id := range ids {
		rules = append(rules, permRule{key: id, value: permAllow})
	}
	return rules
}

// permissionsFor builds the fixed permission policy for one role.
//
// Every agent starts from a broad base deny and receives only the narrow
// allowances of its spec:
//
//   - maestro (primary): read/glob/grep allow (.env ask), shell ask,
//     question allow, todowrite allow; context-task, the eight
//     product-management skills, and commit-pr granted; subagent
//     allowlist ranger/designer/builder/scout/validator —
//     researcher is deliberately NOT listed, because it is an
//     independent global agent, not a maestro child.
//   - ranger, designer (subagents): read/glob/grep allow (.env ask);
//     no edit, no shell, no skills, no delegation, no web.
//   - builder (subagent): read/glob/grep allow (.env ask), edit ask,
//     shell ask — an approval-gated, filesystem-only shell inside the
//     ownership maestro confirmed, never verification; skills
//     limited to react/python/go/no-ai-slop — the named stack
//     profiles plus the writing skill, granted for the writing
//     tasks a task spec names (the unknown profile stays role-only
//     for stack skills; the writing skill is not a stack skill).
//   - researcher (primary, independent global): read/glob/grep allow
//     (.env ask), webfetch/websearch allow, shell ask (read-only
//     investigation per its role), question allow, skills limited to
//     web-research/docs-research/papers-research; edit ask — the
//     research-paper workflow's own file writes, the interim draft
//     and the final paper; delegation denied; external_directory
//     ask, because the workflow keeps its interim draft outside the
//     working directory. Both asks are runtime permission gates the
//     harness prompts on, not extra conversational questions the
//     role adds: the role text pre-approves the draft workflow
//     itself — create the uniquely named draft before researching,
//     update it after every pass, no additional conversational
//     question per draft access — while every such access still
//     passes through these ask gates normally, never bypassing one.
//   - scout (subagent, maestro child): read/glob/grep allow (.env ask),
//     webfetch/websearch allow, shell ask; no edit, no skills, no
//     delegation, no question.
//   - validator (subagent, maestro child): read/glob/grep allow
//     (.env ask), shell ask — the post-implementation verification
//     delegate; no edit, no web, no skills, no delegation, no
//     question.
//
// webfetch/websearch are denied for every role other than researcher
// and scout. external_directory is denied for every role except the
// researcher, whose research-paper workflow keeps its interim draft
// outside the working directory; the researcher's external_directory
// is ask, so every outside-directory access passes through that
// runtime gate — the role text pre-approves its own draft workflow
// conversationally and never widens or bypasses the gate.
// todowrite
// is allowed only for maestro and denied for every other role:
// upstream v2.5.0 registers the todowrite tool only under its
// experimental.todo flag, which is separately required and never set
// by this installer.
func permissionsFor(spec roleSpec) []permRule {
	maestro := spec.id == RoleMaestro
	builder := spec.id == RoleBuilder
	researcher := spec.id == RoleResearcher
	scout := spec.id == RoleScout
	validator := spec.id == RoleValidator

	editRule := permRule{key: "edit", value: permDeny}
	if builder || researcher {
		// builder edits the files its task owns; the researcher
		// writes only its own research artifacts — the interim
		// draft and the final research paper. Either way the ask
		// is a runtime permission gate every write passes through,
		// not an extra conversational question: the researcher's
		// role text pre-approves the draft workflow itself (no
		// additional conversational question per draft access)
		// while still obeying this gate normally.
		editRule = permRule{key: "edit", value: []permRule{{key: "*", value: permAsk}}}
	}

	shell := permDeny
	if maestro || builder || researcher || scout || validator {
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

	externalDir := permDeny
	if researcher {
		// The research-paper workflow keeps its interim draft at a
		// temporary location outside the working directory. The ask
		// is the runtime permission gate every such access passes
		// through: the role text pre-approves the draft workflow
		// itself and asks no additional conversational question per
		// draft access, but it never bypasses this gate.
		externalDir = permAsk
	}

	rules := []permRule{baseDeny()}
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

// strScalar builds a YAML string scalar node.
func strScalar(v string) *yaml.Node {
	return &yaml.Node{Kind: yaml.ScalarNode, Tag: "!!str", Value: v}
}

// appendPair appends a key/value pair to a YAML mapping node. Node-based
// emission preserves this exact order; Go maps would sort it away.
func appendPair(m *yaml.Node, key string, val *yaml.Node) {
	m.Content = append(m.Content, strScalar(key), val)
}

// permissionsListNode converts ordered permission rules into the OpenCode
// V2 permissions node: an ORDERED LIST of {action, resource, effect}
// entries — the only form V2 supports; a nested action→effect mapping is
// not valid V2. The list order mirrors the ordered semantics of the V2
// docs and this repository's own root-local maestro agent: the broad
// default deny comes first and every carve-out follows it, because the
// last matching rule wins. A flat rule becomes one broad entry
// (resource "*"); a nested group becomes the action's broad rule (its
// "*" child, stated first) followed by one entry per carved-out resource
// pattern.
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
					// permRule values are only ever built by this file.
					panic(fmt.Sprintf("opencodeinstall: unexpected permRule value %T", nested.value))
				}
				appendEntry(rule.key, nested.key, effect)
			}
		default:
			// permRule values are only ever built by this file.
			panic(fmt.Sprintf("opencodeinstall: unexpected permRule value %T", rule.value))
		}
	}
	return list
}

// guardrailsText is appended to every generated agent body. It states the
// enforcement relationship between the role text and the frontmatter
// permissions. The kit's AGENTS.base.md is deliberately NOT composed into
// the body: its verification section tells the agent to run Make targets,
// which contradicts the roles that run no verification (the no-shell
// ranger and designer, and the builder whose approval-gated shell is
// filesystem-only and never verification); the role body plus these
// guardrails carries the safe subset instead.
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

// agentMarkdown composes one OpenCode agent markdown file: YAML frontmatter
// with the fields description, mode, model, permissions — in that order,
// and no neutral kit role fields (name, model_tier, capabilities, skills) —
// followed by the role body and the guardrails. The model is an explicit
// user choice; no default or inherited model is ever written.
func agentMarkdown(role *roleDoc, spec roleSpec, model string) (string, error) {
	return agentMarkdownRules(role, spec.mode, permissionsFor(spec), model)
}

// agentMarkdownRules is the emission core shared by the fixed mapping
// (agentMarkdown) and the frozen legacy researcher snapshot
// (legacyResearcherMarkdown in rolespec.go), so both produce
// byte-identical file shapes.
func agentMarkdownRules(role *roleDoc, mode string, rules []permRule, model string) (string, error) {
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
	return "---\n" + buf.String() + "---\n\n" + body + guardrailsText, nil
}

// normalizeBody trims leading blank lines from a role body and guarantees a
// single trailing newline.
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
