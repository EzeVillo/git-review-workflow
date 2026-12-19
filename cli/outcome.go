package main

import (
	"errors"
	"fmt"
	"os"
	"os/exec"
)

// outcome is what a verb leaves to print. The verb runs to the end before any
// of it is written, so a refusal never follows half an answer.
type outcome struct {
	stderr, lead, stdout []byte
	statSHA              string // a commit whose diffstat goes between lead and stdout
	code                 int
	wrote                bool   // something changed before the error
	retained             string // an isolated checkout that a failure left behind
	cleanup              func() // releases locks and temporary files after an error
}

func (o outcome) keepNote() {
	if o.retained != "" {
		fmt.Fprintf(os.Stderr, "note: workspace files retained at %s\n", o.retained)
	}
}

// exit prints the outcome and ends the process.
func (o outcome) exit(err error) {
	_, _ = os.Stderr.Write(o.stderr)
	if err != nil {
		_, _ = os.Stdout.Write(o.stdout)
		code := report(err)
		if o.cleanup != nil {
			o.cleanup()
		}
		o.keepNote()
		os.Exit(code)
	}
	_, _ = os.Stdout.Write(o.lead)
	if o.statSHA != "" {
		// Git writes it straight to the terminal, so it fits its width.
		cmd := gitCmd("--no-pager", "-c", "core.quotePath=false", "show", "--stat", "--format=", o.statSHA)
		cmd.Stdout, cmd.Stderr = os.Stdout, os.Stderr
		if err := cmd.Run(); err != nil {
			code := 1
			var exit *exec.ExitError
			if errors.As(err, &exit) && exit.ExitCode() > 0 {
				code = exit.ExitCode()
			}
			os.Exit(code)
		}
	}
	_, _ = os.Stdout.Write(o.stdout)
	o.keepNote()
	os.Exit(o.code)
}
