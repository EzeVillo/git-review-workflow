package main

import (
	"errors"
	"fmt"
	"os"
)

// report prints an error that reached the end of a verb and returns its exit
// code. The types that a verb handles itself never get here.
func report(err error) int {
	var (
		silent   verbExit
		start    startStop
		failure  saveFailure
		comments addExit
		other    notReview
		legacy   legacyStep
	)
	switch {
	case errors.As(err, &silent):
		return silent.code
	case errors.As(err, &start):
		pre := start.pre
		if len(pre) > 0 && pre[len(pre)-1] != '\n' {
			pre = append(pre, '\n')
		}
		_, _ = os.Stderr.Write(pre)
		_, _ = os.Stderr.Write(start.note)
		fmt.Fprintln(os.Stderr, "error: "+start.msg)
	case errors.As(err, &failure):
		if failure.msg != "" {
			fmt.Fprintln(os.Stderr, "error: "+failure.msg)
		}
		return max(failure.code, 1)
	case errors.As(err, &comments):
		if comments.msg != "" {
			fmt.Fprintln(os.Stderr, comments.msg)
		}
		return max(comments.code, 1)
	case errors.As(err, &other):
		_, _ = os.Stderr.Write(other.stderr)
		return other.code
	case errors.As(err, &legacy):
		fmt.Fprintln(os.Stderr, legacyMessage(legacy.saved))
	default:
		fmt.Fprintln(os.Stderr, "error: "+err.Error())
	}
	return 1
}

// unsupported is a failure that stops the command: the repository could not be
// read, or it is in a state that the command does not handle.
type unsupported struct{ why string }

func (u unsupported) Error() string { return u.why }
