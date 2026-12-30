package suite

import (
	"crypto/sha256"
	"fmt"
	"path"
	"strings"
	"testing"
)

func TestCommentsImages(t *testing.T) {
	// Only the signature matters to the CLI: the rest of the bytes tell the
	// images apart.
	images := map[string]string{
		"red.png":    "\x89PNG\r\n\x1a\nred pixel",
		"blue.png":   "\x89PNG\r\n\x1a\nblue pixel",
		"photo.jpeg": "\xff\xd8\xff\xe0photo",
		"clip.gif":   "GIF89aanimation",
		"frame.webp": "RIFF\x00\x00\x00\x00WEBPVP8 frame",
		"vector.svg": `<svg xmlns="http://www.w3.org/2000/svg"/>`,
		"notes.png":  "plain text",
	}
	// stored is the name that the CLI gives an image: the SHA-256 of its bytes.
	stored := func(name, extension string) string {
		return fmt.Sprintf("assets/%x.%s", sha256.Sum256([]byte(images[name])), extension)
	}
	red, blue := stored("red.png", "png"), stored("blue.png", "png")
	test := func(name string, mode string, fn func(*commented)) {
		comments(t, name, func(r *commented) {
			for file, body := range images {
				r.write(r.tmp+"/"+file, body)
			}
			if mode != "" {
				r.start(mode)
			}
			fn(r)
		})
	}
	attach := func(r *commented, files ...string) []string {
		var args []string
		for _, file := range files {
			args = append(args, "--attach", r.tmp+"/"+file)
		}
		return args
	}
	endsWith := func(r *commented, file, want string) {
		r.Helper()
		if body := r.read(file); !strings.HasSuffix(body, "\n"+want) {
			r.Fatalf("%s should end with:\n%s\nand has:\n%s", file, want, body)
		}
	}

	test("comments add --attach stores each image next to the document and shows it after the text", "whole", func(r *commented) {
		r.add("local", "See both captures.", attach(r, "red.png", "blue.png")...)
		r.refresh()
		r.file(path.Dir(r.local)+"/"+red, images["red.png"])
		r.file(path.Dir(r.local)+"/"+blue, images["blue.png"])
		endsWith(r, r.local, "See both captures.\n\n![red]("+red+")\n\n![blue]("+blue+")\n")
	})

	test("comments add --attach takes an image without text, and the same image twice once", "whole", func(r *commented) {
		r.add("shared", "", attach(r, "red.png", "red.png")...)
		r.refresh()
		endsWith(r, r.shared, "![red]("+red+")\n")
		r.equal(strings.Count(r.read(r.shared), "assets/"), 1)
		r.equal("assets/"+r.names(path.Dir(r.shared)+"/assets"), red)
	})

	test("comments add --attach recognizes PNG JPEG GIF and WebP by their bytes", "whole", func(r *commented) {
		r.add("local", "Formats.", attach(r, "photo.jpeg", "clip.gif", "frame.webp")...)
		r.refresh()
		endsWith(r, r.local, "![photo]("+stored("photo.jpeg", "jpg")+")\n\n![clip]("+stored("clip.gif", "gif")+
			")\n\n![frame]("+stored("frame.webp", "webp")+")\n")
	})

	test("comments add --attach refuses what is not an image before writing anything", "whole", func(r *commented) {
		r.add("local", "Kept.")
		r.refresh()
		kept := r.read(r.local)
		refused := func(message string, args ...string) {
			r.Helper()
			r.comments(append([]string{"add", "--document", "local", "--text", "Refused."}, args...)...).failsWith(1, message)
			r.file(r.local, kept)
			r.absent(path.Dir(r.local) + "/assets")
		}
		for _, file := range []string{"notes.png", "vector.svg", "missing.png"} {
			refused(file, attach(r, "red.png", file)...)
		}
		r.write(r.tmp+"/huge.png", images["red.png"]+strings.Repeat("\x00", 5242881-len(images["red.png"])))
		refused("larger than 5 MiB", attach(r, "huge.png")...)
		refused("--attach requires a nonempty value", "--attach", "")
	})

	test("comments add --attach keeps the text of the image name out of the Markdown syntax", "whole", func(r *commented) {
		r.write(r.tmp+"/a](b) [c.png", images["red.png"])
		r.add("local", "Odd name.", attach(r, "a](b) [c.png")...)
		r.refresh()
		endsWith(r, r.local, "![a b c]("+red+")\n")
	})

	test("finish stages the images that Shared shows, and only those", "whole", func(r *commented) {
		r.add("local", "Private capture.", attach(r, "blue.png")...)
		r.add("shared", "Shared capture.", attach(r, "red.png")...)
		r.review("finish").ok()
		r.equal(r.git("diff", "--cached", "--name-only"), ".review/"+red+"\n.review/comments.md")
		r.file(".review/"+red, images["red.png"])
		r.equal(r.tryGit("show", ":.review/"+red).ok().stdout, images["red.png"])
		r.contains(r.read(".review/comments.md"), "![red]("+red+")")
	})

	test("finish --abort takes the delivered images back with the Shared", "whole", func(r *commented) {
		r.add("shared", "Shared capture.", attach(r, "red.png")...)
		r.review("finish").ok()
		r.review("finish", "--abort").ok()
		r.equal(r.git("symbolic-ref", "--short", "HEAD"), "review/feature/comments")
		r.absent(".review/assets")
		r.equal(r.git("ls-files", "--", ".review/assets"), "")
		r.refresh()
		r.file(path.Dir(r.shared)+"/"+red, images["red.png"])
	})

	test("finish --workspace puts the images in the tree it hands over", "whole", func(r *commented) {
		r.add("shared", "Shared capture.", attach(r, "red.png")...)
		output := r.at(r.tmp + "/out")
		r.review("finish", "--workspace", output.dir).ok()
		output.file(".review/"+red, images["red.png"])
		r.equal(output.git("ls-files", "--", ".review/assets"), ".review/"+red)
	})

	test("a review of a branch whose Shared shows images brings them to the session", "", func(r *commented) {
		r.git("switch", "--quiet", "feature/comments")
		r.write(".review/"+red, images["red.png"])
		r.write(".review/comments.md", "# Comments\n\n## 1. General\n\nAuthor capture.\n\n![red]("+red+")\n")
		r.git("add", ".review")
		r.git("commit", "--quiet", "-m", "author comments")
		r.git("switch", "--quiet", "main")
		r.start("whole")
		r.refresh()
		r.contains(r.read(r.shared), "![red]("+red+")")
		r.file(path.Dir(r.shared)+"/"+red, images["red.png"])
	})

	test("a closed comparison keeps the images of its notes in the result", "compare", func(r *commented) {
		r.add("local", "Compare capture.", attach(r, "red.png")...)
		r.review("abort").ok()
		r.refresh()
		r.contains(r.local, "/review-comments/results/")
		r.contains(r.read(r.local), "![red]("+red+")")
		r.file(path.Dir(r.local)+"/"+red, images["red.png"])
	})
}
