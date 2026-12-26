#!/usr/bin/env bash
# Records the calls of the TypeScript test suite and packs them for the replay:
#   server/parity/record.sh [corpus.db]
set -euo pipefail
cd "$(dirname "$0")/../.."
out="$(realpath -m "${1:-server/parity/corpus.db}")"
dir="$(mktemp -d)"
trap 'rm -rf "$dir"' EXIT
# Recording slows the suite down, so a few tests of races and time limits fail: their calls are recorded all the same.
KEPT_PARITY_OUT="$dir" bun --bun vitest run --config server/parity/vitest.config.ts || true
ls "$dir"/*.jsonl.gz > /dev/null
(cd server && go run ./internal/parity/pack "$dir" "$out")
