//go:build windows

package main

import (
	"errors"
	"os"
	"os/exec"
	"path/filepath"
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

// ownGroup aparta al hijo del Ctrl+C de la consola.
func ownGroup(cmd *exec.Cmd) {
	cmd.SysProcAttr = &syscall.SysProcAttr{CreationFlags: syscall.CREATE_NEW_PROCESS_GROUP}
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

// execReplace runs the program and ends with its code: Windows cannot replace
// a process. A script needs sh, which CreateProcess would not look for.
func execReplace(path string, args []string) error {
	cmd := exec.Command(path, args...)
	if hasShebang(path) {
		cmd = shellCmd(append([]string{path}, args...)...)
	}
	cmd.Stdin, cmd.Stdout, cmd.Stderr = os.Stdin, os.Stdout, os.Stderr
	err := cmd.Run()
	var exit *exec.ExitError
	if errors.As(err, &exit) {
		os.Exit(exit.ExitCode())
	}
	if err == nil {
		os.Exit(0)
	}
	return err
}

// longPath replaces the DOS short names of a path that exists below root.
func longPath(root, path string) string {
	if !shortName.MatchString(path) {
		return path
	}
	parts := strings.Split(path, "/")
	at := root
	for i, part := range parts {
		at += "/" + part
		if !shortName.MatchString(part) {
			continue
		}
		name, err := syscall.UTF16PtrFromString(at)
		if err != nil {
			return path
		}
		buf := make([]uint16, syscall.MAX_LONG_PATH)
		n, err := syscall.GetLongPathName(name, &buf[0], uint32(len(buf)))
		if err != nil || n == 0 || int(n) > len(buf) {
			return path // nothing with that name
		}
		parts[i] = filepath.Base(syscall.UTF16ToString(buf[:n]))
	}
	return strings.Join(parts, "/")
}
