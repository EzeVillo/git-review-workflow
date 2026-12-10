package main

// start_net.go: el fetch de `review_view_start` para el caso común.
//
// El shell abre un gitdir temporal, copia las refs y hace el fetch ahí, con
// los objetos en el almacén real. Acá se hace lo mismo sólo cuando el remoto
// tiene una sola url y el refspec estándar de un clone
// (+refs/heads/*:refs/remotes/<remoto>/*). Todo lo demás —Git viejo, shallow,
// reemplazos, worktree enlazado, refspecs raros— vuelve al shell antes de
// tocar una ref del repo. Los submódulos se traen como en review_view_open: la
// vista lleva el árbol de trabajo, una copia del índice y, en modules/,
// gitfiles a los gitdirs reales, y sus overrides sólo aplican a su gitdir. El directorio temporal vive fuera del
// árbol de trabajo y se borra siempre: no queda FETCH_HEAD ni refs/remotes.

import (
	"bytes"
	"errors"
	"io"
	"os"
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
	top, err := viewSubmodules(gitdir, tmp)
	if err != nil {
		return "", "", err
	}
	include, err := viewOverrides(tmp)
	if err != nil {
		return "", "", err
	}
	args := []string{"--git-dir=" + filepath.ToSlash(tmp)}
	if top != "" {
		args = append(args, "--work-tree="+top)
	}
	args = append(args, "-c", "include.path="+include, "fetch", "--quiet", "--", remote)
	if err := gitSilent([]string{"GIT_OBJECT_DIRECTORY=" + objects}, args...); err != nil {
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
	cmd := gitCmd("fetch", "-h")
	out, _ := cmd.CombinedOutput()
	return bytes.Contains(out, []byte("write-fetch-head"))
}

// viewSubmodules prepara lo que el fetch recursivo necesita para encontrar
// los submódulos desde la vista, como review_view_open: el árbol de trabajo
// (los poblados se abren por su .git), el índice (los gitlinks del índice) y
// modules/ con un gitfile por cada gitdir real (los que no tienen checkout).
// Devuelve el toplevel, o "" en un repo sin árbol de trabajo.
func viewSubmodules(gitdir, tmp string) (string, error) {
	top, code, err := gitOut("rev-parse", "--show-toplevel")
	if err != nil || code != 0 {
		top = ""
	}
	index := filepath.Join(gitdir, "index")
	if st, err := os.Lstat(index); err == nil {
		if !st.Mode().IsRegular() {
			return "", unsupported{"índice no regular"}
		}
		if err := copyFile(index, filepath.Join(tmp, "index")); err != nil {
			return "", unsupported{"índice de la vista"}
		}
	}
	modules := filepath.Join(gitdir, "modules")
	if st, err := os.Stat(modules); err == nil && st.IsDir() {
		if err := viewModules(modules, filepath.Join(tmp, "modules")); err != nil {
			return "", unsupported{"modules de la vista"}
		}
	}
	return top, nil
}

// viewModules es review_view_modules: un nombre puede tener carpetas, así que
// baja hasta un repositorio (HEAD y config) y no entra en su almacén.
func viewModules(src, dst string) error {
	if err := os.MkdirAll(dst, 0o777); err != nil {
		return err
	}
	ents, err := os.ReadDir(src)
	if err != nil {
		return err
	}
	for _, e := range ents {
		path := filepath.Join(src, e.Name())
		st, err := os.Stat(path)
		if err != nil || !st.IsDir() {
			continue
		}
		target := filepath.Join(dst, e.Name())
		if isRegular(filepath.Join(path, "HEAD")) && isRegular(filepath.Join(path, "config")) {
			real, err := filepath.EvalSymlinks(path)
			if err != nil {
				return err
			}
			real, err = filepath.Abs(real)
			if err != nil {
				return err
			}
			if err := os.WriteFile(target, []byte("gitdir: "+filepath.ToSlash(real)+"\n"), 0o666); err != nil {
				return err
			}
			continue
		}
		if err := viewModules(path, target); err != nil {
			return err
		}
	}
	return nil
}

// indexGitlink adelanta el rechazo de guardCheckout a un gitlink del índice.
func indexGitlink() error {
	out, code, err := git("--no-literal-pathspecs", "ls-files", "--stage", "-z", "--", ":/")
	if err != nil || code != 0 {
		return unsupported{"ls-files --stage"}
	}
	for _, rec := range zRecords(out) {
		if strings.HasPrefix(rec, "160000 ") {
			return unsupported{"submódulo en el índice"}
		}
	}
	return nil
}

// viewOverrides escribe los overrides de la vista y un archivo para
// include.path que sólo los aplica cuando el gitdir es el de la vista. Un -c
// llega a cada fetch de submódulo: así sus hooks, su gc y sus reflogs quedan
// como en el shell (review_view_open y review_view_config_include).
func viewOverrides(tmp string) (string, error) {
	// Vacío a propósito: git init deja ejemplos en hooks/ y el shell apunta a
	// un directorio sin scripts.
	hooksDir := filepath.Join(tmp, "empty-hooks")
	if err := os.MkdirAll(hooksDir, 0o777); err != nil {
		return "", unsupported{"hooks de la vista"}
	}
	viewGitdir, _, err := gitOut("--git-dir="+filepath.ToSlash(tmp), "rev-parse", "--absolute-git-dir")
	if err != nil || viewGitdir == "" {
		return "", unsupported{"gitdir de la vista"}
	}
	overrides := filepath.ToSlash(filepath.Join(tmp, "view-overrides"))
	body := "[core]\n\thooksPath = " + configQuote(filepath.ToSlash(hooksDir)) +
		"\n\tlogAllRefUpdates = false\n[gc]\n\tauto = 0\n[maintenance]\n\tauto = false\n[fetch]\n\twriteCommitGraph = false\n"
	if err := os.WriteFile(overrides, []byte(body), 0o666); err != nil {
		return "", unsupported{"overrides de la vista"}
	}
	include := filepath.ToSlash(filepath.Join(tmp, "view-command"))
	body = "[includeIf " + configQuote("gitdir:"+globEscape(viewGitdir)) + "]\n\tpath = " + configQuote(overrides) + "\n"
	if err := os.WriteFile(include, []byte(body), 0o666); err != nil {
		return "", unsupported{"include de la vista"}
	}
	return include, nil
}

// globEscape: Git trata la condición gitdir: como un glob, aun para una ruta
// exacta.
func globEscape(s string) string {
	var b strings.Builder
	for _, r := range s {
		switch r {
		case '[', ']', '?', '*', '\\':
			b.WriteByte('\\')
		}
		b.WriteRune(r)
	}
	return b.String()
}

func configQuote(s string) string {
	var b strings.Builder
	b.WriteByte('"')
	for _, r := range s {
		switch r {
		case '\\', '"':
			b.WriteByte('\\')
			b.WriteRune(r)
		case '\n':
			b.WriteString("\\n")
		case '\t':
			b.WriteString("\\t")
		default:
			b.WriteRune(r)
		}
	}
	b.WriteByte('"')
	return b.String()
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
		// protocol.*, submodule.* y fetch.recurseSubmodules se leen igual en
		// la vista: el config local se copia y el global y el de sistema son
		// los mismos archivos para los dos gitdirs.
		switch lsec {
		case "include", "includeif", "url", "extensions", "transfer":
			return "", unsupported{"config " + lsec}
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
	cmd := gitCmd("--git-dir="+filepath.ToSlash(tmp), "rev-parse", "--verify", "--quiet", rev)
	cmd.Env = append(os.Environ(), "GIT_OBJECT_DIRECTORY="+objects)
	out, err := cmd.Output()
	if err != nil {
		return "", err
	}
	return strings.TrimRight(string(out), "\n"), nil
}

func gitSilent(env []string, args ...string) error {
	cmd := gitCmd(args...)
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
