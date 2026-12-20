# shellcheck shell=sh
# The steps that are more than one command. Every step of a sequence runs in a
# new shell that sources this file, from the top of the clone.

# Discards the local changes, as somebody does before starting something else.
fresh() {
	git reset -q --hard
	git clean -fdq
}

# Enters the checkout of a review opened with --isolated, or stays here.
enter_review() {
	cd "$(git config branch.review/feature/x.reviewworkspacepath ||
		git config branch.review-saved/feature/x.reviewworkspacepath || echo .)" || return
}

# Runs a command with the token of the state on screen, as the panels do.
guarded() {
	token=$(git review status --porcelain 2>/dev/null | sed -n 's/^guard	//p')
	git review --expect-state "${token:-0000000000000000000000000000000000000000}" "$@"
}

# Somebody else pushes from another clone. $1 tells one push from the next.
elsewhere() {
	rm -rf ../other
	git clone -q ../origin.git ../other
	(
		cd ../other || exit
		"$@"
	)
	rm -rf ../other
}
pr_commit() {
	git switch -q feature/x
	sed -i "1s/.*/push $1/" src/a.go
	git commit -qam "push $1"
	git push -q
}
pr_rewrite() {
	git switch -q feature/x
	git commit -q --amend -m "rewritten $1"
	git push -qf
}
base_commit() {
	echo "$1" >"base$1.txt"
	git add -A
	git commit -qm "base $1"
	git push -q
}
