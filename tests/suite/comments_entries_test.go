package suite

import (
	"fmt"
	"strings"
	"testing"
)

func TestCommentsEntries(t *testing.T) {
	entries := func(r *commented) *result {
		r.Helper()
		return r.comments("entries", "--document", "local", "--porcelain").clean()
	}

	commentsWithLocal(t, "comments entries reports general metadata without inventing optional location fields", func(r *commented) {
		const base, head = "1111111111111111111111111111111111111111", "2222222222222222222222222222222222222222"
		r.write(r.local, "## 12. General\n<!-- git-review-comment v1\nbase "+base+"\nhead "+head+"\n-->\nPrivate body.\n")
		before := r.snapshot()
		entries(r).prints(fmt.Sprintf("comments-document\t%s\t%s\tlocal\tpresent\t%s\n", r.local, r.context, r.blob(r.local)) +
			"comment-entry\t1\t12\t1\tGeneral\ncomment-scope\t1\tgeneral\t\n" +
			"comment-version\t1\t" + base + "\t" + head + "\ncomment-body\t1\tPrivate body.")
		r.unchanged(before)
	})

	for name, metadata := range map[string]string{
		"an unknown side without a usable partial reference": "side future-side",
		"a missing line endpoint":                            "head-path sample.txt\nside head\nstart 2",
		"inverted coordinates":                               "head-path sample.txt\nside head\nstart 3\nend 2",
		"incomplete column coordinates":                      "head-path sample.txt\nside head\nstart 2\nend 2\nstart-column 1",
		"empty exact selection":                              "head-path sample.txt\nside head\nstart 2\nend 2\nstart-column 2\nend-column 2",
		"columns without line endpoints":                     "head-path sample.txt\nside head\nstart-column 1\nend-column 2",
		"inverted coordinates of different lengths":          "head-path sample.txt\nside head\nstart 10\nend 9",
		"lines without a side":                               "head-path sample.txt\nstart 1\nend 1",
		"the base side without its path":                     "head-path sample.txt\nside base",
		"the head side without its path":                     "base-path sample.txt\nside head",
		"a line that is not a number":                        "head-path sample.txt\nside head\nstart 1\nend two",
		"a column that is not a number":                      "head-path sample.txt\nside head\nstart 1\nend 2\nstart-column 1\nend-column x",
		"an unversioned mark with another value":             "head-path sample.txt\nunversioned yes",
		"line zero":                                          "head-path sample.txt\nside head\nstart 0\nend 1",
		"invalid path escapes":                               "head-path sample%2Ftxt",
		"duplicate metadata keys":                            "base BASE",
		"a historical path escaping the repository root":     "head-path ../outside.txt",
	} {
		commentsWithLocal(t, "comments entries diagnoses "+name, func(r *commented) {
			if metadata == "base BASE" {
				metadata = "base " + r.base
			}
			r.write(r.local, fmt.Sprintf("## 9. Question\n\n<!-- git-review-comment v1\nbase %s\nhead %s\n%s\n-->\nBody.\n", r.base, r.tip, metadata))
			before := r.snapshot()
			res := entries(r)
			r.equal(res.rows("comment-diagnostic", 2, 3), "1\tmetadata")
			for _, kind := range []string{"comment-version", "comment-path", "comment-location"} {
				r.equal(res.rows(kind), "")
			}
			r.equal(r.comments("status", "--porcelain").clean().rows("comments-diagnostic", 2, 3), r.local+"\tmetadata")
			r.unchanged(before)
		})
	}

	commentsWithLocal(t, "comments entries reports exact physical lines and visible zero with BOM CRLF", func(r *commented) {
		body := fixture(r.T, "bom-crlf.md")
		r.write(r.local, body)
		entries(r).prints(fmt.Sprintf("comments-document\t%s\t%s\tlocal\tpresent\t%s\n", r.local, r.context, r.blob(r.local)) +
			"comment-entry\t1\t93\t3\tcafé\ncomment-body\t1\t\ncomment-body\t1\t¿Por qué?\ncomment-entry\t2\t0\t6\t")
		r.file(r.local, body)
	})

	commentsWithLocal(t, "comments entries diagnoses an unknown metadata version but renumber preserves it", func(r *commented) {
		// The fields are right for v1: only the version says that they mean something else.
		fields := "<!-- git-review-comment v2\nbase " + r.base + "\nhead " + r.tip + "\n-->\nBody.\n"
		r.write(r.local, "## 9. Question\n"+fields)
		res := entries(r)
		r.equal(res.rows("comment-diagnostic", 2, 3), "1\tmetadata")
		r.equal(res.rows("comment-version"), "")
		r.equal(r.comments("status", "--porcelain").clean().rows("comments-diagnostic", 2, 3), r.local+"\tmetadata")
		r.comments("renumber", "--document", "local").clean()
		r.file(r.local, "## 1. Question\n"+fields)
	})

	commentsWithLocal(t, "comments entries only reads the metadata next to the heading", func(r *commented) {
		block := "<!-- git-review-comment v1\nbase " + r.base + "\nhead " + r.tip + "\n-->\n"
		for body, versions := range sorted(map[string]string{
			"\n" + block + "Body.\n":     "1",
			"\n\n" + block + "Body.\n":   "",
			"\nBody.\n" + block:          "",
			"Body.\n" + block + "More\n": "",
		}) {
			r.write(r.local, "## 1. Question\n"+body)
			res := entries(r)
			r.equal(res.rows("comment-version", 2), versions)
			r.equal(res.rows("comment-diagnostic"), "")
			// One that cannot be read is only a problem there.
			r.write(r.local, "## 1. Question\n"+strings.Replace(body, "comment v1", "comment v2", 1))
			r.equal(entries(r).rows("comment-diagnostic", 2), versions)
			r.equal(r.comments("status", "--porcelain").clean().rows("comments-diagnostic") != "", versions != "")
		}
	})

	commentsWithLocal(t, "comments entries accepts lines and columns of different lengths", func(r *commented) {
		r.write(r.local, withMetadata("1. Question", "base "+r.base, "head "+r.tip, "head-path sample.txt",
			"side head", "start 9", "end 10", "start-column 9", "end-column 10"))
		res := entries(r)
		r.equal(res.rows("comment-diagnostic"), "")
		r.equal(res.rows("comment-location", 3, 4, 5), "head\t9\t10")
		r.equal(r.comments("status", "--porcelain").clean().rows("comments-diagnostic"), "")
	})

	commentsWithLocal(t, "comments entries needs both ends of the range", func(r *commented) {
		r.write(r.local, withMetadata("1. Question", "head "+r.tip, "head-path sample.txt"))
		r.equal(entries(r).rows("comment-diagnostic", 2, 3), "1\tmetadata")
		r.equal(r.comments("status", "--porcelain").clean().rows("comments-diagnostic", 2, 3), r.local+"\tmetadata")
	})

	commentsWithLocal(t, "comments entries treats nonadjacent HTML metadata as ordinary prose", func(r *commented) {
		r.write(r.local, fmt.Sprintf("## 1. Question\nBody starts here.\n<!-- git-review-comment v1\nbase %s\nhead %s\n-->\n", r.base, r.tip))
		r.equal(entries(r).rows("comment-version"), "")
	})

	commentsWithLocal(t, "comments historical codec does not strip a decoded trailing newline", func(r *commented) {
		r.write(r.local, fmt.Sprintf("## 1. Question\n\n<!-- git-review-comment v1\nbase %s\nhead %s\nbase-path sample.txt\nhead-path sample.txt%%0A\n-->\n", r.base, r.tip))
		before := r.snapshot()
		r.comments("diff", "--document", "local", "--entry", "1", "--porcelain").
			fails(1, "error: comment path cannot be represented in porcelain")
		r.unchanged(before)
	})

	commentsWithLocal(t, "comments status keeps a count while diagnosing invalid reference metadata", func(r *commented) {
		r.write(r.local, "## 9. Question\n<!-- git-review-comment v1\nbase invalid\n-->\nBody.\n")
		res := r.comments("status", "--porcelain").clean()
		r.equal(res.rows("comments-count", 3), "1")
		r.equal(res.rows("comments-diagnostic", 2, 3), r.local+"\tmetadata")
	})
}
