//go:build !testhooks

package main

// The published binary has no fault injection (see inject.go). injectArgs is still
// a safe point before each write.

import (
	"errors"
	"io"
)

var errInjected = errors.New("injected")

func injectArgs(string, ...string) error {
	checkpoint()
	return nil
}

func injectArgsTo(io.Writer, string, ...string) error {
	checkpoint()
	return nil
}

func injectAfterDestination(string) error { return nil }

func injectWrappers() []string { return nil }

func injectMatches(string, ...string) bool { return false }
