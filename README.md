# WheelForm Studio 0.1.3

Kise Development — Windows x64 desktop application. Offline photo-assisted wheel modelling. Edge or Chrome is required for the borderless desktop window. The native Go launcher serves the embedded HTML only on a randomized loopback endpoint. No reference photos are uploaded. The updater uses network access only to read `latest.json` from the shared Kisereyli/app-updates feed.

## Current build

The offline installer installs to `%LOCALAPPDATA%\Programs\WheelForm Studio`, matching the prior WheelForm installer. It registers a per-user uninstaller and Start menu shortcut. It preserves saved files and the browser profile. Close an earlier running WheelForm instance before installing. The version requested is 0.1.3 (a numbering change from the earlier V0.2 prototype). The installer is unsigned. No Windows runtime test has been conducted in this environment.

## Source organization

- `app/` — embedded photo-assisted editor and native Windows launcher.
- `installer/` — per-user offline installer/uninstaller source.
- `bootstrap/` — small web installer that downloads the latest verified installer named in the shared update feed.
- `internal/updater/` — the update-check and verified-download logic (manifest parsing, semver comparison, SHA-256/size verification, redirect/offline handling, a concurrency guard) shared by `app/` and `bootstrap/`, with its own test suite (see below). Pure Go, no Windows dependency, so it builds and tests on any platform even though the two programs that call it are Windows-only.
- `.github/workflows/release.yml` — build automation (builds and tests the Windows installer as a downloadable CI artifact; does not publish it).
- `build.sh` — repeatable Windows x64 cross-build using Go 1.23+ and gzip. `VERSION` must be passed explicitly (`VERSION=0.1.4 ./build.sh`) — it has no default, specifically so a manually-triggered build can never silently produce the wrong version.
- `tools/publish_release.sh` — the one way a release actually reaches the shared feed (see below).

This is a Go module (`go.mod`); build and test with `go build ./...` / `go test ./...` rather than `go build app/main.go` style invocations.

## Release setup

WheelForm shares one public update feed with Kise Development's other desktop apps (Carform Studio, Husk): **github.com/Kisereyli/app-updates**, in a `WheelForm Studio/` folder. The app and bootstrap installer are already built pointed at that feed (`https://raw.githubusercontent.com/Kisereyli/app-updates/main/WheelForm%20Studio/latest.json`) — no per-build repo configuration is needed.

To cut a release:
1. Update `version` in `app/main.go`, run `go test ./...`, commit.
2. Tag it (`git tag v0.1.4 && git push origin v0.1.4`), or run the "Build WheelForm Windows release" workflow manually with an explicit `version` input. Either way CI runs the test suite, then cross-builds `WheelForm Studio Setup <version>.exe` and `WheelForm Studio Web Setup.exe`, plus `SHA256SUMS.txt` and `BUILD_INFO.txt` (version + source commit), and uploads them as a workflow artifact. It does **not** publish anything automatically.
3. **Test the built installer on real Windows hardware first.** This has never been runtime-tested outside a Linux cross-compile.
4. Once verified, publish to the shared feed with `tools/publish_release.sh`:
   ```
   tools/publish_release.sh /path/to/app-updates-checkout 0.1.4 \
       "dist/WheelForm Studio Setup 0.1.4.exe" --confirm-windows-tested --push
   ```
   This is the one place a release can reach the shared feed. It refuses to do anything until `--confirm-windows-tested` is passed — stating a human personally verified that exact installer on real Windows hardware — validates the file is a genuine Windows x64 PE installer, computes its SHA-256, and refuses to downgrade the feed's version or silently replace a published version with different bytes. Without `--push` it only stages the change locally so you can `git diff --cached` it yourself first.

   An earlier workflow in `Kisereyli/app-updates` (`wheelform-update.yml`) used to do this automatically on every push to that path, with no check that anyone had tested the installer. It has been removed for exactly that reason — **never publish `latest.json` before its matching installer is uploaded and verified**, since every installed copy of WheelForm will try to fetch whatever URL `latest.json` points to the moment it's published.

The web installer and the installed app both check that same `latest.json`, download the installer after consent, verify its SHA-256 (and size, if given), and run it. The installed app checks at launch, every six hours while running, and on the Updates button, and shows the manifest's release notes before asking for consent. SHA-256 checks protect against corruption or a mismatched upload, not a compromised GitHub account — code signing is still recommended before wider distribution.

No live release has been published yet. Automatic update checks will start working for installed copies the moment a verified `latest.json` is published to the shared feed.

## Automated tests

`go test ./...` covers `internal/updater`: version parsing and comparison (including malformed/zero-padded versions), manifest parsing (valid, invalid JSON, HTTP errors, an oversized body, an unreachable feed), manifest validation (wrong host/path, short or non-hex digest, negative or oversized size), download verification (correct bytes, wrong digest, wrong size, an interrupted/truncated response, a redirect to substituted content, an unreachable host, exceeding the hard size cap with no stated size), the concurrency guard (sequential and under a 50-goroutine race), and the end-to-end check decision (update available, no update, a malformed "newer" manifest correctly surfaced as an error rather than as installable, an offline feed). This is a regression suite, not just new coverage — `TestCheck_RejectsMalformedNewerManifest` and the guard tests in particular exist because they're exactly the kind of bug ("looked fine in a quick manual check, broke under a race or a hostile manifest") this project has no other way to catch without real Windows hardware.

What's **not** covered here, and needs a human on real Windows: the installer's install/upgrade/uninstall behavior, the borderless native window (drag, minimize/maximize, multi-monitor, DPI scaling), single-instance detection, and anything that depends on the actual Edge/Chrome app-mode window. See the Windows manual testing checklist delivered alongside each release for exactly what to run through by hand.

## Geometry limitations

Automatic polarity and threshold estimation uses the visible outside background and intensity histogram. It works best with centered straight-on product photos and a plain background. It rejects ambiguous or insufficient contrast; manual mask controls remain available. A single repeated spoke contour is fitted from the front image. Angled/rear images are references only; actual depth, branching spokes and fully fused topology are not reconstructed. Rejected traces are clearly marked and the image/mask overlay remains visible. GLB and OBJ exports remain supported.

## Test evidence

Linux Chromium (HTML embedded via Playwright): no JS errors in two tested reference cases. Meister S1 3P black spokes on white background: five spokes detected, 11/21 valid radial rows, same-count baseline mask IoU 46.9%, fitted 67.7%, black material selected, zero reported boundary/nonmanifold edges and zero degenerate triangles. Export loaded via trimesh: 10 components, 16,772 triangles, all vertices finite. Another complex reference was rejected with clear status. This is mask agreement, not verified 3D accuracy. Windows GUI executables and bootstrap cross-compiled, but installer, borderless window and live updates not runtime-tested on Windows.
