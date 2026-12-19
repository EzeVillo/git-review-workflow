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

git review start feature/x
git review next
git review save
git review continue feature/x
git review finish
git review clean feature/x
echo "smoke: start next save continue finish clean"
