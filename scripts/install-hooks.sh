#!/bin/sh
# Point this checkout at the tracked hooks in .githooks, so a direct push to
# main fails locally before it reaches GitHub branch protection.
set -eu

cd "$(dirname "$0")/.."

if [ ! -x .githooks/pre-push ]; then
  echo "hooks: .githooks/pre-push is missing; check out a commit that has it." >&2
  exit 1
fi

# Setting core.hooksPath replaces .git/hooks wholesale, so say so instead of
# silently disabling whatever is installed there.
if [ -d .git/hooks ] && [ -n "$(find .git/hooks -maxdepth 1 -type f ! -name '*.sample' 2>/dev/null)" ]; then
  echo "hooks: note: .git/hooks/* stops running while core.hooksPath is set" >&2
fi

git config core.hooksPath .githooks
echo "hooks: core.hooksPath=.githooks (direct pushes to main of DaniFdz/snow-cli are refused)"
