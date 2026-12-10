//go:build windows

package main

import (
	"bytes"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"strings"
	"syscall"
)

// shellCmd lanza el sh de Git for Windows. Un programa MSYS lanzado por uno
// que no es MSYS (como Go) expande llaves y comodines en los argumentos sin comillas
// (`origin/x@{0}` llega como `origin/x@0`, `*.go` como la lista de archivos) y
// no entiende el `\"` suelto que usa Go para escapar comillas. Por eso la
// línea de comandos lleva cada argumento entre comillas dobles, con el escape
// de barras invertidas de Windows, que MSYS respeta sin expandir nada.
func shellCmd(args ...string) *exec.Cmd {
	sh := findShell()
	cmd := exec.Command(sh, args...)
	parts := make([]string, 0, len(args)+1)
	parts = append(parts, msysQuote(sh))
	for _, a := range args {
		parts = append(parts, msysQuote(a))
	}
	cmd.SysProcAttr = &syscall.SysProcAttr{CmdLine: strings.Join(parts, " ")}
	return cmd
}

// msysQuote encierra s entre comillas dobles: las barras invertidas sólo se
// duplican delante de una comilla o del cierre.
func msysQuote(s string) string {
	var b strings.Builder
	b.WriteByte('"')
	slashes := 0
	for i := 0; i < len(s); i++ {
		c := s[i]
		if c == '\\' {
			slashes++
			continue
		}
		if c == '"' {
			b.WriteString(strings.Repeat(`\`, slashes*2+1))
		} else {
			b.WriteString(strings.Repeat(`\`, slashes))
		}
		slashes = 0
		b.WriteByte(c)
	}
	b.WriteString(strings.Repeat(`\`, slashes*2))
	b.WriteByte('"')
	return b.String()
}

// runScript: Windows no tiene exec, así que lanza `sh <script> args...` con la
// misma entrada y salida y termina con su código.
func runScript(script string, args []string, extraEnv []string) {
	runScriptWith(script, args, extraEnv, nil)
}

// runScriptStdin es runScript con una stdin ya leída.
func runScriptStdin(script string, args []string, extraEnv []string, data []byte) {
	runScriptWith(script, args, extraEnv, data)
}

func runScriptWith(script string, args []string, extraEnv []string, data []byte) {
	cmd := shellCmd(append([]string{script}, args...)...)
	cmd.Stdin, cmd.Stdout, cmd.Stderr = os.Stdin, os.Stdout, os.Stderr
	if data != nil {
		cmd.Stdin = bytes.NewReader(data)
	}
	cmd.Env = append(os.Environ(), extraEnv...)
	err := cmd.Run()
	var exit *exec.ExitError
	if errors.As(err, &exit) {
		os.Exit(exit.ExitCode())
	}
	if err != nil {
		fmt.Fprintln(os.Stderr, "error: git-review-go:", err)
		os.Exit(1)
	}
	os.Exit(0)
}

// shellPath es la ruta como la escribe el sh de Git for Windows (`cd -P;
// pwd -P`): cygpath -u aplica la tabla de montajes (/tmp, /c). Sin cygpath,
// sólo la unidad.
func shellPath(p string) string {
	if out, err := exec.Command("cygpath", "-u", "--", p).Output(); err == nil {
		if u := strings.TrimRight(string(out), "\r\n"); u != "" {
			return u
		}
	}
	if len(p) >= 3 && p[1] == ':' && p[2] == '/' {
		return "/" + strings.ToLower(p[:1]) + p[2:]
	}
	return p
}
