//go:build !testhooks

package main

// El binario que se publica no tiene inyección de fallas (ver inject.go).
// injectArgs sigue marcando un punto seguro antes de cada escritura.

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
