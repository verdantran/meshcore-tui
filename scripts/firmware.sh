#!/bin/sh
# Compares the firmware version each console table names with MeshCore's newest releases. Prints nothing when the
# tables are current; otherwise an issue title on the first line and its body after, and exits 1.
set -eu
cd "$(dirname "$0")/.."

tags=$(gh release list -R meshcore-dev/MeshCore --limit 100 --exclude-drafts --exclude-pre-releases \
	--json tagName --jq '.[].tagName')

# 1.17 → 1.17.0, so it sorts as equal to the release it names.
full() { awk -F. '{ print (NF == 2 ? $0 ".0" : $0) }'; }

newest() {
	printf '%s\n' "$tags" | sed -n "s/^$1-v//p" | grep -E '^[0-9]+\.[0-9]+(\.[0-9]+)?$' | full | sort -V | tail -1
}

named() { head -3 "$1" | grep -oE '[0-9]+\.[0-9]+(\.[0-9]+)?' | head -1 | full; }

later() { [ "$1" != "$2" ] && [ "$(printf '%s\n%s\n' "$1" "$2" | sort -V | tail -1)" = "$2" ]; }

behind=""
top=""
check() {
	have=$(named "$1")
	latest=$(newest "$2")
	[ -n "$have" ] || { echo "$1 names no firmware version in its header" >&2; exit 2; }
	[ -n "$latest" ] || { echo "no $2 releases found" >&2; exit 2; }
	if later "$have" "$latest"; then
		behind="$behind- \`$1\` names v$have; $2 firmware is at v$latest
"
		if [ -z "$top" ] || later "$top" "$latest"; then top=$latest; fi
	fi
}

check internal/console/companion.toml companion
check internal/console/node.toml repeater
check internal/console/node.toml room-server
check internal/admin/settings.toml repeater
check internal/admin/settings.toml room-server

[ -n "$behind" ] || exit 0

cat <<EOF
Console tables are behind MeshCore firmware v$top
MeshCore has released firmware newer than the console tables name:

$behind
Compare each table with the new source (the companion's CLI handler, and CommonCLI for repeaters and room servers), add, change or drop entries, and update the version in each file's header and in \`docs/console.md\`. Then run \`go run ./scripts/consoledoc\`.

Releases: https://github.com/meshcore-dev/MeshCore/releases
EOF
exit 1
