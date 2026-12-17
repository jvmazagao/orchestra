package orchestraupdate

// Managed-layout tests: the root-down ancestor walk, one-level-at-a-time
// directory creation, command-link recognition, reserve-then-populate
// publication, and the atomic link swap. Every failure path asserts
// that the old link or the pre-existing state is preserved untouched.

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestCheckRealDirChain(t *testing.T) {
	t.Run("real chain passes", func(t *testing.T) {
		root := realTemp(t)
		nested := filepath.Join(root, "a", "b", "c")
		if err := os.MkdirAll(nested, 0o755); err != nil {
			t.Fatalf("mkdir: %v", err)
		}
		if err := checkRealDirChain(nested); err != nil {
			t.Fatalf("checkRealDirChain: %v", err)
		}
		// Missing components below a real chain are allowed.
		if err := checkRealDirChain(filepath.Join(nested, "not", "yet")); err != nil {
			t.Fatalf("checkRealDirChain with missing components: %v", err)
		}
	})
	t.Run("relative path is refused", func(t *testing.T) {
		if err := checkRealDirChain("relative/path"); err == nil || !strings.Contains(err.Error(), "not absolute") {
			t.Fatalf("checkRealDirChain error = %v, want not-absolute refusal", err)
		}
	})
	t.Run("symlinked component is refused by name", func(t *testing.T) {
		root := realTemp(t)
		real := filepath.Join(root, "real")
		if err := os.MkdirAll(real, 0o755); err != nil {
			t.Fatalf("mkdir real: %v", err)
		}
		if err := os.Symlink(real, filepath.Join(root, "link")); err != nil {
			t.Fatalf("symlink: %v", err)
		}
		err := checkRealDirChain(filepath.Join(root, "link", "target"))
		if err == nil || !strings.Contains(err.Error(), filepath.Join(root, "link")) || !strings.Contains(err.Error(), "symbolic link") {
			t.Fatalf("checkRealDirChain error = %v, want symlink refusal naming %s", err, filepath.Join(root, "link"))
		}
	})
	t.Run("non-directory component is refused", func(t *testing.T) {
		root := realTemp(t)
		file := filepath.Join(root, "plain")
		if err := os.WriteFile(file, []byte("x"), 0o644); err != nil {
			t.Fatalf("write file: %v", err)
		}
		err := checkRealDirChain(filepath.Join(file, "below"))
		if err == nil || !strings.Contains(err.Error(), "not a directory") {
			t.Fatalf("checkRealDirChain error = %v, want not-a-directory refusal", err)
		}
	})
}

func TestEnsureDirComponents(t *testing.T) {
	t.Run("creates missing components one level at a time", func(t *testing.T) {
		root := realTemp(t)
		target := filepath.Join(root, "x", "y", "z")
		if err := ensureDirComponents(root, target, 0o755); err != nil {
			t.Fatalf("ensureDirComponents: %v", err)
		}
		checkLstat(t, target, lstatShape{dir: true})
	})
	t.Run("existing real components pass", func(t *testing.T) {
		root := realTemp(t)
		target := filepath.Join(root, "x")
		if err := os.Mkdir(target, 0o755); err != nil {
			t.Fatalf("mkdir: %v", err)
		}
		if err := ensureDirComponents(root, filepath.Join(target, "y"), 0o755); err != nil {
			t.Fatalf("ensureDirComponents: %v", err)
		}
	})
	t.Run("symlinked component is refused", func(t *testing.T) {
		root := realTemp(t)
		real := filepath.Join(root, "real")
		if err := os.Mkdir(real, 0o755); err != nil {
			t.Fatalf("mkdir real: %v", err)
		}
		if err := os.Symlink(real, filepath.Join(root, "link")); err != nil {
			t.Fatalf("symlink: %v", err)
		}
		err := ensureDirComponents(root, filepath.Join(root, "link", "y"), 0o755)
		if err == nil || !strings.Contains(err.Error(), "symlinks") {
			t.Fatalf("ensureDirComponents error = %v, want symlink refusal", err)
		}
	})
	t.Run("file in the chain is refused", func(t *testing.T) {
		root := realTemp(t)
		if err := os.WriteFile(filepath.Join(root, "plain"), []byte("x"), 0o644); err != nil {
			t.Fatalf("write: %v", err)
		}
		err := ensureDirComponents(root, filepath.Join(root, "plain", "y"), 0o755)
		if err == nil || !strings.Contains(err.Error(), "not a real directory") {
			t.Fatalf("ensureDirComponents error = %v, want not-a-real-directory refusal", err)
		}
	})
	t.Run("path outside the trusted root is refused", func(t *testing.T) {
		root := realTemp(t)
		err := ensureDirComponents(root, filepath.Join(root, "..", "elsewhere"), 0o755)
		if err == nil || !strings.Contains(err.Error(), "not below") {
			t.Fatalf("ensureDirComponents error = %v, want not-below refusal", err)
		}
	})
}

func TestRecognizeManagedTarget(t *testing.T) {
	root := realTemp(t)
	optDir := filepath.Join(root, "opt")
	if err := os.MkdirAll(optDir, 0o755); err != nil {
		t.Fatalf("mkdir opt: %v", err)
	}
	managed := filepath.Join(optDir, "orchestra-v0.8.0-darwin-arm64", binaryName)
	tests := []struct {
		name   string
		target string
		ok     bool
	}{
		{"managed same-platform target is recognized", managed, true},
		{"relative target is refused", "opt/orchestra-v0.8.0-darwin-arm64/orchestra", false},
		{"different binary name is refused", filepath.Join(optDir, "orchestra-v0.8.0-darwin-arm64", "other"), false},
		{"outside opt is refused", filepath.Join(root, "elsewhere", "orchestra-v0.8.0-darwin-arm64", "orchestra"), false},
		{"nested below opt is refused", filepath.Join(optDir, "sub", "orchestra-v0.8.0-darwin-arm64", "orchestra"), false},
		{"different arch is refused", filepath.Join(optDir, "orchestra-v0.8.0-darwin-amd64", "orchestra"), false},
		{"different os is refused", filepath.Join(optDir, "orchestra-v0.8.0-linux-arm64", "orchestra"), false},
		{"non-v tag is refused", filepath.Join(optDir, "orchestra-0.8.0-darwin-arm64", "orchestra"), false},
		{"opt dir itself is refused", optDir, false},
		{"unclean path is refused", optDir + "/orchestra-v0.8.0-darwin-arm64/./orchestra", false},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			_, _, ok := recognizeManagedTarget(tt.target, optDir, "darwin", "arm64")
			if ok != tt.ok {
				t.Fatalf("recognizeManagedTarget(%q) ok = %v, want %v", tt.target, ok, tt.ok)
			}
		})
	}
}

func TestInspectExistingLink(t *testing.T) {
	t.Run("no link means bootstrap", func(t *testing.T) {
		home := realTemp(t)
		old, err := inspectExistingLink(filepath.Join(home, ".local", "bin", binaryName), filepath.Join(home, "opt"), "darwin", "arm64")
		if err != nil || old != nil {
			t.Fatalf("inspectExistingLink = %v, %v; want nil, nil", old, err)
		}
	})
	t.Run("managed link with valid layout is recognized", func(t *testing.T) {
		home := realTemp(t)
		installFakeBundle(t, home, "v0.8.0", true)
		old, err := inspectExistingLink(filepath.Join(home, ".local", "bin", binaryName), filepath.Join(home, "opt"), "darwin", "arm64")
		if err != nil {
			t.Fatalf("inspectExistingLink: %v", err)
		}
		if old == nil || old.Tag != "v0.8.0" || !old.LayoutValid {
			t.Fatalf("inspectExistingLink = %+v, want recognized v0.8.0 with valid layout", old)
		}
	})
	t.Run("foreign symlink is refused untouched", func(t *testing.T) {
		home := realTemp(t)
		linkDir := filepath.Join(home, ".local", "bin")
		if err := os.MkdirAll(linkDir, 0o755); err != nil {
			t.Fatalf("mkdir: %v", err)
		}
		linkPath := filepath.Join(linkDir, binaryName)
		if err := os.Symlink("/usr/local/bin/orchestra", linkPath); err != nil {
			t.Fatalf("symlink: %v", err)
		}
		_, err := inspectExistingLink(linkPath, filepath.Join(home, "opt"), "darwin", "arm64")
		refused, ok := err.(*RefusedError)
		if !ok || len(refused.Reasons) != 1 || !strings.Contains(refused.Reasons[0], "not a recognized orchestra-managed link") {
			t.Fatalf("inspectExistingLink error = %v, want unrecognized-link RefusedError", err)
		}
	})
	t.Run("regular file at the link is refused", func(t *testing.T) {
		home := realTemp(t)
		linkDir := filepath.Join(home, ".local", "bin")
		if err := os.MkdirAll(linkDir, 0o755); err != nil {
			t.Fatalf("mkdir: %v", err)
		}
		linkPath := filepath.Join(linkDir, binaryName)
		if err := os.WriteFile(linkPath, []byte("x"), 0o755); err != nil {
			t.Fatalf("write: %v", err)
		}
		_, err := inspectExistingLink(linkPath, filepath.Join(home, "opt"), "darwin", "arm64")
		if _, ok := err.(*RefusedError); !ok {
			t.Fatalf("inspectExistingLink error = %v, want RefusedError", err)
		}
	})
	t.Run("managed link to a damaged bundle reports invalid layout", func(t *testing.T) {
		home := realTemp(t)
		dir := installFakeBundle(t, home, "v0.8.0", false)
		if err := os.Remove(filepath.Join(dir, binaryName)); err != nil {
			t.Fatalf("remove binary: %v", err)
		}
		linkDir := filepath.Join(home, ".local", "bin")
		if err := os.MkdirAll(linkDir, 0o755); err != nil {
			t.Fatalf("mkdir: %v", err)
		}
		if err := os.Symlink(filepath.Join(dir, binaryName), filepath.Join(linkDir, binaryName)); err != nil {
			t.Fatalf("symlink: %v", err)
		}
		old, err := inspectExistingLink(filepath.Join(linkDir, binaryName), filepath.Join(home, "opt"), "darwin", "arm64")
		if err != nil {
			t.Fatalf("inspectExistingLink: %v", err)
		}
		if old == nil || old.Tag != "v0.8.0" || old.LayoutValid || old.LayoutReason == "" {
			t.Fatalf("inspectExistingLink = %+v, want recognized v0.8.0 with invalid layout and a reason", old)
		}
	})
}

func TestFirstExecutableOnPathAndHelpers(t *testing.T) {
	t.Run("finds the first executable", func(t *testing.T) {
		root := realTemp(t)
		bin1 := filepath.Join(root, "bin1")
		bin2 := filepath.Join(root, "bin2")
		for _, d := range []string{bin1, bin2} {
			if err := os.Mkdir(d, 0o755); err != nil {
				t.Fatalf("mkdir: %v", err)
			}
		}
		if err := os.WriteFile(filepath.Join(bin1, binaryName), []byte("x"), 0o755); err != nil {
			t.Fatalf("write: %v", err)
		}
		if err := os.WriteFile(filepath.Join(bin2, binaryName), []byte("x"), 0o644); err != nil {
			t.Fatalf("write: %v", err)
		}
		// bin2's copy is not executable, so bin1 wins; an empty entry
		// is skipped.
		path := string(os.PathListSeparator) + bin1 + string(os.PathListSeparator) + bin2
		if got := firstExecutableOnPath(path, binaryName); got != filepath.Join(bin1, binaryName) {
			t.Fatalf("firstExecutableOnPath = %q, want %q", got, filepath.Join(bin1, binaryName))
		}
	})
	t.Run("no hit on empty or missing PATH", func(t *testing.T) {
		if got := firstExecutableOnPath("", binaryName); got != "" {
			t.Fatalf("firstExecutableOnPath(empty) = %q, want empty", got)
		}
	})
	t.Run("pathHasDir matches with and without trailing separator", func(t *testing.T) {
		dir := filepath.Join("x", "bin")
		if !pathHasDir("a"+string(os.PathListSeparator)+dir+string(os.PathListSeparator)+"b", dir) {
			t.Fatal("pathHasDir = false, want true")
		}
		if pathHasDir("a"+string(os.PathListSeparator)+"b", dir) {
			t.Fatal("pathHasDir = true, want false")
		}
	})
	t.Run("the managed link itself is an allowed hit", func(t *testing.T) {
		home := realTemp(t)
		installFakeBundle(t, home, "v0.8.0", true)
		linkPath := filepath.Join(home, ".local", "bin", binaryName)
		old := &existingLink{BinaryPath: filepath.Join(home, "opt", "orchestra-v0.8.0-darwin-arm64", binaryName)}
		if !linkHitAllowed(linkPath, linkPath, old) {
			t.Fatal("linkHitAllowed(linkPath) = false, want true")
		}
		if linkHitAllowed(filepath.Join(home, "other", binaryName), linkPath, old) {
			t.Fatal("linkHitAllowed(foreign) = true, want false")
		}
	})
}

// stagedBundle materializes a staged bundle directory (three verified
// entries) for publication tests.
func stagedBundle(t *testing.T, tag string) string {
	t.Helper()
	stage := t.TempDir()
	files, sums := bundlePayload(tag)
	for rel, content := range files {
		writeFileRel(t, stage, rel, content)
	}
	writeFileRel(t, stage, sumsFileName, sums)
	return stage
}

func TestPublishBundle(t *testing.T) {
	t.Run("happy publication", func(t *testing.T) {
		home := realTemp(t)
		stage := stagedBundle(t, "v0.9.1")
		// publishBundle reserves exactly the bundle path; its API caller
		// (Run) creates ~/opt before publishing, so this direct call
		// must pre-create the same parent.
		if err := os.MkdirAll(filepath.Join(home, "opt"), 0o755); err != nil {
			t.Fatalf("mkdir opt: %v", err)
		}
		dest := filepath.Join(home, "opt", "orchestra-v0.9.1-darwin-arm64")
		if err := publishBundle(stage, dest); err != nil {
			t.Fatalf("publishBundle: %v", err)
		}
		checkLstat(t, dest, lstatShape{dir: true, perm0o755: true})
		checkLstat(t, filepath.Join(dest, binaryName), lstatShape{regular: true})
		checkLstat(t, filepath.Join(dest, kitDirName, kitMarkerName), lstatShape{regular: true})
	})
	t.Run("an existing target is refused, never overwritten", func(t *testing.T) {
		home := realTemp(t)
		stage := stagedBundle(t, "v0.9.1")
		dest := filepath.Join(home, "opt", "orchestra-v0.9.1-darwin-arm64")
		if err := os.MkdirAll(dest, 0o755); err != nil {
			t.Fatalf("mkdir dest: %v", err)
		}
		marker := filepath.Join(dest, "preexisting")
		if err := os.WriteFile(marker, []byte("keep me"), 0o644); err != nil {
			t.Fatalf("write marker: %v", err)
		}
		err := publishBundle(stage, dest)
		if _, ok := err.(*RefusedError); !ok {
			t.Fatalf("publishBundle error = %v, want RefusedError", err)
		}
		data, rerr := os.ReadFile(marker)
		if rerr != nil || string(data) != "keep me" {
			t.Fatalf("the pre-existing file was touched (err=%v)", rerr)
		}
	})
	t.Run("a symlinked target is refused, never replaced", func(t *testing.T) {
		home := realTemp(t)
		stage := stagedBundle(t, "v0.9.1")
		optDir := filepath.Join(home, "opt")
		if err := os.MkdirAll(optDir, 0o755); err != nil {
			t.Fatalf("mkdir opt: %v", err)
		}
		elsewhere := filepath.Join(home, "elsewhere")
		if err := os.Mkdir(elsewhere, 0o755); err != nil {
			t.Fatalf("mkdir elsewhere: %v", err)
		}
		dest := filepath.Join(optDir, "orchestra-v0.9.1-darwin-arm64")
		if err := os.Symlink(elsewhere, dest); err != nil {
			t.Fatalf("symlink: %v", err)
		}
		err := publishBundle(stage, dest)
		if _, ok := err.(*RefusedError); !ok {
			t.Fatalf("publishBundle error = %v, want RefusedError", err)
		}
		checkLstat(t, dest, lstatShape{symlink: true})
	})
	t.Run("a raced-in entry inside the reserve is refused and nothing is deleted", func(t *testing.T) {
		home := realTemp(t)
		stage := stagedBundle(t, "v0.9.1")
		// The API caller (Run) creates ~/opt itself; the direct
		// publishBundle call below needs the same pre-created parent.
		if err := os.MkdirAll(filepath.Join(home, "opt"), 0o755); err != nil {
			t.Fatalf("mkdir opt: %v", err)
		}
		dest := filepath.Join(home, "opt", "orchestra-v0.9.1-darwin-arm64")
		// Simulate the reserve being populated behind this run's back.
		if err := os.Mkdir(dest, 0o700); err != nil {
			t.Fatalf("mkdir dest: %v", err)
		}
		raced := filepath.Join(dest, "kit", "stray.txt")
		if err := os.MkdirAll(filepath.Dir(raced), 0o755); err != nil {
			t.Fatalf("mkdir raced parent: %v", err)
		}
		if err := os.WriteFile(raced, []byte("someone else's"), 0o644); err != nil {
			t.Fatalf("write raced: %v", err)
		}
		err := publishBundle(stage, dest)
		if err == nil {
			t.Fatal("publishBundle succeeded over raced-in data, want refusal")
		}
		data, rerr := os.ReadFile(raced)
		if rerr != nil || string(data) != "someone else's" {
			t.Fatalf("the raced-in file was deleted (err=%v)", rerr)
		}
	})
}

func TestCreateOrSwapLink(t *testing.T) {
	t.Run("fresh link creation builds the chain", func(t *testing.T) {
		home := realTemp(t)
		linkDir := filepath.Join(home, ".local", "bin")
		linkPath := filepath.Join(linkDir, binaryName)
		newBin := filepath.Join(home, "opt", "orchestra-v0.9.1-darwin-arm64", binaryName)
		created, swapped, err := createOrSwapLink(home, linkDir, linkPath, newBin, nil)
		if err != nil || !created || swapped {
			t.Fatalf("createOrSwapLink = %v, %v, %v; want created", created, swapped, err)
		}
		if got, rerr := os.Readlink(linkPath); rerr != nil || got != newBin {
			t.Fatalf("link = %q (err=%v), want %q", got, rerr, newBin)
		}
	})
	t.Run("atomic swap over a recognized old link", func(t *testing.T) {
		home := realTemp(t)
		installFakeBundle(t, home, "v0.8.0", true)
		linkDir := filepath.Join(home, ".local", "bin")
		linkPath := filepath.Join(linkDir, binaryName)
		oldBin := filepath.Join(home, "opt", "orchestra-v0.8.0-darwin-arm64", binaryName)
		newBin := filepath.Join(home, "opt", "orchestra-v0.9.1-darwin-arm64", binaryName)
		old := &existingLink{Tag: "v0.8.0", BundleDir: filepath.Dir(oldBin), BinaryPath: oldBin, LayoutValid: true}
		created, swapped, err := createOrSwapLink(home, linkDir, linkPath, newBin, old)
		if err != nil || created || !swapped {
			t.Fatalf("createOrSwapLink = %v, %v, %v; want swapped", created, swapped, err)
		}
		if got, rerr := os.Readlink(linkPath); rerr != nil || got != newBin {
			t.Fatalf("link = %q (err=%v), want %q", got, rerr, newBin)
		}
		// No stray scratch links left beside the command link.
		entries, rderr := os.ReadDir(linkDir)
		if rderr != nil || len(entries) != 1 {
			t.Fatalf("link dir entries = %d (err=%v), want exactly the one link", len(entries), rderr)
		}
	})
	t.Run("drift between preflight and swap is refused with the foreign link preserved", func(t *testing.T) {
		home := realTemp(t)
		installFakeBundle(t, home, "v0.8.0", true)
		linkDir := filepath.Join(home, ".local", "bin")
		linkPath := filepath.Join(linkDir, binaryName)
		oldBin := filepath.Join(home, "opt", "orchestra-v0.8.0-darwin-arm64", binaryName)
		newBin := filepath.Join(home, "opt", "orchestra-v0.9.1-darwin-arm64", binaryName)
		// An external actor swapped the link mid-run: it removed the
		// old link (installFakeBundle put it in place) and put a
		// foreign one there instead. This run's preflight view, old,
		// still describes the pre-drift target; nothing about the fake
		// is mutated by the updater under test.
		foreign := filepath.Join(home, "foreign", binaryName)
		if err := os.Remove(linkPath); err != nil {
			t.Fatalf("remove the old link: %v", err)
		}
		if err := os.Symlink(foreign, linkPath); err != nil {
			t.Fatalf("symlink foreign: %v", err)
		}
		old := &existingLink{Tag: "v0.8.0", BundleDir: filepath.Dir(oldBin), BinaryPath: oldBin, LayoutValid: true}
		_, _, err := createOrSwapLink(home, linkDir, linkPath, newBin, old)
		if _, ok := err.(*RefusedError); !ok {
			t.Fatalf("createOrSwapLink error = %v, want RefusedError", err)
		}
		if got, rerr := os.Readlink(linkPath); rerr != nil || got != foreign {
			t.Fatalf("the foreign link was touched: now %q (err=%v)", got, rerr)
		}
	})
	t.Run("a link racing in where none was seen is refused", func(t *testing.T) {
		home := realTemp(t)
		linkDir := filepath.Join(home, ".local", "bin")
		if err := os.MkdirAll(linkDir, 0o755); err != nil {
			t.Fatalf("mkdir: %v", err)
		}
		linkPath := filepath.Join(linkDir, binaryName)
		foreign := filepath.Join(home, "foreign", binaryName)
		if err := os.Symlink(foreign, linkPath); err != nil {
			t.Fatalf("symlink: %v", err)
		}
		newBin := filepath.Join(home, "opt", "orchestra-v0.9.1-darwin-arm64", binaryName)
		_, _, err := createOrSwapLink(home, linkDir, linkPath, newBin, nil)
		if _, ok := err.(*RefusedError); !ok {
			t.Fatalf("createOrSwapLink error = %v, want RefusedError", err)
		}
		if got, rerr := os.Readlink(linkPath); rerr != nil || got != foreign {
			t.Fatalf("the raced link was touched: now %q (err=%v)", got, rerr)
		}
	})
	t.Run("a regular file at the link is refused", func(t *testing.T) {
		home := realTemp(t)
		linkDir := filepath.Join(home, ".local", "bin")
		if err := os.MkdirAll(linkDir, 0o755); err != nil {
			t.Fatalf("mkdir: %v", err)
		}
		linkPath := filepath.Join(linkDir, binaryName)
		if err := os.WriteFile(linkPath, []byte("mine"), 0o644); err != nil {
			t.Fatalf("write: %v", err)
		}
		newBin := filepath.Join(home, "opt", "orchestra-v0.9.1-darwin-arm64", binaryName)
		_, _, err := createOrSwapLink(home, linkDir, linkPath, newBin, nil)
		if _, ok := err.(*RefusedError); !ok {
			t.Fatalf("createOrSwapLink error = %v, want RefusedError", err)
		}
		data, rerr := os.ReadFile(linkPath)
		if rerr != nil || string(data) != "mine" {
			t.Fatalf("the unknown file was clobbered (err=%v)", rerr)
		}
	})
	t.Run("a failed swap preserves the old link", func(t *testing.T) {
		if os.Geteuid() == 0 {
			t.Skip("root ignores directory write bits; run as a normal user")
		}
		home := realTemp(t)
		installFakeBundle(t, home, "v0.8.0", true)
		linkDir := filepath.Join(home, ".local", "bin")
		linkPath := filepath.Join(linkDir, binaryName)
		oldBin := filepath.Join(home, "opt", "orchestra-v0.8.0-darwin-arm64", binaryName)
		newBin := filepath.Join(home, "opt", "orchestra-v0.9.1-darwin-arm64", binaryName)
		// Simulate the swap failing by making the link directory
		// read-only after the chain exists.
		if err := os.Chmod(linkDir, 0o500); err != nil {
			t.Fatalf("chmod link dir: %v", err)
		}
		defer func() { _ = os.Chmod(linkDir, 0o755) }()
		old := &existingLink{Tag: "v0.8.0", BundleDir: filepath.Dir(oldBin), BinaryPath: oldBin, LayoutValid: true}
		_, _, err := createOrSwapLink(home, linkDir, linkPath, newBin, old)
		if err == nil {
			t.Fatal("createOrSwapLink succeeded against a read-only link dir, want error")
		}
		if !strings.Contains(err.Error(), "OLD link was preserved") && !strings.Contains(err.Error(), "old link was preserved") {
			t.Fatalf("error = %q, want an old-link-preserved message", err)
		}
		if got, rerr := os.Readlink(linkPath); rerr != nil || got != oldBin {
			t.Fatalf("the old link was not preserved: now %q (err=%v)", got, rerr)
		}
		entries, rderr := os.ReadDir(linkDir)
		if rderr != nil || len(entries) != 1 {
			t.Fatalf("link dir entries = %d (err=%v), want only the preserved old link", len(entries), rderr)
		}
	})
}
