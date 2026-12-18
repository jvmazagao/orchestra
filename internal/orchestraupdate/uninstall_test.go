package orchestraupdate

import (
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

// Unit tests for the CLI command-link uninstall: the read-only
// recognition (no link, managed link, foreign link, damaged bundle,
// other platform), the two-phase apply with its sidecar, the
// preflight zero-write aborts, and the preserved-bundle report.
//
// Every home is a real-path temporary directory (macOS temporary
// roots sit behind the /var symlink the chain check rightly
// refuses), every bundle is the package fixture, and the platform is
// pinned to the darwin/arm64 shape installFakeBundle writes.

// linkFixtureTime is the fixed clock for deterministic backup names.
var linkFixtureTime = time.Date(2026, 12, 17, 9, 30, 0, 0, time.UTC)

// linkFixtureStamp is the backup-name stamp linkFixtureTime formats
// to.
const linkFixtureStamp = "20261217-093000"

// linkOpts builds options over home with the fixture clock and the
// fixture platform.
func linkOpts(home string) LinkUninstallOptions {
	return LinkUninstallOptions{
		Home:   home,
		Goos:   "darwin",
		Goarch: "arm64",
		Now:    func() time.Time { return linkFixtureTime },
	}
}

// wantBackupDir is the unique backup directory a clean apply with
// the fixture clock must create.
func wantBackupDir(home string) string {
	return filepath.Join(home, filepath.Join(cliBackupParts...), linkFixtureStamp+".1")
}

// linkFor returns the command link path under home.
func linkFor(home string) string {
	return filepath.Join(home, ".local", "bin", binaryName)
}

// refusalText flattens an error for the phrase assertions below: a
// safety refusal contributes every reason it carries — the shared
// Error() is deliberately just the count summary, and the CLI prints
// the reasons themselves, one per line — and any other error keeps
// its own full text.
func refusalText(err error) string {
	var refused *RefusedError
	if errors.As(err, &refused) {
		return strings.Join(refused.Reasons, "\n")
	}
	return err.Error()
}

func TestPrepareLinkUninstallRequiresRealHome(t *testing.T) {
	if _, err := PrepareLinkUninstall(LinkUninstallOptions{Goos: "darwin", Goarch: "arm64"}); err == nil {
		t.Error("an unset home must be refused")
	}
	if _, err := PrepareLinkUninstall(LinkUninstallOptions{Home: "relative/home", Goos: "darwin", Goarch: "arm64"}); err == nil {
		t.Error("a relative home must be refused")
	}

	// A home behind a symlink is never read or written through.
	base := realTemp(t)
	home := filepath.Join(base, "real-home")
	if err := os.MkdirAll(home, 0o755); err != nil {
		t.Fatal(err)
	}
	linkHome := filepath.Join(base, "home-link")
	if err := os.Symlink(home, linkHome); err != nil {
		t.Fatal(err)
	}
	_, err := PrepareLinkUninstall(linkOpts(linkHome))
	if err == nil || !strings.Contains(err.Error(), "symbolic link") {
		t.Errorf("a symlinked home must be refused by the chain check: %v", err)
	}
}

func TestPrepareLinkUninstallNoLinkIsNoop(t *testing.T) {
	home := realTemp(t)
	if err := os.MkdirAll(filepath.Join(home, ".local", "bin"), 0o755); err != nil {
		t.Fatal(err)
	}
	plan, err := PrepareLinkUninstall(linkOpts(home))
	if err != nil {
		t.Fatalf("no link is a clean no-op: %v", err)
	}
	if !plan.Noop() {
		t.Errorf("want a no-op plan, got %+v", plan)
	}
	if !strings.Contains(plan.Describe(), "no orchestra command link exists") {
		t.Errorf("Describe must say there is nothing to uninstall:\n%s", plan.Describe())
	}
}

func TestPrepareLinkUninstallRecognizesManagedLink(t *testing.T) {
	home := realTemp(t)
	bundleA := installFakeBundle(t, home, "v1.2.3", true)
	installFakeBundle(t, home, "v2.0.0", false)

	plan, err := PrepareLinkUninstall(linkOpts(home))
	if err != nil {
		t.Fatalf("a recognized managed link plans: %v", err)
	}
	if plan.Noop() {
		t.Fatal("a present link must not be a no-op")
	}
	if plan.LinkPath != linkFor(home) {
		t.Errorf("LinkPath = %s, want %s", plan.LinkPath, linkFor(home))
	}
	if plan.LinkTarget != filepath.Join(bundleA, binaryName) {
		t.Errorf("LinkTarget = %s, want %s", plan.LinkTarget, filepath.Join(bundleA, binaryName))
	}
	if plan.BundleDir != bundleA || plan.Tag != "v1.2.3" {
		t.Errorf("BundleDir/Tag = %s/%s, want %s/v1.2.3", plan.BundleDir, plan.Tag, bundleA)
	}
	if len(plan.PreservedBundles) != 2 {
		t.Errorf("both managed bundles must be reported preserved, got %v", plan.PreservedBundles)
	}
	desc := plan.Describe()
	if !strings.Contains(desc, "no disk is reclaimed") || !strings.Contains(desc, bundleA) {
		t.Errorf("Describe must report the preserved bundles:\n%s", desc)
	}
}

func TestPrepareLinkUninstallRefusesNonLinkState(t *testing.T) {
	// A regular file standing where the link belongs is refused
	// untouched.
	home := realTemp(t)
	if err := os.MkdirAll(filepath.Join(home, ".local", "bin"), 0o755); err != nil {
		t.Fatal(err)
	}
	writeFileRel(t, home, ".local/bin/"+binaryName, "a user's own script\n")
	_, err := PrepareLinkUninstall(linkOpts(home))
	if _, ok := isRefused(err); !ok || !strings.Contains(refusalText(err), "not a symbolic link") {
		t.Errorf("a regular file at the link path must be refused as a non-link: %v", err)
	}

	// A symlink this kit never wrote is refused untouched.
	home = realTemp(t)
	if err := os.MkdirAll(filepath.Join(home, ".local", "bin"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink("/usr/local/bin/orchestra", linkFor(home)); err != nil {
		t.Fatal(err)
	}
	_, err = PrepareLinkUninstall(linkOpts(home))
	if _, ok := isRefused(err); !ok || !strings.Contains(refusalText(err), "not a recognized orchestra-managed link") {
		t.Errorf("a foreign symlink must be refused as unrecognized: %v", err)
	}

	// A managed-shape link for ANOTHER platform is not recognized.
	home = realTemp(t)
	installFakeBundle(t, home, "v1.2.3", true)
	opts := linkOpts(home)
	opts.Goos = "linux"
	_, err = PrepareLinkUninstall(opts)
	if _, ok := isRefused(err); !ok || !strings.Contains(refusalText(err), "not a recognized orchestra-managed link") {
		t.Errorf("a link to another platform's bundle must be refused as unrecognized: %v", err)
	}
}

func TestPrepareLinkUninstallRefusesDamagedBundle(t *testing.T) {
	home := realTemp(t)
	installFakeBundle(t, home, "v1.2.3", true)
	// Break the bundle's layout: remove the kit marker.
	if err := os.Remove(filepath.Join(home, "opt", bundleDirName("v1.2.3", "darwin", "arm64"), kitDirName, kitMarkerName)); err != nil {
		t.Fatal(err)
	}
	_, err := PrepareLinkUninstall(linkOpts(home))
	if _, ok := isRefused(err); !ok {
		t.Fatalf("a link over a damaged bundle must be a safety refusal, got %v", err)
	}
	if text := refusalText(err); !strings.Contains(text, "not in a valid state") || !strings.Contains(text, "nothing was touched") {
		t.Errorf("the refusal must name the damage and say nothing was touched: %v", err)
	}
}

func TestApplyLinkUninstallMovesLinkWithSidecar(t *testing.T) {
	home := realTemp(t)
	bundleA := installFakeBundle(t, home, "v1.2.3", true)
	installFakeBundle(t, home, "v2.0.0", false)
	target := filepath.Join(bundleA, binaryName)

	plan, err := PrepareLinkUninstall(linkOpts(home))
	if err != nil {
		t.Fatal(err)
	}
	res, err := ApplyLinkUninstall(linkOpts(home), plan)
	if err != nil {
		t.Fatalf("apply: %v", err)
	}
	if res.BackupDir != wantBackupDir(home) {
		t.Errorf("BackupDir = %s, want %s", res.BackupDir, wantBackupDir(home))
	}

	// The link is gone from ~/.local/bin and survives in the backup,
	// still pointing at the same bundle binary.
	if _, err := os.Lstat(linkFor(home)); !os.IsNotExist(err) {
		t.Errorf("the command link still exists (lstat: %v)", err)
	}
	moved := filepath.Join(wantBackupDir(home), binaryName)
	info, err := os.Lstat(moved)
	if err != nil {
		t.Fatalf("the link is not in the backup: %v", err)
	}
	if info.Mode()&os.ModeSymlink == 0 {
		t.Error("the moved entry lost its symlink nature")
	}
	if got, err := os.Readlink(moved); err != nil || got != target {
		t.Errorf("the moved link's target = %q (err=%v), want %q", got, err, target)
	}

	// The sidecar records the original link path, its target, and the
	// time.
	raw, err := os.ReadFile(filepath.Join(wantBackupDir(home), linkSidecarName))
	if err != nil {
		t.Fatalf("the backup record is missing: %v", err)
	}
	var sidecar struct {
		Schema int    `json:"schema"`
		Kind   string `json:"kind"`
		Time   string `json:"time"`
		Link   string `json:"link"`
		Target string `json:"target"`
		Tag    string `json:"tag"`
	}
	if err := json.Unmarshal(raw, &sidecar); err != nil {
		t.Fatalf("the backup record does not decode: %v", err)
	}
	if sidecar.Kind != "cli-uninstall-backup" || sidecar.Link != linkFor(home) || sidecar.Target != target || sidecar.Tag != "v1.2.3" || sidecar.Time == "" {
		t.Errorf("backup record = %+v", sidecar)
	}

	// The bundles were never touched, and the result reports both.
	if len(res.PreservedBundles) != 2 {
		t.Errorf("both bundles must be reported preserved, got %v", res.PreservedBundles)
	}
	for _, dir := range res.PreservedBundles {
		if info, err := os.Lstat(filepath.Join(dir, binaryName)); err != nil || !info.Mode().IsRegular() {
			t.Errorf("the preserved bundle %s was touched: %v", dir, err)
		}
	}
	desc := res.Describe()
	if !strings.Contains(desc, "no disk was reclaimed") || !strings.Contains(desc, bundleA) {
		t.Errorf("Describe must report the preserved bundles:\n%s", desc)
	}
}

func TestApplyLinkUninstallNoopNeverWrites(t *testing.T) {
	home := realTemp(t)
	if err := os.MkdirAll(filepath.Join(home, ".local", "bin"), 0o755); err != nil {
		t.Fatal(err)
	}
	plan, err := PrepareLinkUninstall(linkOpts(home))
	if err != nil {
		t.Fatal(err)
	}
	res, err := ApplyLinkUninstall(linkOpts(home), plan)
	if err != nil {
		t.Fatalf("a no-op apply must succeed: %v", err)
	}
	if res.BackupDir != "" {
		t.Errorf("a no-op apply reported a backup directory: %+v", res)
	}
	if _, err := os.Lstat(filepath.Join(home, ".local", "share")); !os.IsNotExist(err) {
		t.Errorf("a no-op apply created the share tree (lstat: %v)", err)
	}

	// A link appearing since planning is reported, not ignored.
	installFakeBundle(t, home, "v1.2.3", true)
	if _, err := ApplyLinkUninstall(linkOpts(home), plan); err == nil || !strings.Contains(err.Error(), "appeared") {
		t.Errorf("a link that appeared since planning must abort: %v", err)
	}
}

func TestApplyLinkUninstallPreflightChangesAbortZeroWrites(t *testing.T) {
	// The link is swapped to another managed bundle between planning
	// and execution.
	home := realTemp(t)
	bundleA := installFakeBundle(t, home, "v1.2.3", false)
	bundleB := installFakeBundle(t, home, "v2.0.0", false)
	linkDir := filepath.Join(home, ".local", "bin")
	if err := os.MkdirAll(linkDir, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(filepath.Join(bundleA, binaryName), linkFor(home)); err != nil {
		t.Fatal(err)
	}
	plan, err := PrepareLinkUninstall(linkOpts(home))
	if err != nil {
		t.Fatal(err)
	}
	if err := os.Remove(linkFor(home)); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(filepath.Join(bundleB, binaryName), linkFor(home)); err != nil {
		t.Fatal(err)
	}
	if _, err := ApplyLinkUninstall(linkOpts(home), plan); err == nil || !strings.Contains(err.Error(), "no longer points at the planned managed bundle") {
		t.Errorf("a swapped link must abort the apply: %v", err)
	}
	if got, err := os.Readlink(linkFor(home)); err != nil || got != filepath.Join(bundleB, binaryName) {
		t.Errorf("the swapped link was touched: got=%q err=%v", got, err)
	}
	if _, err := os.Lstat(filepath.Join(home, ".local", "share")); !os.IsNotExist(err) {
		t.Errorf("the aborted apply wrote the share tree (lstat: %v)", err)
	}

	// The link vanishing entirely aborts the same way.
	home = realTemp(t)
	installFakeBundle(t, home, "v1.2.3", true)
	plan, err = PrepareLinkUninstall(linkOpts(home))
	if err != nil {
		t.Fatal(err)
	}
	if err := os.Remove(linkFor(home)); err != nil {
		t.Fatal(err)
	}
	if _, err := ApplyLinkUninstall(linkOpts(home), plan); err == nil || !strings.Contains(err.Error(), "disappeared since the plan was made") {
		t.Errorf("a vanished link must abort the apply: %v", err)
	}

	// A regular file standing where the link was aborts untouched.
	home = realTemp(t)
	installFakeBundle(t, home, "v1.2.3", true)
	plan, err = PrepareLinkUninstall(linkOpts(home))
	if err != nil {
		t.Fatal(err)
	}
	if err := os.Remove(linkFor(home)); err != nil {
		t.Fatal(err)
	}
	writeFileRel(t, home, ".local/bin/"+binaryName, "user's own file\n")
	_, err = ApplyLinkUninstall(linkOpts(home), plan)
	if _, ok := isRefused(err); !ok || !strings.Contains(refusalText(err), "not a symbolic link") {
		t.Errorf("a regular-file swap must abort the apply as a non-link refusal: %v", err)
	}
	if data, err := os.ReadFile(linkFor(home)); err != nil || string(data) != "user's own file\n" {
		t.Errorf("the user's file was touched: err=%v", err)
	}
}

func TestApplyLinkUninstallReserveFailureLeavesLink(t *testing.T) {
	home := realTemp(t)
	installFakeBundle(t, home, "v1.2.3", true)
	plan, err := PrepareLinkUninstall(linkOpts(home))
	if err != nil {
		t.Fatal(err)
	}
	// Pre-create the whole backup chain and make it read-only: the
	// exclusive reserve fails, and the run must leave the link alone.
	backupBase := filepath.Join(home, filepath.Join(cliBackupParts...))
	if err := os.MkdirAll(backupBase, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.Chmod(backupBase, 0o555); err != nil {
		t.Fatal(err)
	}
	defer func() { _ = os.Chmod(backupBase, 0o755) }()

	if _, err := ApplyLinkUninstall(linkOpts(home), plan); err == nil || !strings.Contains(err.Error(), "creating the backup directory") {
		t.Errorf("the blocked reserve must fail the apply: %v", err)
	}
	if info, err := os.Lstat(linkFor(home)); err != nil || info.Mode()&os.ModeSymlink == 0 {
		t.Errorf("the command link was touched by the failed apply: err=%v", err)
	}
}

func TestApplyLinkUninstallRejectsForeignPlan(t *testing.T) {
	home := realTemp(t)
	installFakeBundle(t, home, "v1.2.3", true)
	plan, err := PrepareLinkUninstall(linkOpts(home))
	if err != nil {
		t.Fatal(err)
	}
	if _, err := ApplyLinkUninstall(LinkUninstallOptions{}, plan); err == nil {
		t.Error("options without a home must be refused")
	}
	other := realTemp(t)
	if _, err := ApplyLinkUninstall(linkOpts(other), plan); err == nil {
		t.Error("a plan for another home must be refused")
	}
	if _, err := ApplyLinkUninstall(linkOpts(home), nil); err == nil {
		t.Error("a nil plan must be refused")
	}
}

func TestApplyLinkUninstallBackupDirCollisionBumpsAttempt(t *testing.T) {
	home := realTemp(t)
	installFakeBundle(t, home, "v1.2.3", true)
	plan, err := PrepareLinkUninstall(linkOpts(home))
	if err != nil {
		t.Fatal(err)
	}
	// A same-second rerun is ordinary: the first attempt's name is
	// taken by a real directory, and the run takes the next one.
	if err := os.MkdirAll(wantBackupDir(home), 0o755); err != nil {
		t.Fatal(err)
	}
	res, err := ApplyLinkUninstall(linkOpts(home), plan)
	if err != nil {
		t.Fatalf("apply with a colliding backup name: %v", err)
	}
	if want := filepath.Join(home, filepath.Join(cliBackupParts...), linkFixtureStamp+".2"); res.BackupDir != want {
		t.Errorf("BackupDir = %s, want %s", res.BackupDir, want)
	}
}
