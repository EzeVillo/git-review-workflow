package main

// busy.go: renames and deletions in the comments store. On Windows they fail while
// another process has the file open, such as an antivirus that checks a new file or
// a panel that reads the comments. That lasts an instant, so they are tried again,
// as Git does there.

import (
	"os"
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
