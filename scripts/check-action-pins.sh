#!/bin/sh
# Fails when a workflow uses a third-party action that is not pinned to a 40-hex commit SHA.
# A tag such as @v7 runs whatever the tag points at when it moves.
# Local ./ actions and docker:// images carry no third-party action code.
set -eu

unpinned="$(grep -rnE '^[[:space:]]*(-[[:space:]]+)?uses:[[:space:]]+[^.[:space:]][^@[:space:]]*@' .github/workflows \
	| grep -vE 'uses:[[:space:]]+["'\'']?docker://' \
	| grep -vE '@[0-9a-fA-F]{40}["'\'']?([[:space:]]|$)' || true)"

if [ -n "$unpinned" ]; then
	echo "$unpinned"
	echo "Every third-party action must pin a 40-hex commit SHA."
	exit 1
fi
