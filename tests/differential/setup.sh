#!/bin/sh
# Builds origin.git and a clone in ./work. $1 is a variant from 0 to 7: bit 0 adds
# a walkthrough to the PR, bit 1 merges a newer base into it, and bit 2 leaves
# the clone without a local branch for it.
set -eu
variant=$1

git config --global user.email t@example.com
git config --global user.name tester
git config --global init.defaultBranch develop
git config --global core.autocrlf false
git init -q --bare origin.git
git init -q work
cd work
git remote add origin "$PWD/../origin.git"
git config reviewworkflow.base develop

commit() {
	git add -A
	git commit -qm "$1"
}

mkdir -p src 'with space'
i=0
while [ "$i" -lt 20 ]; do
	i=$((i + 1))
	echo "line $i"
done >app.txt
cp app.txt src/a.go
echo old >gone.txt
echo moved >'with space/ñandú.txt'
printf 'a\0b' >bin.dat
echo '*.log' >.gitignore
commit base
git push -qu origin develop

git switch -qc feature/x
sed -i '3s/.*/pr one/' app.txt
echo new >src/new.go
commit 'pr 1'
sed -i '15s/.*/pr two/' src/a.go
git rm -q gone.txt
commit 'pr 2'
git mv 'with space/ñandú.txt' 'with space/other.txt'
printf 'a\0c' >bin.dat
commit 'pr 3'
if [ $((variant % 2)) -eq 1 ]; then
	mkdir .review
	cat >.review/walkthrough.md <<'EOF'
# Walkthrough

## 1. `app.txt` > key

Start here.

## 2. `src/a.go`

Then this.

## 3. `src/new.go` > key

New one.

## 4. `gone.txt`

Removed.

## 5. `bin.dat`

Binary.

## 6. `with space/other.txt`

Moved.
EOF
	commit walkthrough
fi
if [ $((variant / 2 % 2)) -eq 1 ]; then
	git switch -q develop
	echo more >base.txt
	commit 'base moves'
	git push -q
	git switch -q feature/x
	git merge -q -m 'merge base' develop
fi
git push -qu origin feature/x

git switch -q develop
git switch -qc topic
echo t >t.txt
commit 'topic 1'
echo t2 >>t.txt
commit 'topic 2'
git push -qu origin topic
git switch -q develop
if [ $((variant / 4 % 2)) -eq 1 ]; then git branch -qD feature/x; fi
git fetch -q
