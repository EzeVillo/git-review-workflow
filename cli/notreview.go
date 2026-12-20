package main

// notReview is a refusal before any write, with its own exit code.
type notReview struct {
	stderr []byte
	code   int
}

func (n notReview) Error() string { return "fuera de una review" }

// stateChanged: the token of --expect-state is not the current one. It exits 4.
func stateChanged() notReview {
	return notReview{stderr: []byte("error: review state changed\n"), code: 4}
}

// pendingFinish refuses to move or save a review whose finish did not end.
func pendingFinish(r *review) (notReview, bool) {
	if r.key("reviewworkspacepending") != "" {
		return pendingMsg("the finish is not complete; run git review finish --resume (or git review finish --abort)"), true
	}
	if r.key("reviewresume") == "conflict" {
		return pendingMsg("git review finish is mid-conflict; resolve the markers and run git review finish --resume first (or git review finish --abort)"), true
	}
	if r.key("reviewworkspacefinish") != "" {
		return pendingMsg("the review is closed; run git review finish --abort to reopen it"), true
	}
	if r.key("reviewundohead") != "" {
		return pendingMsg("a previous finish on " + r.cur + " has not been resolved; run git review finish --abort (or git review abort) first"), true
	}
	return notReview{}, false
}

// abortPendingFinish refuses only when the output is in another checkout; abort
// undoes the rest by itself.
func abortPendingFinish(r *review) (notReview, bool) {
	if r.key("reviewworkspacefinish") != "" {
		return pendingMsg("the review is closed; run git review finish --abort to reopen it"), true
	}
	if r.key("reviewworkspacepending") != "" {
		return pendingMsg("the finish is not complete; run git review finish --resume (or git review finish --abort)"), true
	}
	return notReview{}, false
}

func pendingMsg(msg string) notReview {
	return notReview{stderr: []byte("error: " + msg + "\n"), code: 1}
}
