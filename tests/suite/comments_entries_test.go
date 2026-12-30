package suite

import (
	"fmt"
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
		r.write(r.local, "## 9. Question\n<!-- git-review-comment v2\nhead future\n-->\nBody.\n")
		r.equal(entries(r).rows("comment-diagnostic", 3), "metadata")
		r.comments("renumber", "--document", "local").clean()
		r.file(r.local, "## 1. Question\n<!-- git-review-comment v2\nhead future\n-->\nBody.\n")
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
