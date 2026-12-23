#!/bin/sh
# Falla si el CI de la rama por defecto no terminó en verde para un commit.
# Los workflows de release lo corren antes que nada: un tag no publica un
# commit que CI no aprobó entero. No espera a que CI termine.
set -eu

if [ $# -ne 1 ]; then
	echo "usage: $0 <commit-sha>" >&2
	exit 1
fi

sha=$1
repo=${GITHUB_REPOSITORY:?}
branch=${DEFAULT_BRANCH:?}

# El filtro por rama deja afuera las corridas de otras ramas y de tags. Un
# reintento conserva la corrida: su estado vuelve a "queued" hasta que termina.
run=$(gh api "repos/$repo/actions/workflows/ci.yml/runs?branch=$branch&event=push&head_sha=$sha&per_page=1" \
	--jq '.workflow_runs[0] // empty | "\(.status) \(.conclusion // "none") \(.html_url)"')

retry="Then re-run this release: gh run rerun ${GITHUB_RUN_ID:-<run-id>} --failed"
if [ -z "$run" ]; then
	echo "error: CI never ran on $branch for $sha. Nothing was published." >&2
	echo "Push the commit to $branch without [skip ci] and wait for a green CI. $retry" >&2
	exit 1
fi

status=${run%% *}
rest=${run#* }
conclusion=${rest%% *}
url=${rest#* }

if [ "$status" != completed ]; then
	echo "error: CI on $branch has not finished for $sha ($status). Nothing was published." >&2
	echo "Wait for it to pass: $url. $retry" >&2
	exit 1
fi
if [ "$conclusion" != success ]; then
	echo "error: CI on $branch did not pass for $sha ($conclusion). Nothing was published." >&2
	echo "Fix it, or re-run its failed jobs until it passes: $url. $retry" >&2
	exit 1
fi

echo "CI passed on $branch for $sha: $url"
