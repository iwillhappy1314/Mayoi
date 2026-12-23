#!/usr/bin/env bash
# Syncs the custom branch with upstream/main, pushes it to origin,
# builds Mayoi.app for macOS, and installs it to /Applications/Mayoi.app.
#
# Usage:
#   scripts/update-install.sh [--no-sync] [--build-only] [--install-only] [--relaunch] [--wait-pid PID]
set -euo pipefail

# GUI apps on macOS launch with a minimal PATH; ensure Homebrew and Go are found.
export PATH="/opt/homebrew/bin:/usr/local/bin:/usr/local/go/bin:$HOME/go/bin:$PATH"

ROOT="$(cd "$(dirname "$0")/.." && pwd)"
cd "$ROOT"

SYNC=1
BUILD=1
INSTALL=1
RELAUNCH=0
WAIT_PID=""

while [ $# -gt 0 ]; do
    case "$1" in
        --no-sync)
            SYNC=0
            ;;
        --build-only)
            INSTALL=0
            ;;
        --install-only)
            SYNC=0
            BUILD=0
            ;;
        --relaunch)
            RELAUNCH=1
            ;;
        --wait-pid)
            shift
            WAIT_PID="${1:-}"
            ;;
        *)
            echo "Usage: scripts/update-install.sh [--no-sync] [--build-only] [--install-only] [--relaunch] [--wait-pid PID]" >&2
            exit 1
            ;;
    esac
    shift
done

if [ "$SYNC" -eq 1 ]; then
    if [ -n "$(git status --porcelain)" ]; then
        echo "Working tree has uncommitted changes; commit or stash them first." >&2
        exit 1
    fi

    echo "==> Fetching upstream and rebasing custom onto upstream/main"
    git fetch upstream
    git checkout custom
    if ! git rebase upstream/main; then
        git rebase --abort || true
        echo "Rebase onto upstream/main failed; aborted to keep working tree clean." >&2
        exit 1
    fi

    echo "==> Pushing custom to origin"
    git push --force-with-lease origin custom
fi

if [ "$BUILD" -eq 1 ]; then
    echo "==> Building Mayoi.app"
    go tool mygo build -skip-dmg
fi

if [ "$INSTALL" -eq 1 ]; then
    if [ ! -d "build/darwin-arm64/Mayoi.app" ]; then
        echo "build/darwin-arm64/Mayoi.app not found; build first." >&2
        exit 1
    fi

    echo "==> Installing to /Applications/Mayoi.app"
    if [ -n "$WAIT_PID" ]; then
        # Wait for the triggering Mayoi process to exit cleanly (e.g. after quitApp).
        for _ in $(seq 1 60); do
            if ! kill -0 "$WAIT_PID" 2>/dev/null; then
                break
            fi
            sleep 0.5
        done
        if kill -0 "$WAIT_PID" 2>/dev/null; then
            echo "Mayoi (pid $WAIT_PID) did not exit; cancelled install." >&2
            exit 1
        fi
    elif pgrep -x Mayoi >/dev/null; then
        osascript -e 'tell application "Mayoi" to quit' || true
        sleep 1
    fi

    rm -rf /Applications/Mayoi.app
    ditto build/darwin-arm64/Mayoi.app /Applications/Mayoi.app
    codesign -v /Applications/Mayoi.app
    echo "==> Done: /Applications/Mayoi.app installed"

    if [ "$RELAUNCH" -eq 1 ]; then
        echo "==> Relaunching /Applications/Mayoi.app"
        open -a /Applications/Mayoi.app
    fi
fi
