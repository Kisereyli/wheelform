#!/usr/bin/env bash
# Builds the three WheelForm Studio Windows binaries (app, versioned full
# installer, web installer) and a checksum file for all of them.
#
# VERSION must be set explicitly, e.g.:
#   VERSION=0.1.4 ./build.sh
# This used to default silently to 0.1.3 whenever VERSION wasn't set, which
# meant every manually-triggered CI build produced an installer stamped
# 0.1.3 regardless of what was actually being built. Failing loudly here is
# the fix; release.yml now always passes VERSION explicitly (from the git
# tag on a tag push, or from a required, validated workflow input on a
# manual run).
set -euo pipefail
cd "$(dirname "$0")"

: "${VERSION:?Set VERSION explicitly, e.g. VERSION=0.1.4 ./build.sh (no default - see comment above)}"
if [[ ! "$VERSION" =~ ^[0-9]+\.[0-9]+\.[0-9]+$ ]]; then
  echo "VERSION must be a plain MAJOR.MINOR.PATCH value (got '$VERSION')" >&2
  exit 1
fi

# Build metadata: the exact source commit this build came from, so a bug
# report or a published installer can always be traced back to source.
# Falls back to "unknown" outside a git checkout rather than failing the
# build (e.g. a source zip extracted without .git).
COMMIT=${COMMIT:-$(git rev-parse --short=12 HEAD 2>/dev/null || echo unknown)}

export GOOS=windows GOARCH=amd64 CGO_ENABLED=0
mkdir -p dist

go build -trimpath -ldflags "-s -w -H=windowsgui -X main.version=$VERSION -X main.commit=$COMMIT" -o 'dist/WheelForm Studio.exe' ./app
gzip -n -9 -c 'dist/WheelForm Studio.exe' > installer/payload.gz
go build -trimpath -ldflags "-s -w -H=windowsgui -X main.version=$VERSION" -o "dist/WheelForm Studio Setup $VERSION.exe" ./installer
go build -trimpath -ldflags "-s -w -H=windowsgui" -o "dist/WheelForm Studio Web Setup.exe" ./bootstrap

(
  cd dist
  sha256sum "WheelForm Studio.exe" "WheelForm Studio Setup $VERSION.exe" "WheelForm Studio Web Setup.exe" > SHA256SUMS.txt
)

cat > dist/BUILD_INFO.txt <<EOF
version: $VERSION
commit:  $COMMIT
built:   $(date -u +%Y-%m-%dT%H:%M:%SZ)
EOF

echo "Built $VERSION (commit $COMMIT) -> dist/"
