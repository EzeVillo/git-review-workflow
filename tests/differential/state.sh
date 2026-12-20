#!/bin/sh
# Prints everything that a command can change. In the lines that start with
# "exact" both CLIs have to agree to the byte; in the rest, main.go hides the
# random identifiers that only one of them printed.
#
# The Shared comments carry the random identifier of their context, so their
# hash, and the hash of any commit that has them, is left out.
anonymous='s/[0-9a-f]\{32,64\}/#/g'

tree() {
	git ls-tree -r "$1" 2>/dev/null | grep -v 'review/comments.md' | cksum
}

checkout() { # $1 label, $2 directory
	(
		cd "$2" 2>/dev/null || { echo "$1 is missing"; exit; }
		echo "$1 HEAD $(git symbolic-ref -q HEAD || echo detached) $(tree HEAD)"
		git ls-files --stage | sed "/review\/comments.md/$anonymous; s/^/$1 index /"
		git -c core.quotepath=false status --porcelain=v1 --untracked-files=all --ignored | sed "s/^/$1 status /"
		find . -name .git -prune -o \( -type f -o -type l \) -print | LC_ALL=C sort | while IFS= read -r file; do
			if [ -L "$file" ]; then
				echo "$1 link $file $(readlink "$file")"
			elif [ "${file##*/}" = comments.md ]; then
				echo "$1 file $file $(sed "$anonymous" "$file" | cksum)"
			else
				echo "$1 file $file $(cksum <"$file")"
			fi
		done
	)
}

checkout exact .
common=$(cd "$(git rev-parse --git-common-dir)" && pwd)
git for-each-ref --format='%(refname) %(objecttype) %(contents:subject)' | while read -r ref type subject; do
	case "$ref $type" in
	refs/worktree/*) echo "ref $ref" | sed "$anonymous" ;;
	*' commit') echo "exact ref $ref $subject $(git rev-list --count "$ref") $(tree "$ref")" ;;
	*) echo "exact ref $ref $type" ;;
	esac
done
git config --local --list | LC_ALL=C sort | sed 's/^/config /'
git worktree list --porcelain | sed -n 's/^worktree //p' | tail -n +2 | while IFS= read -r linked; do
	checkout linked "$linked"
done
(
	cd "$common" || exit
	find . \( -path '*review*' -o -name '*.lock' \) -not -path './refs/*' -not -path './logs/*' \
		-not -path './objects/*' -not -path './hooks/*' | while IFS= read -r file; do
		if [ -f "$file" ]; then
			printf 'gitdir %s: ' "$file"
			tr '\n\r\0' '~^@' <"$file"
			echo
		else
			echo "gitdir $file/"
		fi
	done
)
if [ -d ../output ]; then checkout output ../output; fi
