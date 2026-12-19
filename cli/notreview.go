package main

// notReview marca un rechazo resuelto en Go antes de escribir: stderr y
// código del shell. También lo usa `finish --abort` sin ningún finish que
// deshacer.
type notReview struct {
	stderr []byte
	code   int
}

func (n notReview) Error() string { return "fuera de una review" }

// stateChanged es el rechazo de --expect-state con un token que no coincide
// (review_navigation_init, review_close_init, el de continue y el del
// dispatcher para finish): sale 4 antes de escribir.
func stateChanged() notReview {
	return notReview{stderr: []byte("error: review state changed\n"), code: 4}
}

// pendingFinish es require_not_finish_conflict y después
// require_not_pending_finish, en ese orden, como en next, prev y save.
func pendingFinish(r *review) (notReview, bool) {
	if r.key("reviewworkspacepending") != "" {
		return pendingMsg("resolve and stage the finish output, then run git review finish --resume (or git review finish --abort)"), true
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

// abortPendingFinish: abort sólo rechaza un cierre a workspace (el cerrado
// primero, el pendiente después); el resto lo deshace el verbo.
func abortPendingFinish(r *review) (notReview, bool) {
	if r.key("reviewworkspacefinish") != "" {
		return pendingMsg("the review is closed; run git review finish --abort to reopen it"), true
	}
	if r.key("reviewworkspacepending") != "" {
		return pendingMsg("resolve and stage the finish output, then run git review finish --resume (or git review finish --abort)"), true
	}
	return notReview{}, false
}

func pendingMsg(msg string) notReview {
	return notReview{stderr: []byte("error: " + msg + "\n"), code: 1}
}
