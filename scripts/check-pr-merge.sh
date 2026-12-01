#!/bin/sh
# Fail when a commit reached `main` without a pull request.
#
# GitHub branch protection on `main` is the gate: it rejects a direct push and
# requires the `test` check. This script is the same rule as a command, so the
# `pr-only` CI job reports a red check if protection is ever disabled or
# bypassed, and so an agent can ask the question locally before pushing.
#
#   sh scripts/check-pr-merge.sh            # HEAD
#   sh scripts/check-pr-merge.sh <sha>
#
# Needs `gh` authenticated; CI passes GH_TOKEN and GH_REPO.
set -eu

sha=${1:-$(git rev-parse HEAD)}

# A commit only counts as merged when its pull request was actually merged: an
# open PR must not excuse a commit that already sits on main.
prs=$(gh api "repos/{owner}/{repo}/commits/$sha/pulls" \
  --jq '[.[] | select(.merged_at != null) | "#\(.number)"] | join(", ")')

if [ -n "$prs" ]; then
  echo "ok: $sha landed through pull request $prs"
  exit 0
fi

{
  echo "error: $sha has no merged pull request."
  echo "       Never commit or push to main; every change lands through a PR:"
  echo "         git switch -c dani.fernandez/<slug>"
  echo "         git commit -m '<message>'"
  echo "         git push -u origin HEAD && gh pr create --fill"
} >&2
exit 1
