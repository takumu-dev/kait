#!/bin/sh
# Checks that every commit subject in a range follows Conventional Commits.
# Usage: scripts/check-commits.sh <base>..<head>
set -eu
range=${1:?usage: check-commits.sh <base>..<head>}
types='build|chore|ci|docs|feat|fix|perf|refactor|revert|style|test'
pattern="^(($types)(\([a-z0-9._/-]+\))?!?: [^ ]|Merge |Revert \")"
status=0
for sha in $(git rev-list "$range"); do
	subject=$(git log -1 --format=%s "$sha")
	if ! printf '%s\n' "$subject" | grep -qE "$pattern"; then
		echo "not a Conventional Commit: $(git log -1 --format=%h "$sha") $subject" >&2
		status=1
	fi
done
exit $status
