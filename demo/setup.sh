#!/usr/bin/env bash
# Creates a throwaway project for demo/demo.tape. It also starts a short
# background writer so the recording shows live updates.
set -euo pipefail

root="${1:-/tmp/nowdiff-demo}"
tmp="${TMPDIR:-/nonexistent-tmp}"
tmp="${tmp%/}"
case "$root" in
	/tmp/?* | "$tmp"/?*) ;;
	*)
		echo "refusing to remove '$root': use a path under /tmp or \$TMPDIR" >&2
		exit 1
		;;
esac
case "/$root/" in
	*"/../"* | *"/./"*)
		echo "refusing to remove '$root': path must not contain . or .." >&2
		exit 1
		;;
esac
rm -rf "$root"
mkdir -p "$root/src"

cat >"$root/src/main.go" <<'GO'
package main

import "fmt"

func main() {
	fmt.Println("hello")
}
GO

cat >"$root/config.json" <<'JSON'
{
  "name": "demo",
  "items": [1, 2, 3]
}
JSON

cat >"$root/README.md" <<'MD'
# Demo notes

- first item
- second item
MD

# A git repository makes the branch label visible in the header.
git -C "$root" init -q
git -C "$root" checkout -q -b demo/live
git -C "$root" add .
git -C "$root" -c user.name="nowdiff" -c user.email="demo@example.com" commit -qm "demo"

# Bounded writer: keeps touching a few tracked files so the TUI has several
# changed files and live hunks to react to while the camera is rolling.
(
	for i in 1 2 3 4 5 6 7 8 9 10 11 12 13 14 15 16 17 18 19 20 21 22 23 24 25; do
		printf 'line %s\n' "$i" >>"$root/src/new.txt"
		printf '\n// tick %s\n' "$i" >>"$root/src/main.go"
		printf -- '- update %s\n' "$i" >>"$root/README.md"
		sleep 1
	done
) >/dev/null 2>&1 &
