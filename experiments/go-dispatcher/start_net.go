package main

// start_net.go: el fetch de `review_view_start` para el caso común.
//
// El shell abre un gitdir temporal, copia las refs y hace el fetch ahí, con
// los objetos en el almacén real. Acá se hace lo mismo sólo cuando el remoto
// tiene una sola url y el refspec estándar de un clone
// (+refs/heads/*:refs/remotes/<remoto>/*). Todo lo demás —Git viejo, shallow,
// reemplazos, submódulos, worktree enlazado, refspecs raros— vuelve al shell
// antes de tocar una ref del repo. El directorio temporal vive fuera del
// árbol de trabajo y se borra siempre: no queda FETCH_HEAD ni refs/remotes.

import (
	"bytes"
	"errors"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
)

func (p *startPlan) differsNote() (string, error) {
	local, code, err := gitOut("rev-parse", "--verify", "--quiet", "refs/heads/"+p.src)
	if err != nil {
		return "", unsupported{"punta local"}
	}
	if code != 0 || local == "" || local == p.tip {
		return "", nil
	}
	shortTip, _, err := gitOut("rev-parse", "--short", p.tip)
	if err != nil || shortTip == "" {
		return "", unsupported{"abreviatura remota"}
	}
	shortLocal, _, err := gitOut("rev-parse", "--short", local)
	if err != nil || shortLocal == "" {
		return "", unsupported{"abreviatura local"}
	}
	suffix := ""
	if p.advice {
		suffix = "; use --local to review what you have checked out"
	}
	return fmtNote(p.remote, p.src, shortTip, shortLocal, suffix), nil
}

func fmtNote(remote, src, shortTip, shortLocal, suffix string) string {
	return "note: reviewing " + remote + "/" + src + " (" + shortTip + "), which differs from your local " + src + " (" + shortLocal + ")" + suffix + "\n"
}

// showBase es la etiqueta humana cuando la base se resolvió en el remoto.
func showBase(remote, base string) string {
	switch {
	case strings.HasPrefix(base, "refs/remotes/"+remote+"/") || strings.HasPrefix(base, "remotes/"+remote+"/"):
		if i := strings.Index(base, "remotes/"); i >= 0 {
			return base[i+len("remotes/"):]
		}
	case base == remote || strings.HasPrefix(base, remote+"/") || strings.Contains(base, "@{u}") || strings.Contains(base, "@{upstream}") || strings.Contains(base, "@{push}"):
		return base
	}
	return remote + "/" + base
}

// fetchRemoteTip resuelve la punta y la base como review_view_start, sin
// escribir refs en el repo. tip y baseOID son los que anuncia ls-remote.
func fetchRemoteTip(remote, src, base, gitdir, objects, format string) (string, string, error) {
	for _, v := range []string{"GIT_CONFIG_COUNT", "GIT_CONFIG_PARAMETERS", "GIT_CONFIG"} {
		if _, set := os.LookupEnv(v); set {
			return "", "", unsupported{"variable " + v}
		}
	}
	if format != "sha1" && format != "sha256" {
		return "", "", unsupported{"formato de objetos"}
	}
	if !fetchWritesHeadSomewhere() {
		return "", "", unsupported{"git sin --no-write-fetch-head"}
	}
	if err := submoduleRisk(gitdir); err != nil {
		return "", "", err
	}
	if _, err := remoteEligible(remote); err != nil {
		return "", "", err
	}
	if _, code, err := git("check-ref-format", "refs/heads/"+base); err != nil || code != 0 {
		return "", "", unsupported{"base inválida"}
	}
	if _, code, err := git("check-ref-format", "refs/remotes/"+remote+"/"+base); err != nil || code != 0 {
		return "", "", unsupported{"base inválida"}
	}
	advertised, err := lsRemoteMap(remote)
	if err != nil {
		return "", "", err
	}
	srcOID, ok := advertised["refs/heads/"+src]
	if !ok {
		return "", "", unsupported{"rama ausente en el remoto"}
	}
	baseOID, ok := advertised["refs/heads/"+base]
	if !ok {
		return "", "", unsupported{"base ausente en el remoto"}
	}

	tmp, err := os.MkdirTemp("", "review-fetch-")
	if err != nil {
		return "", "", unsupported{"directorio temporal"}
	}
	defer removeTree(tmp)
	if err := gitSilent(nil, "--git-dir="+filepath.ToSlash(tmp), "init", "--bare", "-q", "--object-format="+format); err != nil {
		return "", "", unsupported{"init de la vista"}
	}
	if err := copyRefStore(gitdir, tmp); err != nil {
		return "", "", unsupported{"copia de refs"}
	}
	// La vista del shell conserva la config efectiva del repo: credenciales,
	// core.sshCommand, http.* (el extraheader de actions/checkout), proxies.
	// remoteEligible ya descartó include, includeIf, extensions y -c, así que
	// el config local es autocontenido y alcanza con copiarlo tal cual; trae
	// también el remoto con su url y su refspec estándar.
	if err := copyFile(filepath.Join(gitdir, "config"), filepath.Join(tmp, "config")); err != nil {
		return "", "", unsupported{"config de la vista"}
	}
	objects = filepath.ToSlash(filepath.Clean(objects))
	// Vacío a propósito: git init deja ejemplos en hooks/ y el shell apunta a
	// un directorio sin scripts.
	hooksDir := filepath.Join(tmp, "empty-hooks")
	if err := os.MkdirAll(hooksDir, 0o777); err != nil {
		return "", "", unsupported{"hooks de la vista"}
	}
	hooks := filepath.ToSlash(hooksDir)
	if err := gitSilent([]string{"GIT_OBJECT_DIRECTORY=" + objects},
		"--git-dir="+filepath.ToSlash(tmp),
		"-c", "core.hooksPath="+hooks,
		"-c", "gc.auto=0",
		"-c", "maintenance.auto=false",
		"-c", "fetch.writeCommitGraph=false",
		"-c", "core.logAllRefUpdates=false",
		"fetch", "--quiet", "--", remote); err != nil {
		return "", "", unsupported{"fetch"}
	}
	if st, err := os.Lstat(filepath.Join(tmp, "shallow")); err == nil && st.Mode().IsRegular() {
		return "", "", unsupported{"fetch shallow"}
	}
	if dirNonEmpty(filepath.Join(tmp, "refs", "replace")) {
		return "", "", unsupported{"fetch replace"}
	}
	got, err := revIn(tmp, objects, "refs/remotes/"+remote+"/"+src+"^{commit}")
	if err != nil || got != srcOID {
		return "", "", unsupported{"la punta no coincide"}
	}
	gotBase, err := revIn(tmp, objects, "refs/remotes/"+remote+"/"+base+"^{commit}")
	if err != nil || gotBase != baseOID {
		return "", "", unsupported{"la base no coincide"}
	}
	return srcOID, baseOID, nil
}

// fetchWritesHeadSomewhere: el flag existe desde Git 2.29. start no lo usa
// (FETCH_HEAD queda en la vista), pero un Git anterior también cambia el
// camino de compare y queda para el shell.
func fetchWritesHeadSomewhere() bool {
	cmd := exec.Command("git", "fetch", "-h")
	out, _ := cmd.CombinedOutput()
	return bytes.Contains(out, []byte("write-fetch-head"))
}

func submoduleRisk(gitdir string) error {
	if st, err := os.Stat(filepath.Join(gitdir, "modules")); err == nil && st.IsDir() {
		return unsupported{"módulos"}
	}
	out, code, err := git("ls-files", "--stage")
	if err != nil || code != 0 {
		return unsupported{"ls-files"}
	}
	for _, line := range strings.Split(string(out), "\n") {
		if strings.HasPrefix(line, "160000 ") {
			return unsupported{"gitlink"}
		}
	}
	_, code, err = git("cat-file", "-e", "HEAD:.gitmodules")
	if err != nil {
		return unsupported{"gitmodules"}
	}
	if code == 0 {
		return unsupported{"gitmodules"}
	}
	return nil
}

// remoteEligible exige la url cruda (sin insteadOf) y sólo el refspec de un
// clone. Cualquier otra clave del remoto, o una que cambie el fetch, vuelve
// al shell: la vista temporal no hereda esa config.
func remoteEligible(remote string) (string, error) {
	if !remoteNameOK(remote) {
		return "", unsupported{"nombre de remoto"}
	}
	out, code, err := git("config", "--null", "--list")
	if err != nil || (code != 0 && code != 1) {
		return "", unsupported{"config del remoto"}
	}
	want := "+refs/heads/*:refs/remotes/" + remote + "/*"
	url := ""
	urls, fetches := 0, 0
	for _, entry := range bytes.Split(out, []byte{0}) {
		if len(entry) == 0 {
			continue
		}
		key, val, ok := cutConfig(entry)
		if !ok {
			return "", unsupported{"config del remoto"}
		}
		sec, sub, name, ok := splitConfigKey(key)
		if !ok {
			continue
		}
		lsec, lname := strings.ToLower(sec), strings.ToLower(name)
		switch lsec {
		case "include", "includeif", "url", "protocol", "extensions", "submodule", "transfer":
			return "", unsupported{"config " + lsec}
		}
		if lsec == "fetch" && strings.HasPrefix(lname, "recurse") {
			return "", unsupported{"fetch.recurse"}
		}
		if lsec != "remote" || sub != remote {
			continue
		}
		switch lname {
		case "url":
			urls++
			url = val
		case "fetch":
			fetches++
			if val != want {
				return "", unsupported{"refspec"}
			}
		default:
			return "", unsupported{"remote." + lname}
		}
	}
	if urls != 1 || url == "" || fetches < 1 {
		return "", unsupported{"remoto sin url o sin refspec"}
	}
	return url, nil
}

func remoteNameOK(name string) bool {
	if name == "" || name == "." || name == ".." {
		return false
	}
	for i, r := range name {
		switch {
		case r >= 'A' && r <= 'Z', r >= 'a' && r <= 'z', r >= '0' && r <= '9' && i > 0:
		case (r == '.' || r == '_' || r == '-') && i > 0:
		default:
			return false
		}
	}
	return true
}

func cutConfig(entry []byte) (key, val string, ok bool) {
	nl := bytes.IndexByte(entry, '\n')
	if nl < 0 {
		return string(entry), "", false
	}
	return string(entry[:nl]), string(entry[nl+1:]), true
}

func splitConfigKey(key string) (section, subsection, name string, ok bool) {
	i := strings.IndexByte(key, '.')
	j := strings.LastIndexByte(key, '.')
	if i <= 0 || j < i || j == len(key)-1 {
		return "", "", "", false
	}
	section = key[:i]
	if i == j {
		return section, "", key[i+1:], true
	}
	return section, key[i+1 : j], key[j+1:], true
}

func lsRemoteMap(remote string) (map[string]string, error) {
	out, code, err := git("ls-remote", "--", remote)
	if err != nil || code != 0 {
		return nil, unsupported{"ls-remote"}
	}
	m := map[string]string{}
	text := strings.TrimSuffix(string(out), "\n")
	if text == "" {
		return m, nil
	}
	for _, line := range strings.Split(text, "\n") {
		oid, ref, ok := strings.Cut(line, "\t")
		if !ok || (len(oid) != 40 && len(oid) != 64) {
			return nil, unsupported{"ls-remote inesperado"}
		}
		if prev, exists := m[ref]; exists && prev != oid {
			return nil, unsupported{"ls-remote duplicado"}
		}
		m[ref] = oid
	}
	return m, nil
}

func revIn(tmp, objects, rev string) (string, error) {
	cmd := exec.Command("git", "--git-dir="+filepath.ToSlash(tmp), "rev-parse", "--verify", "--quiet", rev)
	cmd.Env = append(os.Environ(), "GIT_OBJECT_DIRECTORY="+objects)
	out, err := cmd.Output()
	if err != nil {
		return "", err
	}
	return strings.TrimRight(string(out), "\n"), nil
}

func gitSilent(env []string, args ...string) error {
	cmd := exec.Command("git", args...)
	if env != nil {
		cmd.Env = append(os.Environ(), env...)
	}
	cmd.Stdout, cmd.Stderr = io.Discard, io.Discard
	return cmd.Run()
}

func copyRefStore(srcGit, dstGit string) error {
	srcRefs := filepath.Join(srcGit, "refs")
	dstRefs := filepath.Join(dstGit, "refs")
	err := filepath.Walk(srcRefs, func(path string, info os.FileInfo, err error) error {
		if err != nil {
			return err
		}
		if info.Mode()&os.ModeSymlink != 0 {
			return errors.New("symlink")
		}
		rel, err := filepath.Rel(srcRefs, path)
		if err != nil {
			return err
		}
		target := filepath.Join(dstRefs, rel)
		if info.IsDir() {
			return os.MkdirAll(target, 0o777)
		}
		if !info.Mode().IsRegular() {
			return errors.New("ref no regular")
		}
		return copyFile(path, target)
	})
	if err != nil {
		return err
	}
	packed := filepath.Join(srcGit, "packed-refs")
	st, err := os.Lstat(packed)
	if err != nil {
		if os.IsNotExist(err) {
			return nil
		}
		return err
	}
	if st.Mode()&os.ModeSymlink != 0 || !st.Mode().IsRegular() {
		return errors.New("packed-refs")
	}
	return copyFile(packed, filepath.Join(dstGit, "packed-refs"))
}

func dirNonEmpty(path string) bool {
	ents, err := os.ReadDir(path)
	return err == nil && len(ents) > 0
}

func samePath(a, b string) bool {
	a, b = filepath.Clean(a), filepath.Clean(b)
	if os.PathSeparator == '\\' {
		return strings.EqualFold(a, b)
	}
	return a == b
}

// removeTree borra el gitdir temporal. En Windows los packs quedan sólo
// lectura y el primer RemoveAll puede fallar.
func removeTree(path string) {
	if os.RemoveAll(path) == nil {
		return
	}
	_ = filepath.Walk(path, func(p string, info os.FileInfo, err error) error {
		if err == nil {
			_ = os.Chmod(p, 0o700)
		}
		return nil
	})
	_ = os.RemoveAll(path)
}
