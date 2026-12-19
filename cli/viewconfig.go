package main

// viewconfig.go: la config efectiva de la vista del fetch, como
// review_view_config con Git que conoce --show-scope y GIT_CONFIG_GLOBAL.
//
// Sin includes, la vista copia el config local tal cual y lee los mismos
// archivos global y de sistema que el repo; la config de comando
// (GIT_CONFIG_PARAMETERS, GIT_CONFIG_COUNT) llega por el entorno, igual que
// el command-values del shell la aplica en la vista y en cada submódulo.
// Con un include o un includeIf en cualquier ámbito, la condición se
// evaluaría contra el gitdir temporal: el shell aplana la config efectiva del
// repo (git config --includes --show-scope) y la reparte por ámbito. Acá se
// hace lo mismo: el local va al config de la vista, el global y el de
// sistema a un archivo que GIT_CONFIG_GLOBAL incluye sólo para el gitdir de
// la vista, y el de comando a otro que el -c include.path de la vista
// incluye con la misma condición. Los submódulos, que el shell aplana uno por
// uno con su propio gitdir, vuelven al shell.

import (
	"bytes"
	"os"
	"path/filepath"
	"strings"
)

type configRecord struct {
	scope, name, value string
	hasValue           bool
}

// viewConfig es la config del repo leída una sola vez. flatten dice si la
// vista tiene que aplanarla.
type viewConfig struct {
	records []configRecord
	scoped  bool
	flatten bool
	global  string // GIT_CONFIG_GLOBAL de la vista, si se aplanó
	command string // command-values, si se aplanó
}

// readViewConfig es `git config --show-scope --null --list`. Un Git sin
// --show-scope lee sin ámbitos y, si hay includes, vuelve al shell.
func readViewConfig() (*viewConfig, error) {
	vc := &viewConfig{scoped: true}
	out, code, err := git("config", "--show-scope", "--null", "--list")
	if err != nil {
		return nil, unsupported{"config del remoto"}
	}
	if code != 0 && code != 1 {
		vc.scoped = false
		out, code, err = git("config", "--null", "--list")
		if err != nil || (code != 0 && code != 1) {
			return nil, unsupported{"config del remoto"}
		}
	}
	fields := bytes.Split(out, []byte{0})
	if len(fields) > 0 && len(fields[len(fields)-1]) == 0 {
		fields = fields[:len(fields)-1]
	}
	step := 1
	if vc.scoped {
		step = 2
		if len(fields)%2 != 0 {
			return nil, unsupported{"config del remoto"}
		}
	}
	for i := 0; i < len(fields); i += step {
		rec := configRecord{}
		entry := fields[i]
		if vc.scoped {
			rec.scope, entry = string(fields[i]), fields[i+1]
		}
		if nl := bytes.IndexByte(entry, '\n'); nl >= 0 {
			rec.name, rec.value, rec.hasValue = string(entry[:nl]), string(entry[nl+1:]), true
		} else {
			rec.name = string(entry)
		}
		vc.records = append(vc.records, rec)
		sec, _, _ := strings.Cut(rec.name, ".")
		if sec == "include" || sec == "includeif" {
			vc.flatten = true
		}
	}
	return vc, nil
}

// configQuoteAwk es quote() del awk de review_view_config_write: byte a byte,
// escapa \ y " y escribe \n, \t y \b.
func configQuoteAwk(s string) string {
	var b strings.Builder
	b.WriteByte('"')
	for i := 0; i < len(s); i++ {
		switch c := s[i]; c {
		case '\\', '"':
			b.WriteByte('\\')
			b.WriteByte(c)
		case '\n':
			b.WriteString("\\n")
		case '\t':
			b.WriteString("\\t")
		case '\b':
			b.WriteString("\\b")
		default:
			b.WriteByte(c)
		}
	}
	b.WriteByte('"')
	return b.String()
}

// configEntry es entry() del mismo awk: la sección hasta el primer punto, la
// clave desde el último y lo del medio como subsección.
func configEntry(b *strings.Builder, r configRecord) {
	end := strings.IndexByte(r.name, '.')
	section := r.name[:max(end, 0)]
	key := r.name[strings.LastIndexByte(r.name, '.')+1:]
	sub := ""
	if end >= 0 && end+1 <= len(r.name)-len(key)-1 {
		sub = r.name[end+1 : len(r.name)-len(key)-1]
	}
	b.WriteString("[" + section)
	if sub != "" {
		b.WriteString(" " + configQuoteAwk(sub))
	}
	b.WriteString("]\n\t" + key)
	if r.hasValue {
		b.WriteString(" = " + configQuoteAwk(r.value))
	}
	b.WriteByte('\n')
}

// writeFlat reparte la config aplanada en los archivos de la vista y deja el
// GIT_CONFIG_GLOBAL que sólo aplica en su gitdir. Una config de worktree o de
// un ámbito desconocido no está cubierta.
func (vc *viewConfig) writeFlat(tmp, viewGitdir string) error {
	var local, global, command strings.Builder
	for _, r := range vc.records {
		sec, _, _ := strings.Cut(r.name, ".")
		if sec == "include" || sec == "includeif" {
			continue
		}
		switch r.scope {
		case "local":
			if r.name == "core.worktree" {
				continue
			}
			configEntry(&local, r)
		case "global", "system":
			if r.name == "core.worktree" {
				continue
			}
			configEntry(&global, r)
		case "command":
			configEntry(&command, r)
		default:
			return unsupported{"config de ámbito " + r.scope}
		}
	}
	files := map[string]string{
		"config":               local.String(),
		"parent-global-config": global.String(),
		"command-values":       command.String(),
	}
	for name, body := range files {
		if err := os.WriteFile(filepath.Join(tmp, name), []byte(body), 0o666); err != nil {
			return unsupported{"config de la vista"}
		}
	}
	vc.global = filepath.ToSlash(filepath.Join(tmp, "global-config"))
	vc.command = filepath.ToSlash(filepath.Join(tmp, "command-values"))
	body := viewInclude(viewGitdir, filepath.ToSlash(filepath.Join(tmp, "parent-global-config")))
	if err := os.WriteFile(vc.global, []byte(body), 0o666); err != nil {
		return unsupported{"config de la vista"}
	}
	return nil
}

// viewInclude es review_view_config_include: Git trata la condición gitdir:
// como un glob, aun para una ruta exacta.
func viewInclude(gitdir, path string) string {
	return "[includeIf " + configQuote("gitdir:"+globEscape(gitdir)) + "]\n\tpath = " + configQuote(path) + "\n"
}

// supportsGlobalFile es la sonda de review_view_config: un Git sin
// GIT_CONFIG_GLOBAL sigue leyendo el global real y el shell toma su camino
// heredado, que acá no está.
func supportsGlobalFile(tmp string) bool {
	probe := filepath.Join(tmp, "config.probe")
	if err := os.WriteFile(probe, []byte("[reviewview]\n\tprobe = temporary\n"), 0o666); err != nil {
		return false
	}
	defer os.Remove(probe)
	cmd := gitCmd("config", "--global", "--get", "reviewview.probe")
	cmd.Env = append(withoutEnv("GIT_CONFIG_GLOBAL"), "GIT_CONFIG_GLOBAL="+filepath.ToSlash(probe))
	out, _ := cmd.Output()
	return strings.TrimRight(string(out), "\n") == "temporary"
}

// env es el entorno de cada git que corre en la vista. Aplanada, la config
// de comando ya está en command-values: el shell borra GIT_CONFIG_PARAMETERS
// y GIT_CONFIG_COUNT para no aplicarla dos veces.
func (vc *viewConfig) env(extra ...string) []string {
	drop := []string{"GIT_OBJECT_DIRECTORY"}
	var add []string
	if vc != nil && vc.global != "" {
		drop = append(drop, "GIT_CONFIG_PARAMETERS", "GIT_CONFIG_COUNT", "GIT_CONFIG_NOSYSTEM", "GIT_CONFIG_GLOBAL")
		add = append(add, "GIT_CONFIG_NOSYSTEM=1", "GIT_CONFIG_GLOBAL="+vc.global)
	}
	for _, e := range extra {
		k, _, _ := strings.Cut(e, "=")
		drop = append(drop, k)
	}
	return append(append(withoutEnv(drop...), add...), extra...)
}

// indexHasGitlink: un gitlink en el índice que el fetch recursivo podría
// abrir. Sólo se pregunta cuando hay que aplanar.
func indexHasGitlink() (bool, error) {
	out, code, err := git("ls-files", "--stage", "-z")
	if err != nil || code != 0 {
		return false, unsupported{"ls-files"}
	}
	for _, rec := range bytes.Split(out, []byte{0}) {
		if bytes.HasPrefix(rec, []byte("160000 ")) {
			return true, nil
		}
	}
	return false, nil
}
