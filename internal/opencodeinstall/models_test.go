package opencodeinstall

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestValidateModelID(t *testing.T) {
	valid := []string{
		"anthropic/claude-sonnet-4-5",
		"openai/gpt-4o",
		"openai/gpt-4o#reasoning",
		"example/claude-haiku-4-5",
		"provider.with.dots/model_name-1.2#v-2",

		"openrouter/mistralai/mistral-small",
		"a/b/c",
		"  anthropic/claude-sonnet-4-5  ",
	}
	for _, id := range valid {
		if err := ValidateModelID(id); err != nil {
			t.Errorf("ValidateModelID(%q) = %v, want accepted", id, err)
		}
	}

	invalid := map[string]string{
		"":                           "model ID is empty",
		"   ":                        "model ID is empty",
		"maestro":                    "must have the form provider/model",
		"/claude":                    "non-empty provider",
		"anthropic/":                 "non-empty model",
		"anthropic/claude#":          "variant after # is empty",
		"a/b#c#d":                    "more than one #variant",
		"anthropic/claude sonnet":    "whitespace",
		"anthropic/claude-4 5":       "whitespace",
		"REPLACE_WITH_INSTALLED":     "placeholder",
		"provider/PLACEHOLDER-model": "placeholder",
		"anthropic/claude$sonnet":    "invalid character",
		"a/b$/c":                     "invalid character",
		"a/b#c$d":                    "invalid character",
	}
	for id, wantReason := range invalid {
		err := ValidateModelID(id)
		if err == nil {
			t.Errorf("ValidateModelID(%q) accepted, want rejection", id)
			continue
		}
		if !strings.Contains(err.Error(), wantReason) {
			t.Errorf("ValidateModelID(%q) = %q, want reason containing %q", id, err, wantReason)
		}
	}

	long := "p/" + strings.Repeat("m", modelIDMaxLen)
	if err := ValidateModelID(long); err == nil {
		t.Error("an overlong model ID was accepted")
	}
}

func TestValidateModelChoicesRequiresEveryAgent(t *testing.T) {
	if reasons := validateModelChoices(nil); len(reasons) != len(fixedRoles) {
		t.Errorf("nil choices: %d reasons, want one per agent (%d)", len(reasons), len(fixedRoles))
	}
	partial := validModels()
	delete(partial, RoleResearcher)
	reasons := validateModelChoices(partial)
	if len(reasons) != 1 || !strings.Contains(reasons[0], RoleResearcher) {
		t.Errorf("partial choices: %v, want exactly the missing researcher", reasons)
	}
	bad := validModels()
	bad[RoleBuilder] = "REPLACE_WITH_MODEL"
	reasons = validateModelChoices(bad)
	if len(reasons) != 1 || !strings.Contains(reasons[0], RoleBuilder) || !strings.Contains(reasons[0], "placeholder") {
		t.Errorf("placeholder choice: %v", reasons)
	}
}

func TestInstallRequiresModelChoicesBeforeWrites(t *testing.T) {
	kit := writeKitFixture(t, t.TempDir(), nil)
	global := t.TempDir()

	_, err := Run(Options{KitRoot: kit, GlobalRoot: global, Models: nil})
	if err == nil {
		t.Fatal("install without model choices: want refusal")
	}
	refused := err.(*RefusedError)
	if len(refused.Reasons) != len(fixedRoles) {
		t.Errorf("refusal reasons = %v, want one per agent", refused.Reasons)
	}
	if !hasString(refused.Reasons, "no default or inherited model") {
		t.Errorf("refusal does not explain the no-default rule: %v", refused.Reasons)
	}
	if got := allPaths(t, global); len(got) != 0 {
		t.Errorf("refused install still wrote: %v", got)
	}

	models := validModels()
	models[RoleDesigner] = "not-a-model-id"
	_, err = Run(Options{KitRoot: kit, GlobalRoot: global, Models: models})
	if err == nil || !hasString(err.(*RefusedError).Reasons, RoleDesigner) {
		t.Errorf("invalid designer model: want refusal naming designer, got %v", err)
	}
	if got := allPaths(t, global); len(got) != 0 {
		t.Errorf("refused install still wrote: %v", got)
	}
}

func fakeOpencode(t *testing.T, scriptBody string) string {
	t.Helper()
	binDir := t.TempDir()
	script := filepath.Join(binDir, "opencode")
	if err := os.WriteFile(script, []byte(scriptBody), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.Chmod(script, 0o755); err != nil {
		t.Fatal(err)
	}
	t.Setenv("PATH", binDir)
	return binDir
}

func TestListModelsParsesDocumentedCommandOutput(t *testing.T) {

	fakeOpencode(t, `#!/bin/sh
echo "ID"
echo "anthropic/claude-sonnet-4-5"
echo "openai/gpt-4o#reasoning"
echo "anthropic/claude-sonnet-4-5"
echo "not-a-model-row"
echo "https://api.example.com/models"
echo "1. openai/gpt-4o-mini"
`)
	models, err := ListModels()
	if err != nil {
		t.Fatalf("ListModels: %v", err)
	}
	if len(models) != 2 {
		t.Fatalf("models = %v, want exactly the two deduped IDs", models)
	}
	if models[0].ID != "anthropic/claude-sonnet-4-5" || models[1].ID != "openai/gpt-4o#reasoning" {
		t.Errorf("models = %v, want first-seen order", models)
	}
}

func TestListModelsFailsClosed(t *testing.T) {

	fakeOpencode(t, "#!/bin/sh\nexit 3\n")
	if _, err := ListModels(); err == nil {
		t.Error("failing `opencode models`: want fail-closed error")
	}

	fakeOpencode(t, "#!/bin/sh\necho 'no models here'\n")
	_, err := ListModels()
	if err == nil {
		t.Fatal("unparseable output: want fail-closed error")
	}
	if !strings.Contains(err.Error(), "no recognizable model IDs") {
		t.Errorf("error is not actionable: %v", err)
	}

	t.Setenv("PATH", t.TempDir())
	if _, err := ListModels(); err == nil {
		t.Error("missing opencode binary: want fail-closed error")
	}
}

func TestExtractModelIDsCautious(t *testing.T) {

	in := "junk 1.5 text anthropic/claude-4-5 x/y#z repeated\n" +
		"anthropic/claude-4-5\n" +
		"x/y#z\n" +
		"https://api.example.com/models\n" +
		"1. x/y#z\n" +
		"  anthropic/claude-4-5  \n"
	models := extractModelIDs(in)
	if len(models) != 2 || models[0].ID != "anthropic/claude-4-5" || models[1].ID != "x/y#z" {
		t.Fatalf("extractModelIDs = %v, want the two deduped IDs in first-seen order", models)
	}

	if got := extractModelIDs("provider/sub/model-name"); len(got) != 1 || got[0].ID != "provider/sub/model-name" {
		t.Errorf("extractModelIDs rejected a subpath model: %v", got)
	}

	if got := extractModelIDs("p/PLACEHOLDER-m"); len(got) != 0 {
		t.Errorf("extractModelIDs accepted a placeholder token: %v", got)
	}
}
