package orchestraupdate

// Cleanup tests: the type-checked descent used ONLY for this run's own
// staging scratch. It refuses every surprise — a symlink anywhere, a
// non-regular entry, an entry that cannot be removed — by aborting and
// preserving everything still on disk at that moment. The descent is
// NOT transactional and these tests never claim otherwise: entries
// unlinked before the surprise is found stay removed, so a mid-descent
// abort leaves a partially cleaned scratch, pinned below instead of a
// false no-deletion claim. os.RemoveAll appears nowhere, not even in
// these tests. Old bundles are never deleted by the updater at all, so
// they have no deletion tests by construction; the end-to-end tests in
// update_test.go assert the kept-and-warned behavior instead.

import (
	"os"
	"path/filepath"
	"testing"
)

func TestRemoveVerifiedTree(t *testing.T) {
	t.Run("type-checked descent removes this run's own staging tree", func(t *testing.T) {
		root := realTemp(t)
		writeFileRel(t, root, "extract/top/orchestra", "x")
		writeFileRel(t, root, "extract/top/kit/agentsync.yaml", "x")
		writeFileRel(t, root, "download.tar.gz", "y")
		if err := removeVerifiedTree(root); err != nil {
			t.Fatalf("removeVerifiedTree: %v", err)
		}
		checkLstat(t, root, lstatShape{absent: true})
	})
	t.Run("a raced-in top-level symlink aborts the removal and preserves", func(t *testing.T) {
		root := realTemp(t)
		writeFileRel(t, root, "extract/top/orchestra", "x")
		if err := os.Symlink(filepath.Join(root, "extract", "top", "orchestra"), filepath.Join(root, "extract", "top", "link")); err != nil {
			t.Fatalf("symlink: %v", err)
		}
		if err := removeVerifiedTree(root); err == nil {
			t.Fatal("removeVerifiedTree followed or removed a symlink, want refusal")
		}
		// The regular file and the symlink both survive.
		checkLstat(t, filepath.Join(root, "extract", "top", "orchestra"), lstatShape{regular: true})
		checkLstat(t, filepath.Join(root, "extract", "top", "link"), lstatShape{symlink: true})
	})
	t.Run("a symlink deeper in the tree aborts the whole removal", func(t *testing.T) {
		root := realTemp(t)
		writeFileRel(t, root, "a/b/c/one", "x")
		writeFileRel(t, root, "a/b/c/two", "x")
		if err := os.Symlink(filepath.Join(root, "a", "b", "c", "one"), filepath.Join(root, "a", "b", "c", "three")); err != nil {
			t.Fatalf("symlink: %v", err)
		}
		err := removeVerifiedTree(root)
		if err == nil {
			t.Fatal("removeVerifiedTree removed a tree containing a symlink, want refusal")
		}
		// The descent is not transactional: ReadDir walks the sorted
		// names, so "one" was already unlinked when "three" refused the
		// removal — partial cleanup, not a rollback, and exactly what
		// these assertions pin instead of a false no-deletion claim.
		checkLstat(t, filepath.Join(root, "a", "b", "c", "one"), lstatShape{absent: true})
		// The surprise symlink itself is never touched...
		checkLstat(t, filepath.Join(root, "a", "b", "c", "three"), lstatShape{symlink: true})
		// ...entries the walk had not reached yet survive with it...
		checkLstat(t, filepath.Join(root, "a", "b", "c", "two"), lstatShape{regular: true})
		// ...and the abort propagates before any rmdir, so no directory
		// on the way down is removed either.
		checkLstat(t, filepath.Join(root, "a", "b", "c"), lstatShape{dir: true})
	})
	t.Run("a non-writable parent aborts the removal with the directories preserved", func(t *testing.T) {
		if os.Geteuid() == 0 {
			t.Skip("root ignores directory write bits; run as a normal user")
		}
		root := realTemp(t)
		writeFileRel(t, root, "extract/top/orchestra", "x")
		if err := os.Chmod(filepath.Join(root, "extract"), 0o500); err != nil {
			t.Fatalf("chmod: %v", err)
		}
		defer func() { _ = os.Chmod(filepath.Join(root, "extract"), 0o755) }()
		err := removeVerifiedTree(root)
		if err == nil {
			t.Fatal("removeVerifiedTree removed through a non-writable directory, want refusal")
		}
		// The file itself sits inside a still-writable directory, so
		// the descent already unlinked it before the non-writable parent
		// refused the rmdir of "top" — partial cleanup, not a rollback.
		checkLstat(t, filepath.Join(root, "extract", "top", "orchestra"), lstatShape{absent: true})
		// The rmdir that failed and every directory above it are
		// preserved: the abort propagates before anything else is
		// removed.
		checkLstat(t, filepath.Join(root, "extract", "top"), lstatShape{dir: true})
		checkLstat(t, filepath.Join(root, "extract"), lstatShape{dir: true})
	})
}
