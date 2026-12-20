package main

// signals.go: Ctrl+C, SIGTERM and SIGHUP.
//
// By default, a Ctrl+C in the middle of start or save would leave the lock of the
// comments taken, or a review branch half open. Here the signal waits for the
// current git process to end, and is attended at the next checkpoint:
//
//   - with nothing registered, the process ends at once;
//   - with armUndo, what was registered is undone first, the last one first;
//   - inside shield, the operation is past its point of no return and what is
//     left is short: it is completed.
//
// Windows only delivers Ctrl+C and the closing of the console. TerminateProcess
// cannot be attended, and the journals are there for that.

import (
	"os"
	"os/signal"
	"sync"
	"syscall"
)

var signals struct {
	sync.Mutex
	code   int     // 128 + signal, or 0 if none arrived
	undo   []*undo // the last one runs first
	shield int     // undoing, or past the point of no return
}

// undo is what to revert if the operation does not end.
type undo struct {
	f    func()
	done bool
}

func watchSignals() {
	ch := make(chan os.Signal, 4)
	signal.Notify(ch, os.Interrupt, syscall.SIGTERM, syscall.SIGHUP)
	go func() {
		for sig := range ch {
			signals.Lock()
			if signals.code == 0 {
				signals.code = 130
				if n, ok := sig.(syscall.Signal); ok {
					signals.code = 128 + int(n)
				}
			}
			if len(signals.undo) == 0 && signals.shield == 0 {
				os.Exit(signals.code)
			}
			signals.Unlock()
		}
	}()
}

// armUndo registers f next to the write that it undoes. Then disarm when the
// operation ends, or run if it fails. f runs only once, and it can use git.
func armUndo(f func()) *undo {
	signals.Lock()
	defer signals.Unlock()
	u := &undo{f: f}
	signals.undo = append(signals.undo, u)
	return u
}

// scratch removes temporary files at the end, or when a signal arrives:
// defer scratch(tmp).run()
func scratch(paths ...string) *undo {
	return armUndo(func() {
		for _, path := range paths {
			removeTree(path)
		}
	})
}

// scratchTemp creates a file that is already registered: a signal cannot fall
// between the two. suffixes are the files that git leaves next to it, like .lock.
func scratchTemp(create func() (string, error), suffixes ...string) (string, *undo, error) {
	defer shield()()
	path, err := create()
	if err != nil {
		return "", nil, err
	}
	paths := []string{path}
	for _, suffix := range suffixes {
		paths = append(paths, path+suffix)
	}
	return path, scratch(paths...), nil
}

// scratchIndex is a temporary copy of the index, next to the real one.
func scratchIndex(index string) (string, *undo, error) {
	return scratchTemp(func() (string, error) { return createTemp(index + ".review") }, ".lock")
}

// disarm ends the operation: a later signal does not undo it.
func (u *undo) disarm() {
	if u == nil {
		return
	}
	signals.Lock()
	defer signals.Unlock()
	u.drop()
}

// run undoes the operation after an error, unless it was undone already.
func (u *undo) run() {
	if u == nil {
		return
	}
	signals.Lock()
	if u.done {
		signals.Unlock()
		return
	}
	u.drop()
	signals.shield++ // in the same step, or a signal between the two would undo nothing
	signals.Unlock()
	u.f()
	unshield()
}

// drop needs the mutex.
func (u *undo) drop() {
	u.done = true
	for i, other := range signals.undo {
		if other == u {
			signals.undo = append(signals.undo[:i:i], signals.undo[i+1:]...)
			return
		}
	}
}

// shield completes what follows even if a signal arrives, which is attended at
// release. A process that ends without calling it ignores the signal: it was late.
func shield() (release func()) {
	checkpoint()
	signals.Lock()
	signals.shield++
	signals.Unlock()
	return unshield
}

func unshield() {
	signals.Lock()
	signals.shield--
	signals.Unlock()
	checkpoint()
}

// shielded: the children that start now must not get the Ctrl+C of the terminal,
// which goes to the whole process group.
func shielded() bool {
	signals.Lock()
	defer signals.Unlock()
	return signals.shield > 0
}

// checkpoint is a safe point between two steps. gitCmd calls it, and so does every
// write to a file.
func checkpoint() {
	signals.Lock()
	if signals.code == 0 || signals.shield > 0 {
		signals.Unlock()
		return
	}
	signals.shield++
	pending, code := signals.undo, signals.code
	signals.undo = nil
	for _, u := range pending {
		u.done = true
	}
	signals.Unlock()
	for i := len(pending) - 1; i >= 0; i-- {
		pending[i].f()
	}
	os.Exit(code)
}
