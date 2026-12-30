package suite

import (
	"strconv"
	"strings"
	"testing"
)

// What a comment was written about, recovered from the Git objects it names.

const (
	notReproducible = "error: comment has no reproducible historical range"
	historyMissing  = "error: historical revision or content not found"
	commentStale    = "error: comments document is stale"
)

// withMetadata is a document of one comment with these metadata lines.
func withMetadata(heading string, fields ...string) string {
	return "## " + heading + "\n<!-- git-review-comment v1\n" + strings.Join(fields, "\n") + "\n-->\n"
}

func (r *commented) tree(revision string) string {
	r.Helper()
	return r.git("rev-parse", revision+"^{tree}")
}

// diff asks for the recipe of one comment.
func (r *commented) diff(document, entry string, args ...string) *result {
	r.Helper()
	return r.comments(append([]string{"diff", "--document", document, "--entry", entry, "--porcelain"}, args...)...)
}

// lose deletes an object from the repository.
func (r *commented) lose(object string) {
	r.Helper()
	path := ".git/objects/" + object[:2] + "/" + object[2:]
	r.present(path)
	r.remove(path)
}

func TestCommentsHistory(t *testing.T) {
	observed := func(name string, fn func(*commented)) {
		commentsIn(t, "comments "+name, func(r *commented) {
			r.add("local", "Observe H1.", "--path", "sample.txt", "--side", "head", "--start-line", "2", "--end-line", "2")
			r.refresh()
			fn(r)
		})
	}

	observed("historical recipe resolves original immutable trees blobs and coordinates", func(r *commented) {
		before := r.snapshot()
		r.diff("local", "1").prints("comment-diff\t1\t" + r.tree(r.base) + "\t" + r.tree(r.tip) +
			"\ncomment-blob\tsample.txt\tbase\tpresent\t" + r.git("rev-parse", r.base+":sample.txt") +
			"\ncomment-blob\tsample.txt\thead\tpresent\t" + r.git("rev-parse", r.tip+":sample.txt") +
			"\ncomment-location\t1\thead\t2\t2")
		r.unchanged(before)
	})

	observed("historical diff still opens original code after current file deletion", func(r *commented) {
		r.remove("sample.txt")
		before := r.snapshot()
		want := r.git("--no-pager", "diff", "--no-ext-diff", "--no-textconv", r.base, r.tip, "--", ":(literal)sample.txt")
		r.contains(want, "\n+changed\n")
		r.comments("diff", "--document", "local", "--entry", "1").prints(want)
		r.unchanged(before)
	})

	observed("historical selection rejects a stale revision even with the same visible number", func(r *commented) {
		revision := r.blob(r.local)
		r.appendTo(r.local, "\n## 1. Duplicate number\nOther body\n")
		before := r.snapshot()
		r.diff("local", "1", "--expect-document", revision).fails(4, commentStale)
		r.unchanged(before)
	})

	observed("historical missing object returns five without partial recipe or HEAD fallback", func(r *commented) {
		r.write(r.local, withMetadata("8. Missing", "base "+contextOne, "head "+r.tip))
		before := r.snapshot()
		r.diff("local", "1").fails(5, historyMissing)
		r.unchanged(before)
	})

	observed("historical manual entry never substitutes the current range", func(r *commented) {
		r.write(r.local, "## 1. Manual\nNo references.\n")
		before := r.snapshot()
		r.comments("diff", "--document", "local", "--entry", "1").fails(5, notReproducible)
		r.unchanged(before)
	})

	observed("historical general recipe rejects a missing tree even when its commit survives", func(r *commented) {
		r.write(r.local, withMetadata("1. General", "base "+r.base, "head "+r.tip))
		r.lose(r.tree(r.tip))
		before := r.snapshot()
		r.diff("local", "1").fails(5, historyMissing)
		r.unchanged(before)
	})

	observed("two historical pairs survive renumber a later commit another branch and current file deletion", func(r *commented) {
		blob := r.gitIn("first\nchanged again\nthird\n", "hash-object", "-w", "--stdin")
		index := r.at(".")
		index.setenv("GIT_INDEX_FILE", r.tmp+"/fixture-index")
		index.git("read-tree", r.tip+"^{tree}")
		index.git("update-index", "--cacheinfo", "100644,"+blob+",sample.txt")
		tree := index.git("write-tree")
		second := r.git("commit-tree", tree, "-p", r.tip, "-m", "Historical second pair fixture")
		r.add("local", "Observe H2.", "--base", r.tip, "--head", second, "--path", "sample.txt", "--side", "head", "--start-line", "2", "--end-line", "2")
		// Repeat the visible numbers on purpose, then use physical ordinals after
		// the real renumber. The expected trees come from the fixture, never HEAD.
		r.write(r.local, strings.Replace(r.read(r.local), "\n## 1.", "\n## 9.", 1))
		r.write(r.local, strings.Replace(r.read(r.local), "\n## 2.", "\n## 9.", 1))
		r.comments("renumber", "--document", "local").clean()
		r.review("finish").ok()
		r.git("switch", "--quiet", "-c", "historical-reader")
		r.write("sample.txt", "H3 is unrelated to both observations.\n")
		r.git("add", "sample.txt")
		r.git("commit", "--quiet", "-m", "H3")
		r.remove("sample.txt")
		before := r.snapshot()
		for ordinal, trees := range sorted(map[string]string{
			"1": r.tree(r.base) + "\t" + r.tree(r.tip),
			"2": r.tree(r.tip) + "\t" + tree,
		}) {
			r.equal(r.diff("local", ordinal).clean().rows("comment-diff"), "comment-diff\t"+ordinal+"\t"+trees)
		}
		r.unchanged(before)
	})

	commentsIn(t, "comments general recipe consists only of the full captured range without an invented file", func(r *commented) {
		r.add("local", "Question about the entire change.")
		before := r.snapshot()
		r.diff("local", "1").prints("comment-diff\t1\t" + r.tree(r.base) + "\t" + r.tree(r.tip))
		r.unchanged(before)
	})

	commentsIn(t, "comments retained historical query after clean leaves another active review entirely unchanged", func(r *commented) {
		r.add("local", "Original historical observation.", "--path", "sample.txt")
		r.refresh()
		r.review("finish").ok()
		r.review("clean", "--keep-fixes", "feature/comments").ok()
		r.git("switch", "--quiet", "-c", "feature/other", "main")
		r.write("another.txt", "Another PR.\n")
		r.git("add", "another.txt")
		r.git("commit", "--quiet", "-m", "other")
		r.review("start", "--offline", "--no-walk", "feature/other").ok()
		r.appendTo("another.txt", "Unrelated dirty code.\n")
		before := r.snapshot()
		r.equal(r.diff("local", "1", "--context", r.context).clean().rows("comment-diff"),
			"comment-diff\t1\t"+r.tree(r.base)+"\t"+r.tree(r.tip))
		r.unchanged(before)
	})
}

func TestCommentsHistoryArgv(t *testing.T) {
	// Every git of the query goes through a wrapper that refuses to look for
	// commits, to use the network and to receive a range as one argument.
	const guarded = `[ "${GIT_NO_LAZY_FETCH:-}" = 1 ] || { printf 'lazy fetch guard missing\n' >&2; exit 84; }
case "$1" in log|rev-list|shortlog|range-diff|fetch|push) printf 'forbidden history operation\n' >&2; exit 85 ;; esac
for argument do
	case "$argument" in *..*) printf 'combined range argument forbidden\n' >&2; exit 86 ;; esac
done
if [ "$1" = --no-pager ] && [ "${2:-}" = diff ]; then printf '%s\n' "$@" >"$DIFF_ARGV"; fi
exec "$REAL_GIT" "$@"
`
	observed := func(name string, fn func(*commented)) {
		commentsIn(t, "comments historical "+name, func(r *commented) {
			r.add("local", "Historical tree pair.", "--base", r.tree(r.base), "--head", r.tree(r.tip), "--path", "sample.txt")
			r.setenv("DIFF_ARGV", r.tmp+"/diff-argv")
			fn(r)
		})
	}

	observed("human diff uses root literal paths and separate tree arguments from a deep cwd", func(r *commented) {
		want := "--no-pager\ndiff\n--no-ext-diff\n--no-textconv\n" + r.tree(r.base) + "\n" + r.tree(r.tip) + "\n--\n:(top,literal)sample.txt\n"
		deep := strings.TrimSuffix(strings.Repeat("deepdir/", 16), "/")
		r.mkdir(deep)
		r.wrapGit(guarded)
		res := r.at(deep).direct("comments", "diff", "--document", "local", "--entry", "1").clean()
		r.contains(res.stdout, "\n-second\n")
		r.contains(res.stdout, "\n+changed\n")
		r.file(r.tmp+"/diff-argv", want)
	})

	observed("diff disables configured external diff and text conversion", func(r *commented) {
		r.git("config", "diff.sample.textconv", "touch '"+r.tmp+"/textconv-ran'")
		r.write(".gitattributes", "sample.txt diff=sample\n")
		r.setenv("GIT_EXTERNAL_DIFF", "touch '"+r.tmp+"/external-diff-ran'")
		r.wrapGit(guarded)
		res := r.direct("comments", "diff", "--document", "local", "--entry", "1").clean()
		r.contains(res.stdout, "\n+changed\n")
		r.absent(r.tmp + "/textconv-ran")
		r.absent(r.tmp + "/external-diff-ran")
	})
}

func TestCommentsHistoryInvalid(t *testing.T) {
	for name, metadata := range map[string]func(r *commented) string{
		"manual prose without references never borrows the current capture range": func(*commented) string {
			return "No metadata."
		},
		"duplicate keys produce no usable partial reference": func(r *commented) string {
			return "<!-- git-review-comment v1\nbase " + r.base + "\nhead " + r.tip + "\nbase " + r.base + "\n-->"
		},
		"unknown metadata version produces no usable reference": func(*commented) string {
			return "<!-- git-review-comment v2\nhead future\n-->"
		},
		"incomplete object pair produces no usable reference": func(r *commented) string {
			return "<!-- git-review-comment v1\nbase " + r.base + "\n-->"
		},
		"invalid OID produces no usable reference": func(r *commented) string {
			return "<!-- git-review-comment v1\nbase unavailable\nhead " + r.tip + "\n-->"
		},
		"unversioned location without objects explicitly has no reproducible range": func(*commented) string {
			return "<!-- git-review-comment v1\nhead-path sample.txt\nside head\nstart 4\nend 4\nunversioned 1\n-->"
		},
	} {
		commentsWithLocal(t, "comments historical "+name, func(r *commented) {
			r.write(r.local, "## 9. Manual observation\n"+metadata(r)+"\nBody remains intact.\n")
			before := r.snapshot()
			r.diff("local", "1").fails(5, notReproducible)
			r.unchanged(before)
		})
	}

	commentsWithLocal(t, "comments historical unversioned objects show only Git content and never the dirty buffer", func(r *commented) {
		r.appendTo("sample.txt", "DIRTY BUFFER MUST NOT ENTER HISTORY\n")
		r.write(r.local, withMetadata("9. Unversioned observation", "base "+r.base, "head "+r.tip, "base-path sample.txt",
			"head-path sample.txt", "side head", "start 4", "end 4", "unversioned 1")+"Body.\n")
		before := r.snapshot()
		res := r.comments("diff", "--document", "local", "--entry", "1").ok()
		r.equal(res.err(), "note: the captured location was unversioned; this range shows only the recorded Git objects")
		r.contains(res.stdout, "\n+changed\n")
		r.lacks(res.stdout, "DIRTY BUFFER")
		r.unchanged(before)
	})
}

func TestCommentsHistoryMissing(t *testing.T) {
	missingBlob := func(name string, paths []string, args ...string) {
		commentsWithLocal(t, "comments historical "+name, func(r *commented) {
			body := withMetadata("1. Observation", append([]string{"base " + r.base, "head " + r.tip}, paths...)...)
			r.write(r.local, body)
			r.lose(r.git("rev-parse", r.tip+":sample.txt"))
			r.comments(append([]string{"diff", "--document", "local", "--entry", "1"}, args...)...).fails(5, historyMissing)
			r.file(r.local, body)
		})
	}
	missingBlob("general human diff maps a missing required blob to five with no partial output", nil)
	missingBlob("general recipe validates required blobs before emitting trees", nil, "--porcelain")
	missingBlob("file recipe does not turn a missing blob into an empty side",
		[]string{"base-path sample.txt", "head-path sample.txt"}, "--porcelain")

	comments(t, "comments real shallow clone does not fetch the missing historical parent", func(r *commented) {
		source := "file://" + r.work
		if !strings.HasPrefix(r.work, "/") {
			source = "file:///" + r.work
		}
		r.git("clone", "--quiet", "--depth", "1", "--branch", "feature/comments", source, r.tmp+"/shallow")
		r.cd(r.tmp + "/shallow")
		r.equal(r.git("rev-parse", "--is-shallow-repository"), "true")
		r.writeContext(contextOne)
		r.writeResult()
		r.write(r.result+"/local.md", withMetadata("1. General", "base "+r.base, "head "+r.tip))
		before := r.snapshot()
		r.wrapGit(`[ "$1" != fetch ] || : >"$REAL_GIT_FETCHED"
exec "$REAL_GIT" "$@"
`)
		r.setenv("REAL_GIT_FETCHED", r.tmp+"/fetched")
		r.direct("comments", "diff", "--context", r.context, "--document", "local", "--entry", "1", "--porcelain").fails(5, historyMissing)
		r.absent(r.tmp + "/fetched")
		r.unchanged(before)
	})
}

func TestCommentsHistoryPaths(t *testing.T) {
	commentsIn(t, "comments history keeps hostile UTF-8 and metacharacter paths literal and decodes only once", func(r *commented) {
		names := [][2]string{
			{"a space.txt", "a space.txt"}, {"acentó.txt", "acentó.txt"}, {"-leading.txt", "-leading.txt"}, {"wild*.txt", "wild*.txt"},
			{"quest?.txt", "quest?.txt"}, {"colon:name.txt", "colon:name.txt"}, {"percent%3E.txt", "percent%253E.txt"},
			{"greater>.txt", "greater%3E.txt"}, {"tick`$(oops).txt", "tick`$(oops).txt"}, {"percent%09.txt", "percent%2509.txt"},
		}
		// Build real Git history without checking out names that Win32 cannot
		// represent. The historical diff must support them on every host.
		commit := func(content, parent string) (string, string) {
			blob := r.gitIn(content, "hash-object", "-w", "--stdin")
			var listing strings.Builder
			for _, name := range names {
				listing.WriteString("100644 blob " + blob + "\t" + name[0] + "\x00")
			}
			tree := r.gitIn(listing.String(), "mktree", "-z")
			return r.git("commit-tree", tree, "-p", parent, "-m", content), blob
		}
		base, baseBlob := commit("old\n", r.tip)
		head, headBlob := commit("new\n", base)
		trees := r.tree(base) + "\t" + r.tree(head)
		for i, name := range names {
			ordinal, encoded := strconv.Itoa(i+1), name[1]
			r.add("local", "Keep this path literal.", "--base", base, "--head", head, "--path", name[0], "--side", "head", "--start-line", "1", "--end-line", "1")
			before := r.snapshot()
			r.diff("local", ordinal).prints("comment-diff\t" + ordinal + "\t" + trees +
				"\ncomment-blob\t" + encoded + "\tbase\tpresent\t" + baseBlob +
				"\ncomment-blob\t" + encoded + "\thead\tpresent\t" + headBlob +
				"\ncomment-location\t" + ordinal + "\thead\t1\t1")
			r.unchanged(before)
		}
		r.absent("oops")
	})

	comments(t, "comments rename recipe preserves both names and addition deletion distinguish absent from empty", func(r *commented) {
		r.git("switch", "--quiet", "feature/comments")
		r.write("old name.txt", "unchanged rename contents\n")
		r.write("deleted.txt", "removed\n")
		r.git("add", "-A")
		r.git("commit", "--quiet", "-m", "rename base")
		base := r.git("rev-parse", "HEAD")
		r.git("mv", "old name.txt", "new name.txt")
		r.remove("deleted.txt")
		r.write("empty.txt", "")
		r.git("add", "-A")
		r.git("commit", "--quiet", "-m", "rename head")
		head := r.git("rev-parse", "HEAD")
		r.git("switch", "--quiet", "main")
		r.start("whole")
		blobs := func(ordinal, path string, columns ...int) string {
			r.Helper()
			r.add("shared", "Observation", "--base", base, "--head", head, "--path", path)
			return r.diff("shared", ordinal).clean().rows("comment-blob", columns...)
		}
		r.equal(blobs("1", "new name.txt", 2, 3, 4), "old name.txt\tbase\tpresent\nnew name.txt\thead\tpresent")
		r.equal(blobs("2", "empty.txt"), "comment-blob\tempty.txt\tbase\tabsent\ncomment-blob\tempty.txt\thead\tpresent\t"+blobID(""))
		r.equal(blobs("3", "deleted.txt", 3, 4), "base\tpresent\nhead\tabsent")
	})

	commentsWithLocal(t, "comments history rejects TSV control paths after exactly one decode without a partial recipe", func(r *commented) {
		for _, encoded := range []string{"sample%09.txt", "sample%0D.txt", "sample.txt%0A"} {
			r.write(r.local, withMetadata("1. Manual", "base "+r.base, "head "+r.tip, "head-path "+encoded))
			before := r.snapshot()
			r.diff("local", "1").fails(1, "error: comment path cannot be represented in porcelain")
			r.unchanged(before)
		}
	})
}

func TestCommentsHistoryStale(t *testing.T) {
	written := func(name string, fn func(*commented)) {
		commentsIn(t, "comments history "+name, func(r *commented) {
			r.add("local", "First physical entry.")
			r.refresh()
			fn(r)
		})
	}

	written("zero out of range and huge ordinals fail with precise diagnostics", func(r *commented) {
		before := r.snapshot()
		r.diff("local", "0").fails(1, "error: --entry requires a positive physical ordinal")
		r.diff("local", "2").fails(1, "error: comment entry not found")
		r.diff("local", strings.Repeat("9", 50)).fails(1, "error: comment entry not found")
		r.unchanged(before)
	})

	written("picker cannot reopen an entry after its visible numbers were renumbered", func(r *commented) {
		r.write(r.local, strings.Replace(r.read(r.local), "\n## 1.", "\n## 9.", 1))
		revision := r.blob(r.local)
		r.comments("renumber", "--document", "local").ok()
		before := r.snapshot()
		r.diff("local", "1", "--expect-document", revision).fails(4, commentStale)
		r.unchanged(before)
	})

	written("rejects a replacement between revision validation and reading the entry", func(r *commented) {
		r.add("local", "Second physical entry.", "--path", "other file.txt", "--side", "head")
		body := r.read(r.local)
		replacement := body[strings.Index(body, "\n## 2.")+1:]
		r.write(r.tmp+"/replacement", replacement)
		r.setenv("DOCUMENT", r.local)
		r.setenv("RACE", r.tmp)
		r.wrapGit(`if [ "${1:-}" = hash-object ] && [ "${2:-}" = --no-filters ] &&
	[ "${4:-}" = "$DOCUMENT" ] && [ ! -e "$RACE/hit" ]; then
	"$REAL_GIT" "$@"
	cp "$RACE/replacement" "$DOCUMENT"
	: >"$RACE/hit"
	exit 0
fi
exec "$REAL_GIT" "$@"
`)
		r.direct("comments", "diff", "--document", "local", "--entry", "1", "--expect-document", blobID(body), "--porcelain").fails(4, commentStale)
		r.present(r.tmp + "/hit")
		r.file(r.local, replacement)
	})
}
