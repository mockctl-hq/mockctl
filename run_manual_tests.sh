#!/data/data/com.termux/files/usr/bin/env bash
# ==============================================================================
# Mock:ctl Master Functional Verification Test Runner
# Executes and verifies tests from IMP-009-MANUAL-TESTING-GUIDE.md
# ==============================================================================

set -euo pipefail

SCRIPT_DIR="$(cd "$(dirname "${BASH_SOURCE[0]}")" && pwd)"
PYTHON_BIN="${PYTHON:-python3}"

if ! command -v "$PYTHON_BIN" &>/dev/null; then
    echo "❌ Error: python3 is required to run the automated test suite." >&2
    exit 1
fi

export PYTHONPATH="$SCRIPT_DIR/scripts:${PYTHONPATH:-}"
exec "$PYTHON_BIN" "$SCRIPT_DIR/scripts/manual_test_runner.py" "$@"
