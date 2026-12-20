package domain

// The images of a comment. The CLI stores each one next to the document, in
// assets/<sha256>.<ext>, and the Markdown names it with that relative path.
// The terminal checks a path the same way the CLI will, so that a refusal
// shows in the form instead of after the save.

import (
	"bytes"
	"io"
	"os"
)

const CommentImageMaxBytes = 5 << 20

// CommentImageKind recognizes the four formats by their signature. SVG stays
// out: it can carry scripts.
func CommentImageKind(data []byte) string {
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

// CommentImageRefusal is why the CLI would refuse the file at path, or "".
func CommentImageRefusal(path string) string {
	st, err := os.Stat(path)
	if err != nil || !st.Mode().IsRegular() {
		return CommentsImageUnsupported
	}
	if st.Size() > CommentImageMaxBytes {
		return CommentsImageTooLarge
	}
	f, err := os.Open(path)
	if err != nil {
		return CommentsImageUnsupported
	}
	defer f.Close()
	head := make([]byte, 12)
	n, _ := io.ReadFull(f, head)
	if CommentImageKind(head[:n]) == "" {
		return CommentsImageUnsupported
	}
	return ""
}
