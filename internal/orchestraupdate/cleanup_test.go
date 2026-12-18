package orchestraupdate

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

		checkLstat(t, filepath.Join(root, "a", "b", "c", "one"), lstatShape{absent: true})

		checkLstat(t, filepath.Join(root, "a", "b", "c", "three"), lstatShape{symlink: true})

		checkLstat(t, filepath.Join(root, "a", "b", "c", "two"), lstatShape{regular: true})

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

		checkLstat(t, filepath.Join(root, "extract", "top", "orchestra"), lstatShape{absent: true})
		// The rmdir that failed and every directory above it are
		// preserved: the abort propagates before anything else is
		// removed.
		checkLstat(t, filepath.Join(root, "extract", "top"), lstatShape{dir: true})
		checkLstat(t, filepath.Join(root, "extract"), lstatShape{dir: true})
	})
}
