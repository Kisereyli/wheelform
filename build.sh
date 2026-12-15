#!/usr/bin/env bash
set -euo pipefail
cd "$(dirname "$0")"
VERSION=${VERSION:-0.1.3}
[[ "$VERSION" =~ ^[0-9]+\.[0-9]+\.[0-9]+$ ]]
export GOOS=windows GOARCH=amd64 CGO_ENABLED=0
mkdir -p dist
GO111MODULE=off go build -trimpath -ldflags "-s -w -H=windowsgui -X main.version=$VERSION" -o 'dist/WheelForm Studio.exe' app/main.go
gzip -n -9 -c 'dist/WheelForm Studio.exe' > installer/payload.gz
GO111MODULE=off go build -trimpath -ldflags "-s -w -H=windowsgui -X main.version=$VERSION" -o "dist/WheelForm Studio Setup $VERSION.exe" installer/main.go
GO111MODULE=off go build -trimpath -ldflags "-s -w -H=windowsgui" -o "dist/WheelForm Studio Web Setup.exe" bootstrap/main.go
