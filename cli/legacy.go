package main

import (
	"strings"
)

// legacyStep is a review by commits of git-review 0.10, which had each commit
// checked out (a numeric reviewstep). It can only be discarded; saved chooses
// which command the message offers.
type legacyStep struct{ saved bool }

func (l legacyStep) Error() string { return "reviewstep numérico" }

// numericReviewStep: 0.10 wrote a number there, and this version writes "tip".
func numericReviewStep(s string) bool {
	if s == "" {
		return false
	}
	for _, c := range s {
		if c < '0' || c > '9' {
			return false
		}
	}
	return true
}

func legacyMessage(saved bool) string {
	tail := "or discard it with git review abort"
	if saved {
		tail = "or discard it with git review forget --saved"
	}
	return "error: this commit-by-commit review was opened with git-review 0.10 or earlier; finish it with git-review 0.11, " + tail
}

// legacyIfNumeric is the refusal for that format.
func legacyIfNumeric(cur, step string) error {
	if !numericReviewStep(step) {
		return nil
	}
	return legacyStep{saved: strings.HasPrefix(cur, "review-saved/")}
}

// rejectNonTip: a review by commits keeps the whole PR in the checkout.
func rejectNonTip(cur, step string) error {
	if leg := legacyIfNumeric(cur, step); leg != nil {
		return leg
	}
	if step != "tip" {
		return corruptMetadata(cur, "reviewstep is '"+step+"', not a positive integer")
	}
	return nil
}
