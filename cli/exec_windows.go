//go:build windows

package main

import (
	"bytes"
	"errors"
	"fmt"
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

// execReplace lanza el programa y termina con su código. Un script con
// shebang pasa por sh: CreateProcess no lo ejecutaría.
func execReplace(path string, args []string) {
	var cmd *exec.Cmd
	if hasShebang(path) {
		cmd = shellCmd(append([]string{path}, args...)...)
	} else {
		cmd = exec.Command(path, args...)
	}
	cmd.Stdin, cmd.Stdout, cmd.Stderr = os.Stdin, os.Stdout, os.Stderr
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
	// El shell imprime $0 y GIT_REVIEW_LIBEXEC en POSIX (/tmp, /c). Go los
	// tiene como C:/…; sin convertirlos, el fatal de un cd o de un archivo
	// ausente no coincide con el de la invocación directa.
	script = shellScript(script)
	cmd := shellCmd(append([]string{script}, args...)...)
	cmd.Stdin, cmd.Stdout, cmd.Stderr = os.Stdin, os.Stdout, os.Stderr
	if data != nil {
		cmd.Stdin = bytes.NewReader(data)
	}
	env := os.Environ()
	lib := shellLibexec
	if lib == "" {
		if v := os.Getenv("GIT_REVIEW_LIBEXEC"); v != "" {
			lib = shellPath(v)
		}
	}
	if lib != "" {
		posix := "GIT_REVIEW_LIBEXEC=" + lib
		replaced := false
		for i, e := range env {
			if strings.HasPrefix(e, "GIT_REVIEW_LIBEXEC=") {
				env[i] = posix
				replaced = true
			}
		}
		if !replaced {
			env = append(env, posix)
		}
	}
	cmd.Env = append(env, extraEnv...)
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

// shellLibexec es el directorio del dispatcher tal como lo invocó el shell
// (/tmp/… cuando /tmp es el montaje de la ruta corta). winLibexec es el mismo
// directorio ya expandido (C:\Users\ezevi_…), que es el que usa Go para abrir
// archivos. cygpath de la forma larga no vuelve a /tmp.
var (
	shellLibexec string
	winLibexec   string
)

func noteShellDispatcher(self string) {
	dir := filepath.Dir(filepath.Clean(self))
	if dir == "" || dir == "." {
		return
	}
	shellLibexec = shellPath(dir)
}

func rememberLibexec(dir string) { winLibexec = dir }

// shellScript es la ruta con la que el shell imprimiría $0. Si el gancho
// dejó la forma corta, se conserva el prefijo /tmp en lugar del /c/Users
// que devuelve cygpath sobre la ruta expandida.
func shellScript(script string) string {
	if shellLibexec != "" && winLibexec != "" {
		rel, err := filepath.Rel(winLibexec, script)
		if err == nil && rel != ".." && !strings.HasPrefix(rel, ".."+string(os.PathSeparator)) {
			if rel == "." {
				return shellLibexec
			}
			return shellLibexec + "/" + filepath.ToSlash(rel)
		}
	}
	return shellPath(script)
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
