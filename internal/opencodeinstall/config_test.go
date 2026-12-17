package opencodeinstall

import (
	"bytes"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// writeFileT writes content at path with an exact mode.
func writeFileT(t *testing.T, path, content string, mode os.FileMode) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(content), mode); err != nil {
		t.Fatal(err)
	}
	if err := os.Chmod(path, mode); err != nil {
		t.Fatal(err)
	}
}

// allPaths lists every path under root, relative to root.
func allPaths(t *testing.T, root string) []string {
	t.Helper()
	var paths []string
	err := filepath.WalkDir(root, func(path string, entry os.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if path == root {
			return nil
		}
		rel, err := filepath.Rel(root, path)
		if err != nil {
			return err
		}
		paths = append(paths, filepath.ToSlash(rel))
		return nil
	})
	if err != nil && !os.IsNotExist(err) {
		t.Fatal(err)
	}
	return paths
}

func hasString(haystack []string, needle string) bool {
	for _, s := range haystack {
		if strings.Contains(s, needle) {
			return true
		}
	}
	return false
}

func TestGlobalRootResolution(t *testing.T) {
	cases := []struct {
		name    string
		xdg     string
		home    string
		want    string
		wantErr bool
	}{
		{"xdg absolute", "/xdg/conf", "/home/u", "/xdg/conf/opencode", false},
		{"xdg relative refused", "relative/conf", "/home/u", "", true},
		{"xdg empty falls back to home", "", "/home/u", "/home/u/.config/opencode", false},
		{"no home is an error", "", "", "", true},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			got, err := GlobalRoot(tc.xdg, tc.home)
			if tc.wantErr {
				if err == nil {
					t.Fatalf("GlobalRoot(%q, %q) succeeded with %q, want error", tc.xdg, tc.home, got)
				}
				return
			}
			if err != nil {
				t.Fatalf("GlobalRoot(%q, %q): %v", tc.xdg, tc.home, err)
			}
			if got != tc.want {
				t.Errorf("GlobalRoot(%q, %q) = %q, want %q", tc.xdg, tc.home, got, tc.want)
			}
		})
	}
}

func TestCheckEnvironment(t *testing.T) {
	if err := CheckEnvironment("", ""); err != nil {
		t.Errorf("clean environment: unexpected error %v", err)
	}
	err := CheckEnvironment("/some/path/omo.json", "")
	if err == nil {
		t.Fatal("OPENCODE_CONFIG set: want refusal")
	}
	if !strings.Contains(err.Error(), "OPENCODE_CONFIG") {
		t.Errorf("refusal does not name OPENCODE_CONFIG: %v", err)
	}
	if strings.Contains(err.Error(), "/some/path/omo.json") {
		t.Errorf("refusal leaks the environment value: %v", err)
	}
	err = CheckEnvironment("", "contents")
	if err == nil || !strings.Contains(err.Error(), "OPENCODE_CONFIG_CONTENT") {
		t.Errorf("OPENCODE_CONFIG_CONTENT set: want refusal naming it, got %v", err)
	}
}

func TestFindGlobalConfig(t *testing.T) {
	root := t.TempDir()
	if path, exists, dual := findGlobalConfig(root); exists || dual || path != "" {
		t.Errorf("empty root: got (%q, %v, %v), want none", path, exists, dual)
	}
	writeFileT(t, filepath.Join(root, "opencode.jsonc"), "{}", 0o644)
	if path, exists, dual := findGlobalConfig(root); !exists || dual || !strings.HasSuffix(path, "opencode.jsonc") {
		t.Errorf("jsonc only: got (%q, %v, %v)", path, exists, dual)
	}
	writeFileT(t, filepath.Join(root, "opencode.json"), "{}", 0o644)
	if _, _, dual := findGlobalConfig(root); !dual {
		t.Error("both files present: want dual conflict")
	}
}

const jsoncFixture = `{
  // oh-my-opencode style comments
  "theme": {
    "primary": "cyan",
    "radius": 8,
  },
  "mcp": [
    {"name": "srv", "enabled": true,},
  ],
  "existing_number": 1.050,
  "autoupdate": true,
}`

func TestLoadGlobalConfigJSONC(t *testing.T) {
	root := t.TempDir()
	path := filepath.Join(root, "opencode.jsonc")
	writeFileT(t, path, jsoncFixture, 0o600)

	cfg, err := loadGlobalConfig(path)
	if err != nil {
		t.Fatalf("loadGlobalConfig: %v", err)
	}
	if !cfg.IsJSONC {
		t.Error("IsJSONC = false, want true")
	}
	if cfg.Mode != 0o600 {
		t.Errorf("mode = %v, want 0600 preserved", cfg.Mode)
	}
	if cfg.HasDefault {
		t.Error("HasDefault = true, want false")
	}
	for _, key := range []string{"theme", "mcp", "existing_number", "autoupdate"} {
		if _, ok := cfg.Fields[key]; !ok {
			t.Errorf("field %q lost", key)
		}
	}
	var theme struct {
		Primary string `json:"primary"`
		Radius  int    `json:"radius"`
	}
	if err := json.Unmarshal(cfg.Fields["theme"], &theme); err != nil || theme.Primary != "cyan" || theme.Radius != 8 {
		t.Errorf("theme field not preserved: %+v err=%v", theme, err)
	}
	// Raw values survive byte-for-byte (whitespace inside is normalized by
	// re-marshaling, but tokens like 1.050 never change).
	dec := json.NewDecoder(bytes.NewReader(cfg.Fields["existing_number"]))
	dec.UseNumber()
	var num json.Number
	if err := dec.Decode(&num); err != nil || num.String() != "1.050" {
		t.Errorf("existing_number = %v err=%v, want 1.050", num, err)
	}
	// The original bytes (comments and all) are kept for the backup.
	if !bytes.Equal(cfg.Raw, []byte(jsoncFixture)) {
		t.Error("Raw does not hold the original file bytes")
	}
}

func TestLoadGlobalConfigAgentsAndLegacyAgentObject(t *testing.T) {
	root := t.TempDir()
	path := filepath.Join(root, "opencode.json")
	writeFileT(t, path, `{
  "agents": {"maestro": {"model": "m"}, "fast": {"model": "f"}},
  "agent": {"ranger": {"model": "r"}}
}`, 0o644)
	cfg, err := loadGlobalConfig(path)
	if err != nil {
		t.Fatalf("loadGlobalConfig: %v", err)
	}
	if !cfg.ConfigAgents["maestro"] || !cfg.ConfigAgents["fast"] || cfg.ConfigAgents["ranger"] {
		t.Errorf("ConfigAgents = %v", cfg.ConfigAgents)
	}
	if !cfg.LegacyConfigAgents["ranger"] {
		t.Errorf("LegacyConfigAgents = %v, want ranger", cfg.LegacyConfigAgents)
	}

	// A non-object "agent" value is legitimate legacy syntax, ignored.
	writeFileT(t, path, `{"agent": "some-model-id"}`, 0o644)
	cfg, err = loadGlobalConfig(path)
	if err != nil {
		t.Fatalf("loadGlobalConfig: %v", err)
	}
	if len(cfg.LegacyConfigAgents) != 0 {
		t.Errorf("LegacyConfigAgents = %v, want empty", cfg.LegacyConfigAgents)
	}

	// A non-object "agents" value refuses the install instead of guessing.
	writeFileT(t, path, `{"agents": ["not-an-object"]}`, 0o644)
	if _, err := loadGlobalConfig(path); err == nil {
		t.Error("non-object agents entry: want refusal")
	}
}

func TestLoadGlobalConfigDefaultAgent(t *testing.T) {
	root := t.TempDir()
	path := filepath.Join(root, "opencode.json")
	writeFileT(t, path, `{"default_agent": "other"}`, 0o644)
	cfg, err := loadGlobalConfig(path)
	if err != nil {
		t.Fatalf("loadGlobalConfig: %v", err)
	}
	if !cfg.HasDefault || cfg.DefaultAgent != "other" || !cfg.DefaultIsString {
		t.Errorf("default_agent not parsed: %+v", cfg)
	}
	writeFileT(t, path, `{"default_agent": {"weird": true}}`, 0o644)
	cfg, err = loadGlobalConfig(path)
	if err != nil {
		t.Fatalf("loadGlobalConfig: %v", err)
	}
	if !cfg.HasDefault || cfg.DefaultIsString {
		t.Errorf("non-string default_agent: HasDefault=%v IsString=%v", cfg.HasDefault, cfg.DefaultIsString)
	}
}

func TestLoadGlobalConfigSanitizedErrors(t *testing.T) {
	root := t.TempDir()
	path := filepath.Join(root, "opencode.json")
	writeFileT(t, path, `{"default_agent": "SECRET-CANARY-42", "oops": `, 0o644)
	_, err := loadGlobalConfig(path)
	if err == nil {
		t.Fatal("invalid JSON: want refusal")
	}
	if strings.Contains(err.Error(), "SECRET-CANARY-42") {
		t.Errorf("error leaks config content: %v", err)
	}
	if !strings.Contains(err.Error(), "not valid JSON") {
		t.Errorf("error is not actionable: %v", err)
	}

	// A whitespace-only file is an empty object, not a refusal.
	writeFileT(t, path, "   \n", 0o644)
	cfg, err := loadGlobalConfig(path)
	if err != nil {
		t.Fatalf("empty config: %v", err)
	}
	if len(cfg.Fields) != 0 {
		t.Errorf("empty config: fields = %v, want none", cfg.Fields)
	}
}

func TestLoadGlobalConfigSymlinkRefused(t *testing.T) {
	dir := t.TempDir()
	real := filepath.Join(dir, "real.json")
	writeFileT(t, real, "{}", 0o644)
	link := filepath.Join(dir, "opencode.json")
	if err := os.Symlink(real, link); err != nil {
		t.Skip("symlinks unavailable")
	}
	_, err := loadGlobalConfig(link)
	if err == nil {
		t.Fatal("config symlink: want refusal")
	}
	if !strings.Contains(err.Error(), "symbolic link") {
		t.Errorf("refusal does not explain the symlink: %v", err)
	}
}

func TestEncodeConfigPreservesUnknownValues(t *testing.T) {
	fields := map[string]json.RawMessage{
		"theme":         json.RawMessage(`{"primary": "cyan", "radius": 8}`),
		"mcp":           json.RawMessage(`[{"name": "srv", "enabled": true}]`),
		"old_num":       json.RawMessage(`1.050`),
		"stale":         json.RawMessage(`"keep me"`),
		"default_agent": json.RawMessage(`"ignored"`),
	}
	data, err := encodeConfig(fields, RoleMaestro)
	if err != nil {
		t.Fatalf("encodeConfig: %v", err)
	}
	var decoded map[string]any
	if err := json.Unmarshal(data, &decoded); err != nil {
		t.Fatalf("encoded config is not valid JSON: %v\n%s", err, data)
	}
	if got := decoded["default_agent"]; got != RoleMaestro {
		t.Errorf("default_agent = %v, want %q", got, RoleMaestro)
	}
	theme, ok := decoded["theme"].(map[string]any)
	if !ok || theme["primary"] != "cyan" || theme["radius"] != float64(8) {
		t.Errorf("theme = %v, want preserved nested object", decoded["theme"])
	}
	mcp, ok := decoded["mcp"].([]any)
	if !ok || len(mcp) != 1 {
		t.Errorf("mcp = %v, want preserved array", decoded["mcp"])
	}
	if got := decoded["stale"]; got != "keep me" {
		t.Errorf("stale = %v, want preserved string", got)
	}
	// The pre-existing default_agent value is REPLACED (user choice:
	// replace with backup), not preserved: nothing of the old value
	// survives anywhere in the encoded config.
	if strings.Contains(string(data), `"ignored"`) {
		t.Error("a pre-existing default_agent value was not replaced")
	}
	if !strings.HasSuffix(string(data), "\n") {
		t.Error("encoded config does not end with a newline")
	}
}

func TestBackupNameDeterministic(t *testing.T) {
	got := backupName("/root/opencode.json", "20261207-120000", 1)
	want := "/root/opencode.json.agentsync.backup.20261207-120000.1"
	if got != want {
		t.Errorf("backupName = %q, want %q", got, want)
	}
	if got := tempName("/root/opencode.json", "20261207-120000", 2); got != "/root/.opencode.json.agentsync-tmp.20261207-120000.2" {
		t.Errorf("tempName = %q", got)
	}
}

func TestOverrideWarnings(t *testing.T) {
	root := t.TempDir()
	if warns := overrideWarnings(root, nil); len(warns) != 0 {
		t.Errorf("clean root: warnings = %v", warns)
	}

	if err := os.MkdirAll(filepath.Join(root, "plugins"), 0o755); err != nil {
		t.Fatal(err)
	}
	cfg := &loadedConfig{Fields: map[string]json.RawMessage{
		"plugin":     json.RawMessage(`{"oh-my-opencode-slim": true}`),
		"managed":    json.RawMessage(`{}`),
		"permission": json.RawMessage(`{"edit": "ask"}`),
	}}
	warns := overrideWarnings(root, cfg)
	for _, want := range []string{"plugins directory", `"plugin"`, "managed", `"permission"`} {
		if !hasString(warns, want) {
			t.Errorf("warnings missing %q: %v", want, warns)
		}
	}
	// The warnings never quote or modify the plugin settings themselves.
	if hasString(warns, "oh-my-opencode-slim") {
		t.Errorf("warnings leak plugin config content: %v", warns)
	}
}

func TestProjectOverrideWarnings(t *testing.T) {
	project := t.TempDir()
	if warns := projectOverrideWarnings(project); len(warns) != 0 {
		t.Errorf("clean project: warnings = %v", warns)
	}

	writeFileT(t, filepath.Join(project, ".opencode", "agents", RoleMaestro+".md"), "---\n---\n", 0o644)
	writeFileT(t, filepath.Join(project, "opencode.json"), `{"agents": {"`+RoleBuilder+`": {"model": "m"}}}`, 0o644)
	writeFileT(t, filepath.Join(project, "opencode.jsonc"), "// c\n{\"agents\": {\""+RoleRanger+`": {},}}`, 0o644)

	warns := projectOverrideWarnings(project)
	for _, want := range []string{RoleMaestro, RoleBuilder, RoleRanger} {
		if !hasString(warns, want) {
			t.Errorf("warnings missing %q: %v", want, warns)
		}
	}

	// An unparsable project config is skipped, never fatal.
	writeFileT(t, filepath.Join(project, "opencode.json"), `{broken`, 0o644)
	warns = projectOverrideWarnings(filepath.Join(project))
	if hasString(warns, RoleBuilder) {
		t.Errorf("broken project config still produced a warning: %v", warns)
	}
	if !hasString(warns, RoleMaestro) {
		t.Errorf("project agent file warning lost: %v", warns)
	}
}
