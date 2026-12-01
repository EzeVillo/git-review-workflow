# Model a session that was opened before the full PR became its editable tree.
legacy_step_checkout() (
	set -eu
	cd "${1:-.}"
	. "$BATS_TEST_DIRNAME/../bin/git-review-lib.sh"
	load_step_review_meta ''
	[ "$step" = tip ]
	first=$(printf '%s\n' "$commits" | sed -n '1p')
	review_checkout_tree "$first" reset -q --hard "$first"
	git reset -q --soft "$first^"
	git config "branch.$cur.reviewstep" 1
)

legacy_step_start() {
	git review start "$@" || return 1
	legacy_step_checkout
}

# Some pre-release sessions kept a separate reading cursor while the original
# step remained checked out. Build that state directly for recovery tests.
legacy_read_step() (
	cd "${2:-.}" || exit 1
	local review_branch
	review_branch=$(git symbolic-ref --short HEAD) || exit 1
	git config "branch.$review_branch.reviewreadstep" "$1"
)

# Independent workspaces used the first commit as the materialized baseline.
legacy_independent_checkout() (
	set -eu
	cd "$1"
	first=$(git rev-parse --verify refs/review-workspace/cursor)
	git reset -q --hard "$first"
	git reset -q --soft "$first^"
	git update-ref refs/review-workspace/materialized "$first"
)

# Set up the checked-out state left by older clients when they changed steps.
# The checkout helpers are still used by Start, Finish, Save, Continue and Undo.
legacy_review_step() (
	set -eu
	. "$BATS_TEST_DIRNAME/../bin/git-review-lib.sh"
	load_step_review_meta ''
	case "$1" in
			next) target=$((step + 1)) ;;
			prev) target=$((step - 1)) ;;
			*) exit 2 ;;
	esac
	[ "$target" -ge 1 ] && [ "$target" -le "$total" ] || exit 2
	from=$(printf '%s\n' "$commits" | sed -n "${step}p")
	to=$(printf '%s\n' "$commits" | sed -n "${target}p")
	review_guard_checkout_paths "$to" || exit 1
	review_worktree_files stage
	tree=$(git write-tree)
	ref="refs/review-edits/$src/$step"
	if [ "$tree" = "$(git rev-parse "$from^{tree}")" ]; then
		git update-ref -d "$ref"
	else
		git update-ref "$ref" "$(git commit-tree "$tree" -p "$from" -m 'legacy review edit')"
	fi
	review_checkout_tree "$to" reset -q --hard "$to" || exit 1
	ref="refs/review-edits/$src/$target"
	if git show-ref --verify --quiet "$ref"; then apply_review_patch "$ref^" "$ref" || exit 1; fi
	git reset -q --soft "$to^" || exit 1
	git config "branch.$cur.reviewstep" "$target"
	git config --unset "branch.$cur.reviewreadstep" || true
	show_commit "$to" "$target" "$count"
)
