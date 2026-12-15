#!/usr/bin/env bash
# Publish a WheelForm Studio release to the shared update feed
# (Kisereyli/app-updates), replacing the old wheelform-update.yml workflow
# that did this automatically on every push - with no check that anyone
# had actually run the installer on Windows.
#
# This script is deliberately NOT triggered by anything. It only runs when
# a human invokes it directly, and only does anything once that human has
# typed --confirm-windows-tested, stating they personally verified the
# exact installer named below installs and upgrades correctly on real
# Windows hardware. There is no way to skip that.
#
# By default this only stages the change locally (so you can inspect it
# with `git diff --cached` yourself) - it never pushes on its own. Pass
# --push once you're satisfied, to commit and push in the same run.
#
# Usage:
#   tools/publish_release.sh <path-to-app-updates-checkout> <version> \
#       <path-to-tested-installer.exe> --confirm-windows-tested [--push] \
#       [--notes-file <file>]
#
# Example:
#   tools/publish_release.sh ../app-updates 0.1.4 \
#       "dist/WheelForm Studio Setup 0.1.4.exe" --confirm-windows-tested --push

set -euo pipefail

FEED_REPO=""
VERSION=""
INSTALLER=""
CONFIRMED=0
DO_PUSH=0
NOTES_FILE=""

usage() {
  echo "Usage: $0 <app-updates-checkout> <version> <installer.exe> --confirm-windows-tested [--push] [--notes-file <file>]" >&2
  exit 1
}

POSITIONAL=()
while [[ $# -gt 0 ]]; do
  case "$1" in
    --confirm-windows-tested) CONFIRMED=1; shift ;;
    --push) DO_PUSH=1; shift ;;
    --notes-file) NOTES_FILE="$2"; shift 2 ;;
    -h|--help) usage ;;
    *) POSITIONAL+=("$1"); shift ;;
  esac
done
[[ ${#POSITIONAL[@]} -eq 3 ]] || usage
FEED_REPO="${POSITIONAL[0]}"
VERSION="${POSITIONAL[1]}"
INSTALLER="${POSITIONAL[2]}"

if [[ "$CONFIRMED" -ne 1 ]]; then
  echo "Refusing to publish: pass --confirm-windows-tested once you have personally" >&2
  echo "installed and upgraded with this exact file on real Windows hardware." >&2
  exit 1
fi

if [[ ! "$VERSION" =~ ^[0-9]+\.[0-9]+\.[0-9]+$ ]]; then
  echo "Version must be plain MAJOR.MINOR.PATCH (got '$VERSION')" >&2
  exit 1
fi

[[ -f "$INSTALLER" ]] || { echo "Installer not found: $INSTALLER" >&2; exit 1; }
[[ -d "$FEED_REPO/.git" ]] || { echo "Not a git checkout: $FEED_REPO" >&2; exit 1; }

FEED_DIR="$FEED_REPO/WheelForm Studio"
mkdir -p "$FEED_DIR"
DEST_NAME="WheelForm Studio Setup $VERSION.exe"
DEST="$FEED_DIR/$DEST_NAME"
MANIFEST="$FEED_DIR/latest.json"

NOTES="WheelForm Studio $VERSION."
if [[ -n "$NOTES_FILE" ]]; then
  [[ -f "$NOTES_FILE" ]] || { echo "Notes file not found: $NOTES_FILE" >&2; exit 1; }
  NOTES="$(cat "$NOTES_FILE")"
fi

python3 - "$INSTALLER" "$DEST" "$MANIFEST" "$VERSION" "$NOTES" <<'PY'
import hashlib, json, pathlib, struct, sys

installer_path, dest_path, manifest_path, version, notes = sys.argv[1:6]
data = pathlib.Path(installer_path).read_bytes()

# Same sanity checks the old auto-publish workflow ran: a plausible-sized
# Windows x64 PE executable, not something truncated or wildly oversized.
if not (1024 <= len(data) <= 100 * 1024 * 1024) or data[:2] != b"MZ":
    sys.exit("Refusing to publish: not a valid Windows executable.")
pe = struct.unpack_from("<I", data, 60)[0]
if pe + 6 > len(data) or data[pe:pe + 4] != b"PE\0\0" or struct.unpack_from("<H", data, pe + 4)[0] != 0x8664:
    sys.exit("Refusing to publish: expected a Windows x64 PE installer.")

digest = hashlib.sha256(data).hexdigest()

manifest_file = pathlib.Path(manifest_path)
if manifest_file.exists():
    old = json.loads(manifest_file.read_text(encoding="utf-8"))
    old_version = tuple(map(int, old["version"].split(".")))
    new_version = tuple(map(int, version.split(".")))
    if new_version < old_version:
        sys.exit(f"Refusing to downgrade the feed: published version is {old['version']}, "
                  f"this would publish {version}.")
    if new_version == old_version and old.get("sha256", "").lower() != digest:
        sys.exit("Refusing to replace a published version with different bytes. Bump the version instead.")

pathlib.Path(dest_path).write_bytes(data)
manifest = {
    "version": version,
    "sha256": digest,
    "url": f"https://raw.githubusercontent.com/Kisereyli/app-updates/main/WheelForm%20Studio/{pathlib.Path(dest_path).name.replace(' ', '%20')}",
    "notes": notes[:4000],
    "size": len(data),
}
manifest_file.write_text(json.dumps(manifest, indent=2, ensure_ascii=False) + "\n", encoding="utf-8")
print(f"Staged {dest_path}")
print(f"  version: {version}")
print(f"  sha256:  {digest}")
print(f"  size:    {len(data)} bytes")
PY

cd "$FEED_REPO"
git add -- "WheelForm Studio/$DEST_NAME" "WheelForm Studio/latest.json"

if git diff --cached --quiet; then
  echo "Nothing changed - this version is already published with identical bytes."
  exit 0
fi

echo
echo "Staged in $FEED_REPO. Review with: git -C \"$FEED_REPO\" diff --cached --stat"

if [[ "$DO_PUSH" -eq 1 ]]; then
  git commit -m "Publish WheelForm Studio $VERSION (manually approved, Windows-tested)"
  git push origin HEAD:main
  echo "Published WheelForm Studio $VERSION."
else
  echo "Not pushed (pass --push once you're ready). To finish by hand:"
  echo "  git -C \"$FEED_REPO\" commit -m \"Publish WheelForm Studio $VERSION (manually approved, Windows-tested)\""
  echo "  git -C \"$FEED_REPO\" push origin HEAD:main"
fi
