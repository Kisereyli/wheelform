# Reconstruction baseline harness

Section 8 of the foundation-and-release-infrastructure brief: record the
reconstruction engine's *current* behavior so a future change to it can be
measured against this snapshot - explicitly not an attempt to improve the
engine itself.

## Status

**Executed on 2026-12-15** against the current engine - see
`baseline_report.json` in this folder (committed to the repo; all synthetic,
nothing restricted in it). Chromium turned out to already be present in
that environment, so the disk-space concern below didn't end up blocking
the run. Re-run it the same way after any future engine change:

```
pip install playwright
playwright install chromium   # only if not already present
python3 run_baseline.py --out baseline_report.json
```

**I went looking for the real "WORK" wheel reference photos mentioned as
having been used earlier in development (a Meister S1 3P is named in this
repo's own top-level README) and could not find them anywhere in the
environment** - not in uploads, not in any project folder. They were
likely only ever present in an earlier, now-expired session (possibly one
using ChatGPT, which originally built this app, rather than Claude). The
run behind `baseline_report.json` is therefore **100% synthetic** - see
the limitation below before treating it as a real-world baseline. If you
still have those photos (or any real wheel photos) on your own machine,
attach them and I'll re-run with `--photos-dir` to get a real baseline for
the categories that actually need one.

## What it covers, and what it doesn't

The parametric cases (five-spoke, six-spoke, multi-spoke, split-spoke,
deep-dish, a denser "complex mesh" case) drive the app's existing
preset/parameter builder directly - deterministic, no photo needed.

The photo/trace cases exercise the real front-photo reconstruction
pipeline, but by default with **synthetic, procedurally-drawn photos**
(the same canvas trick the app's own "Load example" button uses), not real
wheel photographs. That's enough to confirm the pipeline still runs and
produces a mesh without crashing, and to catch an engine change that
visibly breaks it - it is **not** evidence of how the tracer performs on a
real photo's lighting, reflections, noise, or an off-center shot, and it
says nothing about chrome/polished or genuinely complex multi-piece wheels
specifically (those categories matter because of how light and geometry
interact in a real photo, which a synthetic flat-shaded canvas drawing
doesn't reproduce).

For a baseline that means something for those categories, supply real
reference photos with `--photos-dir`, named to match the case (e.g.
`deep_dish.jpg`, `complex_mesh.jpg`) - the script uses a real photo in
place of the synthetic one whenever one is provided.

**Known limitation of the committed run:** without real photos, the
`simple_five_spoke`, `deep_dish`, and `complex_mesh` "photo" cases all fall
back to the exact same synthetic sample image - they are not three
different wheels, just the same trace run three times under three names.
Don't read the committed report as if it covers three distinct photo
scenarios; it covers one, plus the parametric cases, plus the deliberate
no-contrast rejection case below.

The harness also includes one **deliberately adverse** case
(`photo_adverse_no_contrast`): a flat, uniform-gray synthetic image with no
edges at all, specifically to confirm the pipeline's rejection path is
reached and recorded rather than just hoping it would be. In this run it
correctly refused (auto-calibration failed with "Set centre and rim
manually", since there's no rim edge to detect) rather than producing a
bogus mesh.
