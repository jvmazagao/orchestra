package orchestraupdate

import (
	"fmt"
	"os"
	"path/filepath"
)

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
