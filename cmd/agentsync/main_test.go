package main

import (
	"errors"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"

	"agentkit/internal/opencodeinstall"
	"agentkit/internal/orchestraupdate"
	"agentkit/internal/skillselection"
)

type resolverFixture struct {
	explicitKit string
	executable  string
	cwd         string
	want        string
}

func writeResolverFile(t *testing.T, root, rel, content string) {
	t.Helper()
	path := filepath.Join(root, filepath.FromSlash(rel))
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatalf("create directory for %s: %v", rel, err)
	}
	if err := os.WriteFile(path, []byte(content), 0o644); err != nil {
		t.Fatalf("write %s: %v", rel, err)
	}
}

func resolverDir(t *testing.T, path string) {
	t.Helper()
	if err := os.MkdirAll(path, 0o755); err != nil {
		t.Fatalf("create %s: %v", path, err)
	}
}

func fakeExecutable(t *testing.T, root string) string {
	t.Helper()
	path := filepath.Join(root, "bin", "orchestra")
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatalf("create bin directory: %v", err)
	}
	if err := os.WriteFile(path, []byte("fake orchestra executable\n"), 0o755); err != nil {
		t.Fatalf("write fake executable: %v", err)
	}
	return path
}

func packagedKit(t *testing.T, executable string) {
	t.Helper()
	writeResolverFile(t, filepath.Dir(executable), "kit/"+kitMarker, "version: 1\n")
}

func realPath(t *testing.T, path string) string {
	t.Helper()
	real, err := filepath.EvalSymlinks(path)
	if err != nil {
		t.Fatalf("resolve %s: %v", path, err)
	}
	return real
}

func packagedKitWant(t *testing.T, executable string) string {
	t.Helper()
	return filepath.Join(realPath(t, filepath.Dir(executable)), "kit")
}

func TestResolveKitRoot(t *testing.T) {
	tests := []struct {
		name     string
		setup    func(t *testing.T) resolverFixture
		wantErrs []string
	}{
		{
			name: "explicit --kit wins over a packaged kit and a kit-root cwd",
			setup: func(t *testing.T) resolverFixture {
				root := t.TempDir()
				executable := fakeExecutable(t, root)
				packagedKit(t, executable)
				cwd := filepath.Join(root, "cwd-kit")
				writeResolverFile(t, cwd, kitMarker, "version: 1\n")
				explicit := filepath.Join(root, "explicit-kit")
				writeResolverFile(t, explicit, kitMarker, "version: 1\n")
				return resolverFixture{explicitKit: explicit, executable: executable, cwd: cwd, want: explicit}
			},
		},
		{
			name: "explicit --kit to a plain directory is returned without fallback",
			setup: func(t *testing.T) resolverFixture {
				root := t.TempDir()
				explicit := filepath.Join(root, "plain-dir")
				resolverDir(t, explicit)
				cwd := filepath.Join(root, "cwd-kit")
				writeResolverFile(t, cwd, kitMarker, "version: 1\n")
				return resolverFixture{explicitKit: explicit, cwd: cwd, want: explicit}
			},
		},
		{
			name: "explicit --kit must name an existing path",
			setup: func(t *testing.T) resolverFixture {
				root := t.TempDir()
				explicit := filepath.Join(root, "missing")
				return resolverFixture{explicitKit: explicit}
			},
			wantErrs: []string{"is not a directory"},
		},
		{
			name: "explicit --kit cannot point at a regular file",
			setup: func(t *testing.T) resolverFixture {
				root := t.TempDir()
				explicit := filepath.Join(root, "some-file")
				writeResolverFile(t, root, "some-file", "not a directory\n")
				return resolverFixture{explicitKit: explicit}
			},
			wantErrs: []string{"is not a directory"},
		},
		{
			name: "packaged kit beside the executable is used from any cwd",
			setup: func(t *testing.T) resolverFixture {
				root := t.TempDir()
				executable := fakeExecutable(t, root)
				packagedKit(t, executable)
				cwd := filepath.Join(root, "plain-cwd")
				resolverDir(t, cwd)
				return resolverFixture{executable: executable, cwd: cwd, want: packagedKitWant(t, executable)}
			},
		},
		{
			name: "packaged kit wins over a cwd that is itself a kit root",
			setup: func(t *testing.T) resolverFixture {
				root := t.TempDir()
				executable := fakeExecutable(t, root)
				packagedKit(t, executable)
				cwd := filepath.Join(root, "cwd-kit")
				writeResolverFile(t, cwd, kitMarker, "version: 1\n")
				return resolverFixture{executable: executable, cwd: cwd, want: packagedKitWant(t, executable)}
			},
		},
		{
			name: "an executable symlink resolves to the real executable's sibling kit",
			setup: func(t *testing.T) resolverFixture {
				root := t.TempDir()

				realBin := filepath.Join(root, "real-bin")
				resolverDir(t, realBin)
				realExe := filepath.Join(realBin, "orchestra-real")
				if err := os.WriteFile(realExe, []byte("fake real executable\n"), 0o755); err != nil {
					t.Fatalf("write real executable: %v", err)
				}
				packagedKit(t, realExe)

				linkBin := filepath.Join(root, "link-bin")
				resolverDir(t, linkBin)
				link := filepath.Join(linkBin, "orchestra")
				if err := os.Symlink(realExe, link); err != nil {
					t.Fatalf("symlink %s -> %s: %v", link, realExe, err)
				}
				cwd := filepath.Join(root, "plain-cwd")
				resolverDir(t, cwd)
				return resolverFixture{executable: link, cwd: cwd, want: packagedKitWant(t, realExe)}
			},
		},
		{
			name: "cwd kit root is used when no packaged kit exists",
			setup: func(t *testing.T) resolverFixture {
				root := t.TempDir()
				executable := fakeExecutable(t, root)
				cwd := filepath.Join(root, "cwd-kit")
				writeResolverFile(t, cwd, kitMarker, "version: 1\n")
				return resolverFixture{executable: executable, cwd: cwd, want: cwd}
			},
		},
		{
			name: "cwd without a marker is refused with --kit guidance",
			setup: func(t *testing.T) resolverFixture {
				root := t.TempDir()
				executable := fakeExecutable(t, root)
				cwd := filepath.Join(root, "plain-cwd")
				resolverDir(t, cwd)
				return resolverFixture{executable: executable, cwd: cwd}
			},
			wantErrs: []string{"no kit found", "not a kit root", "--kit"},
		},
		{
			name: "unknown cwd is refused with --kit guidance",
			setup: func(t *testing.T) resolverFixture {
				return resolverFixture{}
			},
			wantErrs: []string{"could not be determined", "--kit"},
		},
		{
			name: "an unresolvable executable path falls back to the cwd rule",
			setup: func(t *testing.T) resolverFixture {
				root := t.TempDir()
				executable := filepath.Join(root, "removed-mid-run")
				cwd := filepath.Join(root, "cwd-kit")
				writeResolverFile(t, cwd, kitMarker, "version: 1\n")
				return resolverFixture{executable: executable, cwd: cwd, want: cwd}
			},
		},
		{
			name: "packaged kit missing its marker fails closed even when cwd is a kit root",
			setup: func(t *testing.T) resolverFixture {
				root := t.TempDir()
				executable := fakeExecutable(t, root)
				resolverDir(t, filepath.Join(root, "bin", "kit"))
				cwd := filepath.Join(root, "cwd-kit")
				writeResolverFile(t, cwd, kitMarker, "version: 1\n")
				return resolverFixture{executable: executable, cwd: cwd}
			},
			wantErrs: []string{"packaged kit", "missing its agentsync.yaml marker", "--kit"},
		},
		{
			name: "packaged kit that is a regular file fails closed",
			setup: func(t *testing.T) resolverFixture {
				root := t.TempDir()
				executable := fakeExecutable(t, root)
				writeResolverFile(t, filepath.Dir(executable), "kit", "not a directory\n")
				cwd := filepath.Join(root, "plain-cwd")
				resolverDir(t, cwd)
				return resolverFixture{executable: executable, cwd: cwd}
			},
			wantErrs: []string{"packaged kit", "exists but is not a directory", "--kit"},
		},
		{
			name: "packaged kit that is a symlink fails closed",
			setup: func(t *testing.T) resolverFixture {
				root := t.TempDir()
				executable := fakeExecutable(t, root)
				realKit := filepath.Join(root, "real-kit")
				writeResolverFile(t, realKit, kitMarker, "version: 1\n")
				link := filepath.Join(root, "bin", "kit")
				if err := os.Symlink(realKit, link); err != nil {
					t.Fatalf("symlink %s -> %s: %v", link, realKit, err)
				}
				cwd := filepath.Join(root, "plain-cwd")
				resolverDir(t, cwd)
				return resolverFixture{executable: executable, cwd: cwd}
			},
			wantErrs: []string{"packaged kit", "symbolic link", "--kit"},
		},
		{
			name: "packaged kit marker that is a directory fails closed",
			setup: func(t *testing.T) resolverFixture {
				root := t.TempDir()
				executable := fakeExecutable(t, root)
				resolverDir(t, filepath.Join(root, "bin", "kit", kitMarker))
				cwd := filepath.Join(root, "plain-cwd")
				resolverDir(t, cwd)
				return resolverFixture{executable: executable, cwd: cwd}
			},
			wantErrs: []string{"packaged kit", "not a regular file", "--kit"},
		},
		{
			name: "packaged kit marker that is a symlink fails closed",
			setup: func(t *testing.T) resolverFixture {
				root := t.TempDir()
				executable := fakeExecutable(t, root)
				resolverDir(t, filepath.Join(root, "bin", "kit"))
				realMarker := filepath.Join(root, "real-agentsync.yaml")
				if err := os.WriteFile(realMarker, []byte("version: 1\n"), 0o644); err != nil {
					t.Fatalf("write real marker: %v", err)
				}
				link := filepath.Join(root, "bin", "kit", kitMarker)
				if err := os.Symlink(realMarker, link); err != nil {
					t.Fatalf("symlink %s -> %s: %v", link, realMarker, err)
				}
				cwd := filepath.Join(root, "plain-cwd")
				resolverDir(t, cwd)
				return resolverFixture{executable: executable, cwd: cwd}
			},
			wantErrs: []string{"packaged kit", "not a regular file", "--kit"},
		},
		{
			name: "cwd marker that is not a regular file is refused",
			setup: func(t *testing.T) resolverFixture {
				root := t.TempDir()
				cwd := filepath.Join(root, "cwd")
				resolverDir(t, filepath.Join(cwd, kitMarker))
				return resolverFixture{cwd: cwd}
			},
			wantErrs: []string{"not a regular file", "--kit"},
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			fixture := tt.setup(t)
			got, err := resolveKitRoot(fixture.explicitKit, fixture.executable, fixture.cwd)
			if len(tt.wantErrs) > 0 {
				if err == nil {
					t.Fatalf("resolveKitRoot(%q, %q, %q) = %q, want an error containing %q", fixture.explicitKit, fixture.executable, fixture.cwd, got, strings.Join(tt.wantErrs, " / "))
				}
				for _, want := range tt.wantErrs {
					if !strings.Contains(err.Error(), want) {
						t.Fatalf("resolveKitRoot(%q, %q, %q) error = %q, want containing %q", fixture.explicitKit, fixture.executable, fixture.cwd, err.Error(), want)
					}
				}
				return
			}
			if err != nil {
				t.Fatalf("resolveKitRoot(%q, %q, %q) unexpected error: %v", fixture.explicitKit, fixture.executable, fixture.cwd, err)
			}
			if got != fixture.want {
				t.Fatalf("resolveKitRoot(%q, %q, %q) = %q, want %q", fixture.explicitKit, fixture.executable, fixture.cwd, got, fixture.want)
			}
		})
	}
}

func TestPromptModelChoicesEmptyPromptsNothing(t *testing.T) {
	choices, err := promptModelChoices(nil)
	if err != nil {
		t.Fatalf("promptModelChoices(nil) = %v, want no error and no terminal requirement", err)
	}
	if len(choices) != 0 {
		t.Errorf("choices = %v, want empty", choices)
	}
}

func TestInstallModelsWithNoNewAgentsPromptsNothing(t *testing.T) {
	preserved := map[string]string{}
	for _, id := range opencodeinstall.FixedRoleIDs() {
		preserved[id] = "provider/m-" + id
	}
	models, err := installModels(&opencodeinstall.InstalledModels{Preserved: preserved})
	if err != nil {
		t.Fatalf("installModels over a fully installed tree: %v", err)
	}
	if len(models) != 0 {
		t.Errorf("models = %v, want empty (existing agents are never prompted)", models)
	}
}

func TestInstallModelsWithMissingAgentsPromptsThem(t *testing.T) {
	models, err := installModels(&opencodeinstall.InstalledModels{
		Preserved: map[string]string{opencodeinstall.RoleMaestro: "provider/m-maestro"},
		Missing:   []string{opencodeinstall.RoleScout},
	})
	if err == nil {
		t.Fatalf("installModels with a missing agent: want a fail-closed error in a non-interactive context, got choices %v", models)
	}
}

func TestRunUpdateRejectsUnexpectedArgument(t *testing.T) {
	if code := runUpdate([]string{"unexpected"}); code != 2 {
		t.Fatalf("runUpdate code = %d, want 2", code)
	}
}

func TestCommandArgs(t *testing.T) {
	tests := []struct {
		name string
		args []string
		want []string
	}{
		{
			name: "bare orchestra maps to the interactive alias",
			args: nil,
			want: []string{"interactive"},
		},
		{
			name: "an explicitly empty argument list maps the same way",
			args: []string{},
			want: []string{"interactive"},
		},
		{
			name: "the explicit interactive alias passes through",
			args: []string{"interactive"},
			want: []string{"interactive"},
		},
		{
			name: "the alias with an unexpected argument passes through for its own exit 2",
			args: []string{"interactive", "unexpected"},
			want: []string{"interactive", "unexpected"},
		},
		{
			name: "--help passes through unchanged",
			args: []string{"--help"},
			want: []string{"--help"},
		},
		{
			name: "-h passes through unchanged",
			args: []string{"-h"},
			want: []string{"-h"},
		},
		{
			name: "help passes through unchanged",
			args: []string{"help"},
			want: []string{"help"},
		},
		{
			name: "an unknown command passes through unchanged",
			args: []string{"bogus"},
			want: []string{"bogus"},
		},
		{
			name: "version and its extra-argument refusal pass through unchanged",
			args: []string{"version", "extra"},
			want: []string{"version", "extra"},
		},
		{
			name: "validate with --kit passes through unchanged",
			args: []string{"validate", "--kit", "kit-checkout"},
			want: []string{"validate", "--kit", "kit-checkout"},
		},
		{
			name: "install opencode with flags passes through unchanged",
			args: []string{"install", "opencode", "--global", "--dry-run"},
			want: []string{"install", "opencode", "--global", "--dry-run"},
		},
		{
			name: "install claude with flags passes through unchanged",
			args: []string{"install", "claude", "--global", "--dry-run"},
			want: []string{"install", "claude", "--global", "--dry-run"},
		},
		{
			name: "models opencode with flags passes through unchanged",
			args: []string{"models", "opencode", "--global"},
			want: []string{"models", "opencode", "--global"},
		},
		{
			name: "plugin install with flags passes through unchanged",
			args: []string{"plugin", "install", "opencode-subagent-sidebar", "--global", "--dry-run"},
			want: []string{"plugin", "install", "opencode-subagent-sidebar", "--global", "--dry-run"},
		},
		{
			name: "uninstall with flags passes through unchanged",
			args: []string{"uninstall", "cli", "--dry-run"},
			want: []string{"uninstall", "cli", "--dry-run"},
		},
		{
			name: "update passes through unchanged",
			args: []string{"update"},
			want: []string{"update"},
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if got := commandArgs(tt.args); !reflect.DeepEqual(got, tt.want) {
				t.Fatalf("commandArgs(%v) = %v, want %v", tt.args, got, tt.want)
			}
		})
	}
}

func TestParseSkillsFlagResolvesTheGrammar(t *testing.T) {

	sel, reason := parseSkillsFlag("", false)
	if sel != nil || reason != "" {
		t.Fatalf("omitted --skills = (%v, %q), want (nil, \"\")", sel, reason)
	}

	// An explicitly empty value is a usage error, never a silent
	// omission: the flag's default is "" too, so only the given bit
	// tells the two apart.
	sel, reason = parseSkillsFlag("", true)
	if sel != nil || reason == "" {
		t.Fatalf("explicitly empty --skills = (%v, %q), want (nil, a usage error)", sel, reason)
	}

	// "none": the mandatory skill alone.
	sel, reason = parseSkillsFlag("none", true)
	if reason != "" {
		t.Fatalf("none: unexpected reason %q", reason)
	}
	if sel == nil || sel.Len() != 1 || !sel.Has(skillselection.Mandatory) {
		t.Fatalf("none = %v, want the mandatory %s alone", sel, skillselection.Mandatory)
	}

	// "all": every starter skill.
	sel, reason = parseSkillsFlag("all", true)
	if reason != "" {
		t.Fatalf("all: unexpected reason %q", reason)
	}
	if sel.Len() != len(skillselection.IDs) {
		t.Errorf("all selects %d skills, want all %d", sel.Len(), len(skillselection.IDs))
	}

	sel, reason = parseSkillsFlag("web-research,docs-research,papers-research , go ,commit-pr", true)
	if reason != "" {
		t.Fatalf("list: unexpected reason %q", reason)
	}
	want := []string{
		skillselection.Mandatory,
		"commit-pr",
		"go",
		"web-research",
		"docs-research",
		"papers-research",
	}
	if sel.Len() != len(want) {
		t.Fatalf("the list selected %d skills (%s), want %d", sel.Len(), sel, len(want))
	}
	for _, id := range want {
		if !sel.Has(id) {
			t.Errorf("the selection is missing %s: %s", id, sel)
		}
	}

	sel, reason = parseSkillsFlag("context-task", true)
	if reason != "" || sel == nil || sel.Len() != 1 || !sel.Has(skillselection.Mandatory) {
		t.Fatalf("context-task = (%v, %q), want the mandatory skill alone", sel, reason)
	}
}

// TestParseSkillsFlagRefusesBadValues pins the usage-error half of the
// glue: the group key "research", an unknown id, a case-mismatched
// keyword, a half research group, an empty element between commas, and
// a repeated id are all reasons with NO selection, so the command
// exits 2 before any run resolves anything.
func TestParseSkillsFlagRefusesBadValues(t *testing.T) {
	values := []string{
		"research",
		"bogus",
		"ALL",
		"web-research",
		"papers-research",
		"go,,react",
		"context-task,context-task",
		" , ",
	}
	for _, value := range values {
		sel, reason := parseSkillsFlag(value, true)
		if sel != nil {
			t.Errorf("parseSkillsFlag(%q) = %v, want no selection", value, sel)
		}
		if reason == "" {
			t.Errorf("parseSkillsFlag(%q) gave no reason, want a usage error", value)
		}
	}
}

func TestRunInstallExplicitEmptySkillsIsAUsageError(t *testing.T) {
	for _, args := range [][]string{
		{"opencode", "--global", "--skills="},
		{"claude", "--global", "--skills="},
	} {
		t.Run(args[0], func(t *testing.T) {
			if code := runInstall(args); code != 2 {
				t.Fatalf("runInstall(%v) = %d, want 2 (an explicitly empty --skills value is a usage error)", args, code)
			}
		})
	}
}

// ---- update: flag grammar, phase lines, and result/error rendering --

func TestUpdateFlagsGrammar(t *testing.T) {
	verbose, err := updateFlags(nil)
	if err != nil || verbose {
		t.Fatalf("updateFlags(nil) = (%v, %v), want (false, nil)", verbose, err)
	}
	for _, args := range [][]string{{"--verbose"}, {"--verbose=true"}} {
		verbose, err = updateFlags(args)
		if err != nil || !verbose {
			t.Fatalf("updateFlags(%v) = (%v, %v), want (true, nil)", args, verbose, err)
		}
	}
	_, err = updateFlags([]string{"unexpected"})
	if err == nil || !strings.Contains(err.Error(), `unexpected argument "unexpected"`) {
		t.Fatalf("updateFlags(positional) error = %v, want the unexpected-argument usage error", err)
	}
}

func TestUpdateVerbosePhaseLines(t *testing.T) {
	for _, tt := range []struct {
		phase orchestraupdate.Phase
		want  string
	}{
		{orchestraupdate.PhaseDownloading, "downloading the release bundle...\n"},
		{orchestraupdate.PhaseInstalling, "installing the update...\n"},
		{orchestraupdate.PhaseChecking, ""},
		{orchestraupdate.Phase(99), ""},
	} {
		if got := updateVerbosePhaseLine(tt.phase); got != tt.want {
			t.Errorf("updateVerbosePhaseLine(%d) = %q, want %q", int(tt.phase), got, tt.want)
		}
	}
}

// updateResultFixture is a link-swap success: the richest shape the
// quiet default has to keep short — a swapped link, a kept previous
// bundle, a leftover-staging notice, and a missing PATH entry.
func updateResultFixture() *orchestraupdate.Result {
	return &orchestraupdate.Result{
		Tag:          "v1.2.3",
		BundleDir:    "/home/example/opt/orchestra-v1.2.3-darwin-arm64",
		LinkPath:     "/home/example/.local/bin/orchestra",
		LinkTarget:   "/home/example/opt/orchestra-v1.2.3-darwin-arm64/orchestra",
		LinkSwapped:  true,
		OldBundleDir: "/home/example/opt/orchestra-v1.1.0-darwin-arm64",
		PathMissing:  true,
		Notices: []string{
			orchestraupdate.RetentionNoticePrefix + "/home/example/opt/orchestra-v1.1.0-darwin-arm64 was kept — this updater never deletes a prior version (race-free deletion cannot be guaranteed with Go's standard-library APIs) and does not verify old bundle contents, so it offers no deletion command for it: once you have confirmed the new version runs via /home/example/.local/bin/orchestra, inspect the old directory yourself and remove it yourself if you no longer want it",
			"could not fully clean up this run's staging directory /home/example/opt/.orchestra-update-123: it was left in place; inspect it and remove it yourself",
		},
	}
}

// TestUpdateQuietTextShortSummaryKeepsActionNotes pins the quiet
// contract: one short summary line, the kept-bundle warning in its
// short actionable form, any other notice, and the PATH export line —
// while the installed path, the link detail, and the full retention
// notice stay verbose-only.
func TestUpdateQuietTextShortSummaryKeepsActionNotes(t *testing.T) {
	got := updateQuietText(updateResultFixture())
	for _, want := range []string{
		"orchestra v1.2.3 installed\n",
		"note: the previous bundle /home/example/opt/orchestra-v1.1.0-darwin-arm64 was kept — this updater never deletes it; once the new version runs, remove the old directory yourself if you no longer want it\n",
		"note: could not fully clean up this run's staging directory",
		`note: /home/example/.local/bin is not on your PATH; add it yourself, for example in your shell profile: export PATH="/home/example/.local/bin:$PATH"`,
	} {
		if !strings.Contains(got, want) {
			t.Errorf("the quiet summary is missing %q:\n%s", want, got)
		}
	}
	res := updateResultFixture()
	for _, banned := range []string{
		res.BundleDir,        // the new bundle path is verbose-only
		"command link",       // link detail is verbose-only
		"race-free deletion", // the full retention notice is verbose-only
	} {
		if strings.Contains(got, banned) {
			t.Errorf("the quiet summary must not contain %q:\n%s", banned, got)
		}
	}
}

// TestUpdateQuietTextAlreadyUpToDateIsOneLine: the already case names
// the tag and nothing else — the same bundle is both old and current,
// so no retention line, and no paths without --verbose.
func TestUpdateQuietTextAlreadyUpToDateIsOneLine(t *testing.T) {
	res := &orchestraupdate.Result{
		Already:      true,
		Tag:          "v1.2.3",
		BundleDir:    "/home/example/opt/orchestra-v1.2.3-darwin-arm64",
		LinkPath:     "/home/example/.local/bin/orchestra",
		OldBundleDir: "/home/example/opt/orchestra-v1.2.3-darwin-arm64",
	}
	want := "orchestra v1.2.3 is already up to date\n"
	if got := updateQuietText(res); got != want {
		t.Fatalf("quiet already-up-to-date = %q, want exactly %q", got, want)
	}
}

// TestUpdateVerboseTextKeepsEveryDetailLine pins --verbose as the
// conservative surface: every line that existed before the quiet
// default, in full.
func TestUpdateVerboseTextKeepsEveryDetailLine(t *testing.T) {
	got := updateVerboseText(updateResultFixture())
	for _, want := range []string{
		"orchestra v1.2.3 installed at /home/example/opt/orchestra-v1.2.3-darwin-arm64\n",
		"command link switched: /home/example/.local/bin/orchestra -> /home/example/opt/orchestra-v1.2.3-darwin-arm64/orchestra\n",
		"note: the previous bundle /home/example/opt/orchestra-v1.1.0-darwin-arm64 was kept — this updater never deletes a prior version (race-free deletion cannot be guaranteed with Go's standard-library APIs)",
		"note: could not fully clean up this run's staging directory",
		`note: /home/example/.local/bin is not on your PATH; add it yourself, for example in your shell profile: export PATH="/home/example/.local/bin:$PATH"`,
	} {
		if !strings.Contains(got, want) {
			t.Errorf("the verbose rendering is missing %q:\n%s", want, got)
		}
	}
}

// TestUpdateErrorTextKeepsActionableReasons pins the error contract
// shared by the direct command (stderr) and the menu (the UI writer):
// the refusal reasons and kit problems are the actionable part of the
// error and never get shortened away.
func TestUpdateErrorTextKeepsActionableReasons(t *testing.T) {
	got := updateErrorText(&orchestraupdate.RefusedError{Reasons: []string{"reason one", "reason two"}})
	for _, want := range []string{
		"orchestra update: refusing to update: 2 reasons\n",
		"  - reason one\n",
		"  - reason two\n",
	} {
		if !strings.Contains(got, want) {
			t.Errorf("the refused rendering is missing %q:\n%s", want, got)
		}
	}

	got = updateErrorText(&orchestraupdate.KitInvalidError{Problems: []error{errors.New("bad role frontmatter"), errors.New("bad schema")}})
	for _, want := range []string{
		"orchestra update: the kit inside the downloaded bundle is invalid: 2 problems\n",
		"  - bad role frontmatter\n",
		"  - bad schema\n",
	} {
		if !strings.Contains(got, want) {
			t.Errorf("the invalid-kit rendering is missing %q:\n%s", want, got)
		}
	}

	if got := updateErrorText(errors.New("the network is down")); !strings.Contains(got, "orchestra update: the network is down\n") {
		t.Errorf("a plain failure must render its message, got %q", got)
	}
}
