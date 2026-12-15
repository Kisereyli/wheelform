# WheelForm Studio 0.1.3

Kise Development — Windows x64 desktop application. Offline photo-assisted wheel modelling. Edge or Chrome is required for the borderless desktop window. The native Go launcher serves the embedded HTML only on a randomized loopback endpoint. No reference photos are uploaded. The updater uses network access only to read `latest.json` from the shared Kisereyli/app-updates feed.

## Current build

The offline installer installs to `%LOCALAPPDATA%\Programs\WheelForm Studio`, matching the prior WheelForm installer. It registers a per-user uninstaller and Start menu shortcut. It preserves saved files and the browser profile. Close an earlier running WheelForm instance before installing. The version requested is 0.1.3 (a numbering change from the earlier V0.2 prototype). The installer is unsigned. No Windows runtime test has been conducted in this environment.

## Source organization

- `app/` — embedded photo-assisted editor and native Windows launcher.
- `installer/` — per-user offline installer/uninstaller source.
- `bootstrap/` — small web installer that downloads the latest verified installer named in the shared update feed.
- `.github/workflows/release.yml` — tagged build automation (builds the Windows installer as a downloadable CI artifact; does not publish it).
- `build.sh` — repeatable Windows x64 cross-build using Go 1.23+ and gzip.

## Release setup

WheelForm shares one public update feed with Kise Development's other desktop apps (Carform Studio, Husk): **github.com/Kisereyli/app-updates**, in a `WheelForm Studio/` folder. The app and bootstrap installer are already built pointed at that feed (`https://raw.githubusercontent.com/Kisereyli/app-updates/main/WheelForm%20Studio/latest.json`) — no per-build repo configuration is needed.

To cut a release:
1. Update `version` in `app/main.go`, test, commit.
2. Tag it (`git tag v0.1.4 && git push origin v0.1.4`). This repo's Actions workflow cross-builds `WheelForm Studio Setup <version>.exe` and `WheelForm Studio Web Setup.exe` and uploads them as a workflow artifact — it does **not** publish anything automatically.
3. **Test the built installer on real Windows hardware first.** This has never been runtime-tested outside a Linux cross-compile.
4. Once verified, publish to the shared feed: commit the installer `.exe` into `Kisereyli/app-updates/WheelForm Studio/`, and update that folder's `latest.json` with the new `version`, the installer's SHA-256, and its raw.githubusercontent.com URL. **Never publish `latest.json` before its matching installer is uploaded and verified** — that's the shared repo's own standing rule, and it's load-bearing: every installed copy of WheelForm will try to fetch whatever URL `latest.json` points to the moment it's published.

The web installer and the installed app both check that same `latest.json`, download the installer after consent, verify its SHA-256 (and size, if given), and run it. The installed app checks at launch, every six hours while running, and on the Updates button. SHA-256 checks protect against corruption or a mismatched upload, not a compromised GitHub account — code signing is still recommended before wider distribution.

No live release has been published yet. Automatic update checks will start working for installed copies the moment a verified `latest.json` is published to the shared feed.

## Geometry limitations

Automatic polarity and threshold estimation uses the visible outside background and intensity histogram. It works best with centered straight-on product photos and a plain background. It rejects ambiguous or insufficient contrast; manual mask controls remain available. A single repeated spoke contour is fitted from the front image. Angled/rear images are references only; actual depth, branching spokes and fully fused topology are not reconstructed. Rejected traces are clearly marked and the image/mask overlay remains visible. GLB and OBJ exports remain supported.

## Test evidence

Linux Chromium (HTML embedded via Playwright): no JS errors in two tested reference cases. Meister S1 3P black spokes on white background: five spokes detected, 11/21 valid radial rows, same-count baseline mask IoU 46.9%, fitted 67.7%, black material selected, zero reported boundary/nonmanifold edges and zero degenerate triangles. Export loaded via trimesh: 10 components, 16,772 triangles, all vertices finite. Another complex reference was rejected with clear status. This is mask agreement, not verified 3D accuracy. Windows GUI executables and bootstrap cross-compiled, but installer, borderless window and live updates not runtime-tested on Windows.
