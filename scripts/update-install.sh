#!/usr/bin/env bash
# Syncs the custom branch with upstream/main, pushes it to origin,
# builds Mayoi.app for macOS, and installs it to /Applications/Mayoi.app.
# Usage: scripts/update-install.sh [--no-sync]
set -euo pipefail

ROOT="$(cd "$(dirname "$0")/.." && pwd)"
cd "$ROOT"

SYNC=1
if [ "${1:-}" = "--no-sync" ]; then
    SYNC=0
elif [ $# -ne 0 ]; then
    echo "Usage: scripts/update-install.sh [--no-sync]" >&2
    exit 1
fi

if [ "$SYNC" -eq 1 ]; then
    if [ -n "$(git status --porcelain)" ]; then
        echo "Working tree has uncommitted changes; commit or stash them first." >&2
        exit 1
    fi

    echo "==> Fetching upstream and rebasing custom onto upstream/main"
    git fetch upstream
    git checkout custom
    git rebase upstream/main

    echo "==> Pushing custom to origin"
    git push --force-with-lease origin custom
fi

echo "==> Building Mayoi.app"
go tool mygo build -skip-dmg

echo "==> Installing to /Applications/Mayoi.app"
if pgrep -x Mayoi >/dev/null; then
    osascript -e 'tell application "Mayoi" to quit' || true
    sleep 1
fi
rm -rf /Applications/Mayoi.app
ditto build/darwin-arm64/Mayoi.app /Applications/Mayoi.app
codesign -v /Applications/Mayoi.app

echo "==> Done: /Applications/Mayoi.app installed"
