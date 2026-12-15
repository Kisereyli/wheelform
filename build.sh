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

# Icon + Windows executable metadata (product name, publisher, description,
# version) for all three binaries, via go-winres: it compiles winres/*.json
# plus assets/icon_*.png into a .syso file dropped in each package's own
# directory, which `go build` links in automatically for a matching
# GOOS/GOARCH - no extra build flags needed beyond its being present. The
# .syso files are build output, not source (see .gitignore), so this step
# always regenerates them and always cleans them up afterward, success or
# failure (the EXIT trap below), rather than leaving stale ones checked
# into a package directory.
GOWINRES="$(go env GOPATH)/bin/go-winres"
if [[ ! -x "$GOWINRES" ]]; then
  echo "go-winres not found; installing..." >&2
  GOOS= GOARCH= go install github.com/tc-hib/go-winres@latest
fi
cleanup_syso() { rm -f app/*.syso installer/*.syso bootstrap/*.syso; }
trap cleanup_syso EXIT
cleanup_syso # in case a previous run was interrupted before its own cleanup ran
FILEVER="$VERSION.0"
"$GOWINRES" make --in winres/app.json       --arch amd64 --out app/versioninfo       --product-version "$FILEVER" --file-version "$FILEVER"
"$GOWINRES" make --in winres/installer.json --arch amd64 --out installer/versioninfo --product-version "$FILEVER" --file-version "$FILEVER"
"$GOWINRES" make --in winres/bootstrap.json --arch amd64 --out bootstrap/versioninfo --product-version "$FILEVER" --file-version "$FILEVER"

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
