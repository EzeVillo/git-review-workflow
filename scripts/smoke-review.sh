#!/bin/sh
# Recorre start, next, save, continue, finish y clean con el git-review del PATH.
# El binario tiene que ser el de release (sin -tags testhooks). No publica nada.
set -eu

git review --version >/dev/null

work=$(mktemp -d)
trap 'rm -rf "$work"' EXIT
HOME=$work/home
export HOME
mkdir -p "$HOME"
git config --global user.email t@example.com
git config --global user.name tester
git config --global init.defaultBranch develop
git config --global core.autocrlf false

origin=$work/origin.git
repo=$work/repo
git init --quiet --bare "$origin"
git init --quiet "$repo"
cd "$repo"
git remote add origin "$origin"
git config reviewworkflow.base develop

printf 'a1\n' >a.txt
printf 'b1\n' >b.txt
git add a.txt b.txt
git commit --quiet -m base
git branch -M develop
git push --quiet -u origin develop

git switch --quiet -c feature/x
printf 'a1\na2\n' >a.txt
git add a.txt
git commit --quiet -m c1-touch-a
printf 'b1\nb2\n' >b.txt
mkdir -p src
printf 'hello\n' >src/c.txt
git add b.txt src/c.txt
git commit --quiet -m c2-touch-b-add-c
mkdir -p .review
cat >.review/walkthrough.md <<'EOF'
# Walkthrough

## 1. src/c.txt
read the new helper first

## 2. a.txt
then the a change

## 3. b.txt
finally b
EOF
git add .review/walkthrough.md
git commit --quiet -m walkthrough
git push --quiet -u origin feature/x
git switch --quiet develop

fail() {
	echo "error: $*" >&2
	exit 1
}

require_cached() {
	needle=$1
	cached=$(git diff --cached)
	case "$cached" in
	*"$needle"*) ;;
	*) fail "staged diff is missing $needle" ;;
	esac
}

reject_cached() {
	needle=$1
	cached=$(git diff --cached)
	case "$cached" in
	*"$needle"*) fail "staged diff still contains $needle" ;;
	esac
}

git review start feature/x
head=$(git rev-parse --abbrev-ref HEAD)
[ "$head" = "review/feature/x" ] || fail "start left HEAD on $head"
require_cached "+a2"
require_cached "+b2"
require_cached "src/c.txt"

git review next
printf 'a1\na2\nreviewer-edit\n' >a.txt
git review save
git review continue feature/x
case "$(cat a.txt)" in
*reviewer-edit*) ;;
*) fail "the reviewer edit did not survive save/continue" ;;
esac
require_cached "+a2"

git review finish
head=$(git rev-parse --abbrev-ref HEAD)
[ "$head" = "review-fixes/feature/x" ] || fail "finish left HEAD on $head"
require_cached "reviewer-edit"
reject_cached "+a2"
reject_cached "+b2"
reject_cached "src/c.txt"

# clean skips the branch that is checked out, and finish leaves HEAD on the
# fixes: the reviewer commits them and goes back before cleaning.
git commit --quiet -m "review fixes"
git switch --quiet develop
git review clean feature/x
head=$(git rev-parse --abbrev-ref HEAD)
[ "$head" = "develop" ] || fail "clean left HEAD on $head"
dirty=$(git status --porcelain)
if [ -n "$dirty" ]; then
	printf '%s\n' "$dirty" >&2
	fail "clean left the repo dirty"
fi
if ! git diff --quiet || ! git diff --cached --quiet; then
	fail "clean left a diff"
fi
if git show-ref --verify --quiet refs/heads/review/feature/x \
	|| git show-ref --verify --quiet refs/heads/review-fixes/feature/x; then
	fail "clean left a review branch"
fi
echo "smoke: start next save continue finish clean"
