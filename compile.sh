#!/usr/bin/env bash
set -euo pipefail

cd "$(dirname "$0")"

# Read current version
VERSION_LINE=$(grep -E 'const Version = "[0-9]+\.[0-9]+\.[0-9]+"' src/version.go)
CURRENT_VERSION=$(echo "$VERSION_LINE" | sed -E 's/.*"([^"]+)".*/\1/')

# Split version into components
IFS='.' read -r major minor patch <<< "$CURRENT_VERSION"
NEXT_PATCH=$((patch + 1))
NEXT_VERSION="${major}.${minor}.${NEXT_PATCH}"

# Replace in file
sed -i "s/const Version = \"$CURRENT_VERSION\"/const Version = \"$NEXT_VERSION\"/" src/version.go

go build -o stream2cmd ./src/
