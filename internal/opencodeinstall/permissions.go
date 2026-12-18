package opencodeinstall

import (
	"bytes"
	"fmt"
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

func permissionsFor(spec roleSpec) []permRule {
	maestro := spec.id == RoleMaestro
	builder := spec.id == RoleBuilder
	researcher := spec.id == RoleResearcher
	scout := spec.id == RoleScout
	validator := spec.id == RoleValidator

	editRule := permRule{key: "edit", value: permDeny}
	if builder || researcher {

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

func agentMarkdown(role *roleDoc, spec roleSpec, model string) (string, error) {
	return agentMarkdownRules(role, spec.mode, permissionsFor(spec), model)
}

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
