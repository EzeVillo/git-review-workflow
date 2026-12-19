#!/bin/sh
# Arma Formula/git-review-workflow.rb desde la plantilla, con la versión y los
# sha256 de SHA256SUMS. No toca la fórmula publicada: escribe sólo en OUT.
# usage: render-homebrew-formula.sh VERSION SHA256SUMS OUT
set -eu

if [ $# -ne 3 ]; then
	echo "usage: $0 VERSION SHA256SUMS OUT" >&2
	exit 1
fi

version=$1
sums=$2
out=$3

case "$version" in
[0-9]*.[0-9]*.[0-9]*) ;;
*)
	echo "error: version must be X.Y.Z" >&2
	exit 1
	;;
esac

# shellcheck disable=SC1007
here=$(CDPATH= cd -- "$(dirname -- "$0")" && pwd)
# shellcheck disable=SC1007
repo=$(CDPATH= cd -- "$here/.." && pwd)
template=$repo/Formula/git-review-workflow.rb.in
[ -f "$template" ] || {
	echo "error: missing template $template" >&2
	exit 1
}
[ -f "$sums" ] || {
	echo "error: missing $sums" >&2
	exit 1
}

sum_for() {
	name=$1
	found=$(awk -v name="$name" '
		$2 == name || $2 == "*" name { print tolower($1); exit }
	' "$sums")
	if [ -z "$found" ]; then
		echo "error: SHA256SUMS has no entry for $name" >&2
		exit 1
	fi
	printf '%s\n' "$found" | grep -qE '^[0-9a-f]{64}$' || {
		echo "error: checksum for $name is not 64 hex digits" >&2
		exit 1
	}
	printf '%s\n' "$found"
}

sha_da=$(sum_for "git-review_${version}_darwin_arm64.tar.gz")
sha_db=$(sum_for "git-review_${version}_darwin_amd64.tar.gz")
sha_la=$(sum_for "git-review_${version}_linux_arm64.tar.gz")
sha_lb=$(sum_for "git-review_${version}_linux_amd64.tar.gz")

# El cuerpo de las completions no pasa por sed: un @@VERSION@@ adentro no
# debe convertirse en la versión de la fórmula.
filled=$(mktemp)
sed \
	-e "s/@@VERSION@@/${version}/g" \
	-e "s/@@SHA_DARWIN_ARM64@@/${sha_da}/g" \
	-e "s/@@SHA_DARWIN_AMD64@@/${sha_db}/g" \
	-e "s/@@SHA_LINUX_ARM64@@/${sha_la}/g" \
	-e "s/@@SHA_LINUX_AMD64@@/${sha_lb}/g" \
	"$template" >"$filled"

sentinel=GRW_FORMULA_COMPLETION_EOF
emit_one() {
	receiver=$1
	file_name=$2
	src=$3
	if grep -qx "$sentinel" "$src"; then
		echo "error: $src contains the formula heredoc terminator" >&2
		exit 1
	fi
	printf '    (%s/"%s").write <<'"'"'%s'"'"'\n' "$receiver" "$file_name" "$sentinel"
	cat "$src"
	printf '\n%s\n' "$sentinel"
}

method=$(mktemp)
{
	printf '%s\n' '  def write_completions'
	emit_one bash_completion git-review-workflow "$repo/completions/git-review-workflow.bash"
	emit_one zsh_completion _git-review-workflow "$repo/completions/git-review-workflow.zsh"
	emit_one fish_completion git-review-workflow.fish "$repo/completions/git-review-workflow.fish"
	printf '%s\n' '  end'
} >"$method"

awk -v method="$method" '
	$0 == "  @@WRITE_COMPLETIONS@@" {
		while ((getline line < method) > 0) print line
		close(method)
		next
	}
	{ print }
' "$filled" >"$out"

rm -f "$filled" "$method"

if grep -q '@@' "$out"; then
	echo "error: formula template left unresolved tokens in $out" >&2
	exit 1
fi

echo "wrote $out"
