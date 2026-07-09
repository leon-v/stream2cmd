#!/usr/bin/env bash
set -euo pipefail

cd "$(dirname "$0")"

GREEN=$(printf '\e[0;32m')
RED=$(printf '\e[0;31m')
YELLOW=$(printf '\e[0;33m')
CYAN=$(printf '\e[0;36m')
CLEAR=$(printf '\e[0m')

step()   { printf '%s[compile]%s %s\n' "$CYAN" "$CLEAR" "$*" >&2; }
ok()     { printf '%s[ OK ]%s %s\n' "$GREEN" "$CLEAR" "$*" >&2; }
fail()   { printf '%s[FAIL]%s %s\n' "$RED" "$CLEAR" "$*" >&2; exit 1; }

# Read current version
step "bumping patch version"
VERSION_LINE=$(grep -E 'const Version = "[0-9]+\.[0-9]+\.[0-9]+"' src/version.go)
CURRENT_VERSION=$(echo "$VERSION_LINE" | sed -E 's/.*"([^"]+)".*/\1/')

IFS='.' read -r major minor patch <<< "$CURRENT_VERSION"
NEXT_PATCH=$((patch + 1))
NEXT_VERSION="${major}.${minor}.${NEXT_PATCH}"

sed -i "s/const Version = \"$CURRENT_VERSION\"/const Version = \"$NEXT_VERSION\"/" src/version.go
ok "${CURRENT_VERSION} -> ${NEXT_VERSION}"

step "go vet"
go vet ./src/
ok "no issues"

step "go build"
go build -o stream2cmd ./src/
ok "stream2cmd built"
