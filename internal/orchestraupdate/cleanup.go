package orchestraupdate

import (
	"fmt"
	"os"
	"path/filepath"
)

// removeVerifiedTree removes this run's own scratch directory tree
// WITHOUT os.RemoveAll — that function appears nowhere in this package.
// It is used ONLY for the private staging directory Run created itself
// under ~/opt; user-managed state (a previous bundle) is never deleted
// by this updater at all — it is kept and reported instead, because
// race-free tree deletion cannot be built from Go's standard-library
// path APIs.
//
// The descent is type-checked and aborts-and-preserves on any surprise:
//
//   - every directory is re-checked (Lstat) to be a real directory
//     right before it is read, and every file is re-checked to be a
//     regular file right before it is unlinked — the ReadDir snapshot
//     alone is never trusted;
//   - any entry that is not a regular file or a real directory — a
//     symlink raced in, a device, a FIFO — aborts the whole removal
//     without touching it;
//   - before every directory is removed it is re-listed and required
//     to be observed empty, and the removal itself is a plain rmdir,
//     which cannot remove a directory that holds data — so anything
//     raced in between the listing and the rmdir survives by
//     construction.
//
// The descent is NOT transactional and never claims a rollback: it
// unlinks entries as it walks them, so a surprise found mid-descent
// means every entry processed earlier in the (sorted) walk has already
// been removed and stays removed. The abort preserves everything still
// on disk at that moment — which is all the error strings' "everything
// still on disk is preserved" ever claims — so a mid-descent abort
// leaves a partially cleaned scratch tree, and the caller's warning
// reports it for hand inspection.
//
// Honest limit, accepted and documented rather than papered over: with
// Go's standard-library path APIs this descent cannot be made race-free
// against a same-UID concurrent writer — there is no unlink-by-descriptor
// and no renameat2, so every check above is check-then-act on a name,
// and a racer can in principle swap a name (or a path component) in the
// instant between the recheck and the removal. That is exactly why this
// descent is never pointed at anything except this run's own scratch,
// why it aborts on every anomaly, and why previous bundles are kept
// instead of deleted.
func removeVerifiedTree(dir string) error {
	return removeVerified(dir)
}

func removeVerified(dir string) error {
	info, err := os.Lstat(dir)
	if err != nil {
		return fmt.Errorf("checking %s: %v — removal aborted, everything still on disk is preserved", dir, err)
	}
	if info.Mode()&os.ModeSymlink != 0 || !info.IsDir() {
		return fmt.Errorf("%s is not a real directory — removal aborted, everything still on disk is preserved", dir)
	}
	entries, err := os.ReadDir(dir)
	if err != nil {
		return fmt.Errorf("listing %s: %v — removal aborted, everything still on disk is preserved", dir, err)
	}
	for _, e := range entries {
		p := filepath.Join(dir, e.Name())
		if e.IsDir() {
			if err := removeVerified(p); err != nil {
				return err
			}
			continue
		}
		// Recheck the entry by name immediately before acting: the
		// ReadDir snapshot could already be stale.
		finfo, ferr := os.Lstat(p)
		if ferr != nil {
			return fmt.Errorf("checking %s: %v — removal aborted, everything still on disk is preserved", p, ferr)
		}
		if !finfo.Mode().IsRegular() {
			return fmt.Errorf("%s is not a regular file or a real directory — removal aborted, everything still on disk is preserved", p)
		}
		if rerr := os.Remove(p); rerr != nil {
			return fmt.Errorf("removing %s: %v — removal aborted, everything still on disk is preserved", p, rerr)
		}
	}
	// The directory must be observed empty immediately before its
	// rmdir; rmdir itself refuses a directory that contains anything,
	// so raced-in data cannot be taken with it.
	rest, err := os.ReadDir(dir)
	if err != nil {
		return fmt.Errorf("re-listing %s: %v — removal aborted, everything still on disk is preserved", dir, err)
	}
	if len(rest) > 0 {
		return fmt.Errorf("%s gained entries during the removal — it was preserved (rmdir never touches a directory with data)", dir)
	}
	if err := os.Remove(dir); err != nil {
		return fmt.Errorf("removing the directory %s: %v — it was preserved (rmdir cannot remove a directory that holds data)", dir, err)
	}
	return nil
}
