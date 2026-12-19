#!/bin/sh
# Humo del binario de release, no del dispatcher de shell.
# Empaqueta npm, recorre start → clean comprobando el estado de git, y prueba
# el instalador contra un servidor local. v0.11.0 delega en el instalador de
# ese tag. Una rama sigue siendo error. El tag falso v9.9.9 es posterior al
# piso y carga estos mismos bytes. No publica nada.
# usage: ci-smoke.sh <dist-dir>
set -eu

if [ $# -ne 1 ]; then
	echo "usage: $0 <dist-dir>" >&2
	exit 1
fi

dist=$1

# shellcheck disable=SC1007
here=$(CDPATH= cd -- "$(dirname -- "$0")" && pwd)
# shellcheck disable=SC1007
repo=$(CDPATH= cd -- "$here/.." && pwd)

sh "$here/check-release-assets.sh" "$dist"
sh "$here/stage-npm.sh" "$dist"

version=$(sed -nE 's/^const cliVersion = "([^"]*)"/\1/p' "$repo/cli/version.go")
fake=9.9.9

cleanup() {
	if [ -n "${server:-}" ]; then
		kill "$server" 2>/dev/null || true
	fi
	rm -rf "${packdir:-}" "${prefix:-}" "${installed:-}" "${mirror:-}" "${ps1_dir:-}" "${hist_prefix:-}"
	rm -rf "$repo/npm/binaries"
}
trap cleanup EXIT

packdir=$(mktemp -d)
prefix=$(mktemp -d)
(
	cd "$packdir"
	npm pack "$repo" --ignore-scripts
)
tgz=
for f in "$packdir"/git-review-workflow-*.tgz; do
	tgz=$f
done
npm install -g --prefix "$prefix" --ignore-scripts "$tgz"

# npm deja el lanzador en prefix/bin (Unix) o también un .cmd en Windows.
PATH="$prefix/bin:$prefix:$PATH"
export PATH
sh "$here/smoke-review.sh"

# Republica los mismos bytes bajo v9.9.9 para que el instalador los acepte.
mirror=$(mktemp -d)
rel="api/repos/EzeVillo/git-review-workflow/releases"
mkdir -p "$mirror/$rel" \
	"$mirror/github/EzeVillo/git-review-workflow/releases/download/v$fake"
printf '%s\n' '{"tag_name":"v9.9.9"}' >"$mirror/$rel/latest"

dl="$mirror/github/EzeVillo/git-review-workflow/releases/download/v$fake"
escaped=$(printf '%s\n' "$version" | sed 's/[.]/\\./g')
for asset in "$dist"/git-review_*; do
	base=$(basename "$asset")
	cp "$asset" "$dl/$(printf '%s\n' "$base" | sed "s/_${escaped}_/_${fake}_/")"
done
(
	cd "$dl"
	rm -f SHA256SUMS
	if command -v sha256sum >/dev/null 2>&1; then
		sha256sum git-review_* >SHA256SUMS
	else
		shasum -a 256 git-review_* >SHA256SUMS
	fi
)

# El instalador de v0.11.0 no es el del tag real: ese pegaría a github.com.
# Este stub deja una marca y no descarga nada.
mkdir -p "$mirror/raw/v0.11.0"
cat >"$mirror/raw/v0.11.0/web-install.sh" <<'EOF'
#!/bin/sh
set -eu
mkdir -p "$PREFIX"
printf '%s\n' "historical ${REF:-}" >"$PREFIX/marker"
EOF

urlfile="$mirror/url"
node "$here/local-release-server.mjs" "$mirror" >"$urlfile" &
server=$!
i=0
while [ ! -s "$urlfile" ]; do
	i=$((i + 1))
	if [ "$i" -gt 20 ]; then
		echo "error: local release server did not print its URL" >&2
		exit 1
	fi
	sleep 1
done
url=$(head -n 1 "$urlfile")

# v0.11.0 delega en el instalador de ese tag. El PREFIX es propio: no pisa
# el binario que el humo de abajo va a instalar.
hist_prefix=$(mktemp -d)
case "$(uname -s)" in
MINGW* | MSYS* | CYGWIN*)
	printf 'new-binary\n' >"$hist_prefix/git-review.exe"
	;;
esac
if ! PREFIX="$hist_prefix" REF=v0.11.0 GIT_REVIEW_MIRROR="$url" sh "$repo/web-install.sh"; then
	echo "error: web-install.sh did not run the v0.11.0 installer" >&2
	exit 1
fi
marker=$(cat "$hist_prefix/marker")
if [ "$marker" != "historical v0.11.0" ]; then
	echo "error: historical installer marker was '$marker'" >&2
	exit 1
fi
case "$(uname -s)" in
MINGW* | MSYS* | CYGWIN*)
	if [ -e "$hist_prefix/git-review.exe" ]; then
		echo "error: git-review.exe survived a successful downgrade" >&2
		exit 1
	fi
	;;
esac
if REF=main GIT_REVIEW_MIRROR="$url" sh "$repo/web-install.sh"; then
	echo "error: web-install.sh accepted REF=main" >&2
	exit 1
fi

installed=$(mktemp -d)
PREFIX="$installed" GIT_REVIEW_MIRROR="$url" sh "$repo/web-install.sh"
PATH="$installed:$PATH"
export PATH
sh "$here/smoke-review.sh"

case "$(uname -s)" in
MINGW* | MSYS* | CYGWIN*)
	ps1_dir=$(mktemp -d)
	ps_prefix=$ps1_dir
	ps_script=$repo/web-install.ps1
	if command -v cygpath >/dev/null 2>&1; then
		ps_prefix=$(cygpath -w "$ps1_dir")
		ps_script=$(cygpath -w "$ps_script")
	fi
	# The installer adds PREFIX to the user PATH. The store keeps that write in
	# the temporary directory, so running this by hand leaves the PATH alone.
	ps_store="$ps_prefix\\userpath.txt"
	powershell.exe -NoProfile -NonInteractive -Command \
		"\$env:GRW_USER_PATH_STORE='$ps_store'; \$env:PREFIX='$ps_prefix'; \$env:GIT_REVIEW_MIRROR='$url'; & '$ps_script'"
	# El zip republicado trae el binario de cliVersion, no el tag falso.
	got=$("$ps1_dir/git-review.exe" --version | tr -d '[:space:]')
	if [ "$got" != "$version" ]; then
		echo "error: installed git-review.exe --version printed '$got', want '$version'" >&2
		exit 1
	fi
	;;
esac

echo "ci-smoke ok"
