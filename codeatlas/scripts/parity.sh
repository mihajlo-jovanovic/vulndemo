#!/usr/bin/env bash
# parity.sh — diff a Go-produced JSON file against its golden after running
# both through the canonical normalizer.
#
# Usage:
#   parity.sh <go_output.json> <golden.json> [--root <fixture_dir>]
#
# Exits 0 if normalized outputs are byte-identical, 1 otherwise. Diff is
# printed to stderr.
#
# This is a placeholder for the eventual `make parity` harness; once the Go
# `internal/graph` round-trip lands (Phase 1) it will be wired up to compare
# the Go binary's output against testdata/golden/.
set -euo pipefail

if [ "$#" -lt 2 ]; then
    echo "usage: $0 <go_output> <golden> [--root <fixture_dir>]" >&2
    exit 2
fi

GO_OUT="$1"
GOLDEN="$2"
shift 2

ROOT_ARG=()
if [ "${1:-}" = "--root" ]; then
    ROOT_ARG=(--root "$2")
fi

NORMALIZER="$(dirname "$0")/normalize.py"
TMP_GO=$(mktemp)
TMP_GOLD=$(mktemp)
trap 'rm -f "$TMP_GO" "$TMP_GOLD"' EXIT

python3 "$NORMALIZER" "${ROOT_ARG[@]}" -o "$TMP_GO" "$GO_OUT"
python3 "$NORMALIZER" "${ROOT_ARG[@]}" -o "$TMP_GOLD" "$GOLDEN"

if diff -u "$TMP_GOLD" "$TMP_GO"; then
    echo "parity OK: $(basename "$GO_OUT")"
else
    echo "parity FAIL: $(basename "$GO_OUT")" >&2
    exit 1
fi
