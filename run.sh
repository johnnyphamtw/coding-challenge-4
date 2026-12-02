#!/usr/bin/env bash
set -euo pipefail

SCRIPT_DIR="$(cd "$(dirname "$0")" && pwd)"
BIN="$SCRIPT_DIR/engine"

# Resolve optional data directory argument relative to the caller's working directory
if [ $# -ge 1 ]; then
    DATA_DIR="$1"
    if [ "${DATA_DIR#/}" = "$DATA_DIR" ]; then
        DATA_DIR="$(pwd)/$DATA_DIR"
    fi
else
    DATA_DIR="$SCRIPT_DIR/data"
fi

# Build only if the binary is missing or any Go source/module file is newer
NEED_BUILD=0
if [ ! -x "$BIN" ]; then
    NEED_BUILD=1
elif [ -n "$(find "$SCRIPT_DIR/cmd/engine" "$SCRIPT_DIR/internal" "$SCRIPT_DIR/go.mod" -type f -newer "$BIN" 2>/dev/null | head -n 1)" ]; then
    NEED_BUILD=1
fi

if [ "$NEED_BUILD" -eq 1 ]; then
    (cd "$SCRIPT_DIR" && go build -o "$BIN" ./cmd/engine)
fi

exec "$BIN" "$DATA_DIR"
