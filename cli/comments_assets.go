package main

// comments_assets.go: the images of the comments. An image lives next to the
// document that shows it, in assets/<sha256>.<ext>, and the Markdown names it
// with that relative path: the preview of any editor finds it, in the session
// and in the delivered .review/comments.md alike. The name is the hash of the
// bytes, so a file is never rewritten with other content, writing it twice
// writes the same thing, and two documents can carry the same image without
// agreeing on anything. Whoever copies a document copies the images it names.

import (
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"os"
	"path/filepath"
	"regexp"
	"strings"
)

// maxAttachment is the size of the largest image a comment takes.
const maxAttachment = 5 << 20

const assetsDir = "assets"

// assetRef finds the images that a document shows. Only names that this
// command could have written count: anything else is prose.
var assetRef = regexp.MustCompile(`\]\(assets/([0-9a-f]{64}\.(?:png|jpg|gif|webp))\)`)

var assetName = regexp.MustCompile(`^[0-9a-f]{64}\.(?:png|jpg|gif|webp)$`)

// attachment is an image read from the file system, before it is stored.
type attachment struct {
	name string // <sha256>.<ext>
	alt  string
	data []byte
}

// imageExt recognizes the formats that every client can show without running
// anything. SVG stays out: it can carry scripts.
func imageExt(data []byte) string {
	switch {
	case bytes.HasPrefix(data, []byte("\x89PNG\r\n\x1a\n")):
		return "png"
	case bytes.HasPrefix(data, []byte{0xff, 0xd8, 0xff}):
		return "jpg"
	case bytes.HasPrefix(data, []byte("GIF87a")), bytes.HasPrefix(data, []byte("GIF89a")):
		return "gif"
	case len(data) >= 12 && bytes.HasPrefix(data, []byte("RIFF")) && string(data[8:12]) == "WEBP":
		return "webp"
	}
	return ""
}

// readAttachments reads and checks every image before anything is written.
func readAttachments(paths []string) ([]attachment, error) {
	var out []attachment
	seen := map[string]bool{}
	for _, path := range paths {
		st, err := os.Stat(path)
		if err != nil || !st.Mode().IsRegular() {
			return nil, addErr(1, "could not read the image %s", path)
		}
		if st.Size() > maxAttachment {
			return nil, addErr(1, "the image %s is larger than 5 MiB", path)
		}
		data, err := os.ReadFile(path)
		if err != nil {
			return nil, addErr(1, "could not read the image %s", path)
		}
		if len(data) > maxAttachment {
			return nil, addErr(1, "the image %s is larger than 5 MiB", path)
		}
		ext := imageExt(data)
		if ext == "" {
			return nil, addErr(1, "the image %s is not PNG, JPEG, GIF or WebP", path)
		}
		sum := sha256.Sum256(data)
		name := hex.EncodeToString(sum[:]) + "." + ext
		if seen[name] {
			continue
		}
		seen[name] = true
		out = append(out, attachment{name: name, alt: altText(path), data: data})
	}
	return out, nil
}

// altText is the name of the file without its extension, with nothing that
// could close the Markdown of the image.
func altText(path string) string {
	base := filepath.Base(path)
	base = strings.TrimSuffix(base, filepath.Ext(base))
	var b strings.Builder
	for _, r := range base {
		if b.Len() >= 80 {
			break
		}
		switch {
		case r < 0x20 || r == 0x7f:
		case strings.ContainsRune(`[]()\<>!*_`+"`", r):
			b.WriteRune(' ')
		default:
			b.WriteRune(r)
		}
	}
	alt := strings.Join(strings.Fields(b.String()), " ")
	if alt == "" {
		return "image"
	}
	return alt
}

// attachmentMarkdown is what the comment gets after its text: one image per
// paragraph, so that no renderer joins them with the prose.
func attachmentMarkdown(text []byte, atts []attachment) []byte {
	if len(atts) == 0 {
		return text
	}
	out := bytes.TrimRight(text, " \t\r\n")
	var b bytes.Buffer
	b.Write(out)
	for i, a := range atts {
		if b.Len() > 0 || i > 0 {
			b.WriteString("\n\n")
		}
		b.WriteString("![" + a.alt + "](" + assetsDir + "/" + a.name + ")")
	}
	b.WriteString("\n")
	return b.Bytes()
}

// writeAssets leaves the images in dir/assets. A file that is already there
// with the right bytes stays as it is.
func writeAssets(dir string, atts []attachment) error {
	if len(atts) == 0 {
		return nil
	}
	target := dir + "/" + assetsDir
	if err := ensureAssetsDir(target); err != nil {
		return err
	}
	for _, a := range atts {
		if err := writeAsset(target, a.name, a.data); err != nil {
			return err
		}
	}
	return nil
}

func ensureAssetsDir(target string) error {
	if st, err := os.Lstat(target); err == nil {
		if !st.IsDir() {
			return unsafeComments(target)
		}
		return nil
	}
	if err := os.Mkdir(target, 0o777); err != nil && !os.IsExist(err) {
		return addErr(1, "could not create %s", target)
	}
	return nil
}

// writeAsset writes one image through a sibling file, so that a reader never
// sees half of it.
func writeAsset(target, name string, data []byte) error {
	path := target + "/" + name
	if assetIntact(path) {
		return nil
	}
	if existsOrLink(path) {
		if st, err := os.Lstat(path); err != nil || !st.Mode().IsRegular() {
			return unsafeComments(path)
		}
	}
	tmp, err := createTemp(path + ".candidate")
	if err != nil {
		return addErr(1, "could not write the image %s", path)
	}
	if err := os.WriteFile(tmp, data, 0o666); err != nil {
		_ = os.Remove(tmp)
		return addErr(1, "could not write the image %s", path)
	}
	if err := renameFile(tmp, path); err != nil {
		_ = os.Remove(tmp)
		return addErr(1, "could not write the image %s", path)
	}
	return nil
}

// assetIntact: the file is regular and its bytes are the ones its name says.
func assetIntact(path string) bool {
	st, err := os.Lstat(path)
	if err != nil || !st.Mode().IsRegular() || st.Size() > maxAttachment {
		return false
	}
	data, err := os.ReadFile(path)
	if err != nil {
		return false
	}
	return assetMatches(filepath.Base(path), data)
}

func assetMatches(name string, data []byte) bool {
	if !assetName.MatchString(name) || len(data) > maxAttachment {
		return false
	}
	sum := sha256.Sum256(data)
	hash, ext, _ := strings.Cut(name, ".")
	return hex.EncodeToString(sum[:]) == hash && imageExt(data) == ext
}

// assetNames are the images that a document shows, each once.
func assetNames(doc []byte) []string {
	seen := map[string]bool{}
	var out []string
	for _, m := range assetRef.FindAllSubmatch(doc, -1) {
		if name := string(m[1]); !seen[name] {
			seen[name] = true
			out = append(out, name)
		}
	}
	return out
}

// carryAssets copies to the directory of dst the images that the document at
// src shows. An image that src no longer has stays missing: the prose is what
// must not be lost, and a missing image only shows as missing.
func carryAssets(src, dst string) error {
	doc, err := os.ReadFile(src)
	if err != nil {
		return nil
	}
	return carryAssetsOf(doc, filepath.Dir(src), filepath.Dir(dst))
}

func carryAssetsOf(doc []byte, srcDir, dstDir string) error {
	names := assetNames(doc)
	if len(names) == 0 || filepath.Clean(srcDir) == filepath.Clean(dstDir) {
		return nil
	}
	target := dstDir + "/" + assetsDir
	made := false
	for _, name := range names {
		data, err := os.ReadFile(srcDir + "/" + assetsDir + "/" + name)
		if err != nil || !assetMatches(name, data) {
			continue
		}
		if !made {
			if err := ensureAssetsDir(target); err != nil {
				return err
			}
			made = true
		}
		if err := writeAsset(target, name, data); err != nil {
			return err
		}
	}
	return nil
}

// importTipAssets copies the images that the Shared of a commit shows from
// .review/assets of that commit. One process reads all of them.
func importTipAssets(rev string, doc []byte, dstDir string) error {
	names := assetNames(doc)
	if len(names) == 0 {
		return nil
	}
	var in strings.Builder
	for _, name := range names {
		in.WriteString(rev + ":.review/" + assetsDir + "/" + name + "\n")
	}
	cmd := gitCmd("cat-file", "--batch")
	cmd.Stdin = strings.NewReader(in.String())
	out, err := cmd.Output()
	if err != nil {
		return nil
	}
	made := false
	for _, name := range names {
		header, rest, ok := bytes.Cut(out, []byte{'\n'})
		if !ok {
			return nil
		}
		out = rest
		fields := strings.Fields(string(header))
		if len(fields) != 3 || fields[1] != "blob" {
			continue // missing: a commit without the image
		}
		size := 0
		for _, c := range fields[2] {
			if c < '0' || c > '9' {
				return nil
			}
			size = size*10 + int(c-'0')
		}
		if size+1 > len(out) {
			return nil
		}
		data := out[:size]
		out = out[size+1:]
		if !assetMatches(name, data) {
			continue
		}
		if !made {
			if err := ensureAssetsDir(dstDir + "/" + assetsDir); err != nil {
				return err
			}
			made = true
		}
		if err := writeAsset(dstDir+"/"+assetsDir, name, data); err != nil {
			return err
		}
	}
	return nil
}

// sharedAsset is an image that a delivered Shared shows: where the session has
// it and the blob that the branch gets.
type sharedAsset struct {
	name, path, blob string
}

// sharedAssets stores in the repository the images that the Shared of a
// session shows. An image that the session does not have is left out: the
// delivered document then shows it as missing, as the session did.
func sharedAssets(ccDir string, doc []byte) ([]sharedAsset, error) {
	var out []sharedAsset
	var paths strings.Builder
	for _, name := range assetNames(doc) {
		path := filepath.ToSlash(ccDir + "/" + assetsDir + "/" + name)
		if !assetIntact(path) {
			continue
		}
		out = append(out, sharedAsset{name: name, path: path})
		paths.WriteString(path + "\n")
	}
	if len(out) == 0 {
		return nil, nil
	}
	cmd := gitCmd("hash-object", "-w", "--no-filters", "--stdin-paths")
	cmd.Stdin = strings.NewReader(paths.String())
	raw, err := cmd.Output()
	if err != nil {
		return nil, stopMsg("could not store the images of the Shared comments")
	}
	blobs := strings.Fields(string(raw))
	if len(blobs) != len(out) {
		return nil, stopMsg("could not store the images of the Shared comments")
	}
	for i := range out {
		out[i].blob = blobs[i]
	}
	return out, nil
}

// indexAssets adds the images to the index that env names, or to the one of
// the checkout without env.
func indexAssets(env []string, assets []sharedAsset) error {
	if len(assets) == 0 {
		return nil
	}
	var info strings.Builder
	for _, a := range assets {
		info.WriteString("100644 " + a.blob + "\t.review/" + assetsDir + "/" + a.name + "\n")
	}
	cmd := gitCmd("update-index", "--add", "--index-info")
	cmd.Env = append(os.Environ(), env...)
	cmd.Stdin = strings.NewReader(info.String())
	if err := cmd.Run(); err != nil {
		return stopMsg("could not stage the images of the Shared comments")
	}
	return nil
}

// placeAssets writes the images in .review/assets of the checkout. A file that
// is there with other bytes is someone's work: it is never replaced.
func placeAssets(top string, assets []sharedAsset) error {
	if len(assets) == 0 {
		return nil
	}
	target := top + "/.review/" + assetsDir
	if err := ensureAssetsDir(target); err != nil {
		return err
	}
	for _, a := range assets {
		dest := target + "/" + a.name
		if assetIntact(dest) {
			continue
		}
		if existsOrLink(dest) {
			return stopMsg("Shared image destination changed: " + dest)
		}
		data, err := os.ReadFile(a.path)
		if err != nil || !assetMatches(a.name, data) {
			return stopMsg("could not read the Shared image " + a.path)
		}
		if err := writeAsset(target, a.name, data); err != nil {
			return err
		}
	}
	return nil
}
