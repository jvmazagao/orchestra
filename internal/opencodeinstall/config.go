package opencodeinstall

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strconv"
	"strings"

	"github.com/tidwall/jsonc"
)

// CheckEnvironment refuses to run when OpenCode is pointed at a different
// configuration source through the environment: rewriting the global config
// file would then be misleading. Variable names are reported, never their
// values.
func CheckEnvironment(opencodeConfig, opencodeConfigContent string) error {
	var set []string
	if opencodeConfig != "" {
		set = append(set, "OPENCODE_CONFIG")
	}
	if opencodeConfigContent != "" {
		set = append(set, "OPENCODE_CONFIG_CONTENT")
	}
	if len(set) > 0 {
		return fmt.Errorf("refusing to run: %s %s set, so OpenCode reads its configuration from there instead of the global config file this command manages; unset %s or manage that configuration manually",
			strings.Join(set, " and "), pluralIs(len(set)), strings.Join(set, " and "))
	}
	return nil
}

func pluralIs(n int) string {
	if n == 1 {
		return "is"
	}
	return "are"
}

// GlobalRoot resolves the OpenCode V2 global configuration root:
// $XDG_CONFIG_HOME/opencode when XDG_CONFIG_HOME holds an absolute path,
// otherwise ~/.config/opencode. A relative XDG_CONFIG_HOME is refused
// rather than silently ignored or interpreted against the working
// directory.
func GlobalRoot(xdgConfigHome, home string) (string, error) {
	if xdgConfigHome != "" {
		if !filepath.IsAbs(xdgConfigHome) {
			return "", errors.New("XDG_CONFIG_HOME is set but is not an absolute path; refusing to guess where OpenCode's global configuration lives")
		}
		return filepath.Join(xdgConfigHome, "opencode"), nil
	}
	if home == "" {
		return "", errors.New("cannot resolve the user home directory")
	}
	return filepath.Join(home, ".config", "opencode"), nil
}

// globalConfigNames are the global config file names OpenCode V2 reads, in
// preference order for reporting.
var globalConfigNames = []string{"opencode.json", "opencode.jsonc"}

// findGlobalConfig returns the single existing global config file path.
// Both files existing at once is reported as dual — the caller refuses
// rather than guessing which one OpenCode reads.
func findGlobalConfig(root string) (path string, exists bool, dual bool) {
	jsonPath := filepath.Join(root, "opencode.json")
	jsoncPath := filepath.Join(root, "opencode.jsonc")
	jsonExists := pathExists(jsonPath)
	jsoncExists := pathExists(jsoncPath)
	if jsonExists && jsoncExists {
		return "", true, true
	}
	if jsonExists {
		return jsonPath, true, false
	}
	if jsoncExists {
		return jsoncPath, true, false
	}
	return "", false, false
}

// pathExists reports whether any entry (of any type) exists at path.
func pathExists(path string) bool {
	_, err := os.Lstat(path)
	return err == nil
}

// loadedConfig is the parsed global config file.
type loadedConfig struct {
	// Path is the config file path.
	Path string
	// IsJSONC reports whether the file keeps a .jsonc name. Such a file is
	// rewritten as plain JSON syntax (comments and trailing commas lost,
	// user-approved) while keeping its file name.
	IsJSONC bool
	// Raw is the original file content, used verbatim for the backup.
	Raw []byte
	// Fields holds every top-level key with its value preserved as raw
	// JSON, so unknown keys and values survive the rewrite.
	Fields map[string]json.RawMessage
	// Mode is the file's permission bits, preserved on rewrite.
	Mode os.FileMode
	// HasDefault reports whether a default_agent key exists.
	HasDefault bool
	// DefaultAgent is the existing default_agent value when it is a string.
	DefaultAgent string
	// DefaultIsString reports whether the existing default_agent is a
	// JSON string.
	DefaultIsString bool
	// ConfigAgents are the agent IDs defined inline in the config's
	// "agents" object, if any.
	ConfigAgents map[string]bool
	// LegacyConfigAgents are agent IDs found under the legacy singular
	// "agent" object, when that entry is an object. A non-object "agent"
	// value (for example a plain model string) is legitimate legacy
	// syntax and is ignored.
	LegacyConfigAgents map[string]bool
}

// loadGlobalConfig reads and parses the global config file. A symbolic
// link is refused; content that is not JSON (after JSONC comment and
// trailing-comma stripping for .jsonc) is refused with a message that
// never quotes file content. A whitespace-only file is treated as an
// empty object.
func loadGlobalConfig(path string) (*loadedConfig, error) {
	info, err := os.Lstat(path)
	if err != nil {
		return nil, err
	}
	if info.Mode()&os.ModeSymlink != 0 {
		return nil, fmt.Errorf("global config file %s is a symbolic link; refusing to write through it", path)
	}
	raw, err := os.ReadFile(path)
	if err != nil {
		return nil, err
	}
	isJSONC := strings.HasSuffix(path, ".jsonc")
	jsonBytes := raw
	if isJSONC {
		jsonBytes = jsonc.ToJSON(raw)
	}
	cfg := &loadedConfig{
		Path:               path,
		IsJSONC:            isJSONC,
		Raw:                raw,
		Fields:             map[string]json.RawMessage{},
		Mode:               info.Mode().Perm(),
		ConfigAgents:       map[string]bool{},
		LegacyConfigAgents: map[string]bool{},
	}
	if len(bytes.TrimSpace(jsonBytes)) == 0 {
		return cfg, nil
	}
	if err := json.Unmarshal(bytes.TrimSpace(jsonBytes), &cfg.Fields); err != nil {
		return nil, fmt.Errorf("global config %s is not valid JSON%s (file content withheld); refusing to rewrite it", filepath.Base(path), jsoncNote(isJSONC))
	}
	if rawAgents, ok := cfg.Fields["agents"]; ok {
		var agents map[string]json.RawMessage
		if err := json.Unmarshal(rawAgents, &agents); err != nil {
			return nil, fmt.Errorf("global config %s: the \"agents\" entry is not an object (content withheld); refusing", filepath.Base(path))
		}
		for id := range agents {
			cfg.ConfigAgents[id] = true
		}
	}
	if rawLegacy, ok := cfg.Fields["agent"]; ok {
		var legacy map[string]json.RawMessage
		if err := json.Unmarshal(rawLegacy, &legacy); err == nil {
			for id := range legacy {
				cfg.LegacyConfigAgents[id] = true
			}
		}
	}
	if rawDefault, ok := cfg.Fields["default_agent"]; ok {
		cfg.HasDefault = true
		var value string
		if err := json.Unmarshal(rawDefault, &value); err == nil {
			cfg.DefaultAgent = value
			cfg.DefaultIsString = true
		}
	}
	return cfg, nil
}

func jsoncNote(isJSONC bool) string {
	if isJSONC {
		return " after stripping JSONC comments and trailing commas"
	}
	return ""
}

// encodeConfig renders the global config: every existing field preserved
// as raw JSON plus default_agent set to defaultAgent (when non-empty).
// Keys come out in Go's deterministic sorted order; values keep their
// original bytes. The output is strict JSON regardless of the original
// file's JSONC syntax.
func encodeConfig(fields map[string]json.RawMessage, defaultAgent string) ([]byte, error) {
	out := make(map[string]json.RawMessage, len(fields)+1)
	for key, value := range fields {
		if key == "default_agent" {
			continue
		}
		out[key] = value
	}
	if defaultAgent != "" {
		out["default_agent"] = json.RawMessage(strconv.Quote(defaultAgent))
	}
	data, err := json.MarshalIndent(out, "", "  ")
	if err != nil {
		return nil, err
	}
	return append(data, '\n'), nil
}

// backupName builds the unique backup file name for a config about to be
// replaced: <original>.agentsync.backup.<stamp>.<attempt>. The timestamp
// comes from the injected clock so names are deterministic in tests.
func backupName(path, stamp string, attempt int) string {
	return fmt.Sprintf("%s.agentsync.backup.%s.%d", path, stamp, attempt)
}

// tempName builds the temp file name used for atomic config replacement.
func tempName(path, stamp string, attempt int) string {
	return filepath.Join(filepath.Dir(path), fmt.Sprintf(".%s.agentsync-tmp.%s.%d", filepath.Base(path), stamp, attempt))
}

// overrideWarnings reports global configuration that may shadow or
// override the agents and skills this installer writes: plugins (which
// can contribute or override agents and skills at runtime) and managed or
// config-level permission policy. None of it is ever modified by this
// installer — an oh-my-opencode-style setup stays exactly as it is — it
// is only surfaced so the user can review it, for example before wiping
// an old setup in favor of this kit.
func overrideWarnings(root string, cfg *loadedConfig) []string {
	var warnings []string
	if pluginsDir := filepath.Join(root, "plugins"); pathExists(pluginsDir) {
		warnings = append(warnings, fmt.Sprintf("a plugins directory exists at %s; plugin-provided agents and skills may override or collide with the ones this install writes — review or remove it before relying on this install", pluginsDir))
	}
	if cfg == nil {
		return warnings
	}
	var pluginKeys []string
	for _, key := range []string{"plugin", "plugins"} {
		if _, ok := cfg.Fields[key]; ok {
			pluginKeys = append(pluginKeys, key)
		}
	}
	if len(pluginKeys) > 0 {
		warnings = append(warnings, fmt.Sprintf("global config sets %s; plugin-provided agents and skills may override or collide with the kit's global agents and skills — the setting is preserved untouched, review it before relying on this install", quoteJoin(pluginKeys)))
	}
	if _, ok := cfg.Fields["managed"]; ok {
		warnings = append(warnings, "global config has a \"managed\" entry; a managed policy may override the per-agent permissions this installer writes — it is never modified by this installer")
	}
	for _, key := range []string{"permission", "permissions"} {
		if _, ok := cfg.Fields[key]; ok {
			warnings = append(warnings, fmt.Sprintf("global config sets a top-level %q policy; it may override the per-agent permissions in the installed agent files — it is preserved untouched", key))
		}
	}
	return warnings
}

// quoteJoin renders keys as a quoted, comma-separated list.
func quoteJoin(keys []string) string {
	quoted := make([]string, 0, len(keys))
	for _, key := range keys {
		quoted = append(quoted, strconv.Quote(key))
	}
	return strings.Join(quoted, " and ")
}

// projectOverrideWarnings reports — without ever failing — project-level
// agents that would override the globally installed ones for sessions in
// the current project. The check is bounded to the project directory
// itself: it does not walk parent directories, and it never writes.
func projectOverrideWarnings(projectDir string) []string {
	if projectDir == "" {
		return nil
	}
	var warnings []string
	for _, spec := range fixedRoles {
		path := filepath.Join(projectDir, ".opencode", "agents", spec.id+".md")
		if pathExists(path) {
			warnings = append(warnings, fmt.Sprintf("project agent %q exists at %s and overrides the global %q agent for sessions in that project (global defaults may be overridden by project config)", spec.id, path, spec.id))
		}
	}
	for _, name := range globalConfigNames {
		path := filepath.Join(projectDir, name)
		data, err := os.ReadFile(path)
		if err != nil {
			continue
		}
		jsonBytes := data
		if strings.HasSuffix(name, ".jsonc") {
			jsonBytes = jsonc.ToJSON(data)
		}
		if len(bytes.TrimSpace(jsonBytes)) == 0 {
			continue
		}
		var cfg struct {
			Agents map[string]json.RawMessage `json:"agents"`
		}
		if err := json.Unmarshal(bytes.TrimSpace(jsonBytes), &cfg); err != nil {
			// Best effort only: a project config we cannot parse is not
			// this installer's problem to report or fix.
			continue
		}
		for _, spec := range fixedRoles {
			if _, ok := cfg.Agents[spec.id]; ok {
				warnings = append(warnings, fmt.Sprintf("project config %s defines agent %q, which overrides the global agent of the same ID for sessions in that project", path, spec.id))
			}
		}
	}
	return warnings
}
