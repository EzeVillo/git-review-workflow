package main

// busy.go: renames and deletions in the comments store. On Windows they fail while
// another process has the file open, such as an antivirus that checks a new file or
// a panel that reads the comments. That lasts an instant, so they are tried again,
// as Git does there.

import (
	"fmt"
	"os"
	"path/filepath"
	"time"
)

// busyLimit is how long a file can stay in use before that is the error.
const busyLimit = 2 * time.Second

func renameFile(from, to string) error {
	return whileBusy(func() error { return os.Rename(from, to) })
}

func removeFile(path string) error {
	return whileBusy(func() error { return os.Remove(path) })
}

func removeStore(path string) error {
	return whileBusy(func() error { return os.RemoveAll(path) })
}

// setAside takes a comments session out of the way while the branch that owns it
// is deleted. settle deletes it, or puts it back if the branch stayed: a branch
// that names a session that is gone can be neither aborted nor cleaned.
func setAside(dir string) (settle func(deleted bool), err error) {
	aside := filepath.Dir(dir) + "/.gone." + filepath.Base(dir)
	if err := renameFile(dir, aside); err != nil {
		return nil, stopMsg("could not delete " + dir)
	}
	return func(deleted bool) {
		if !deleted {
			_ = renameFile(aside, dir)
		} else if removeStore(aside) != nil {
			fmt.Fprintln(os.Stderr, "note: could not delete "+aside)
		}
	}, nil
}

func whileBusy(op func() error) error {
	start := time.Now()
	for wait := time.Millisecond; ; wait = min(2*wait, 50*time.Millisecond) {
		err := op()
		if err == nil || !fileBusy(err) || time.Since(start) > busyLimit {
			return err
		}
		time.Sleep(wait)
	}
}
