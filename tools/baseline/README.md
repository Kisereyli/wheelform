# Reconstruction baseline harness

Section 8 of the foundation-and-release-infrastructure brief: record the
reconstruction engine's *current* behavior so a future change to it can be
measured against this snapshot - explicitly not an attempt to improve the
engine itself.

## Status

**Written, not executed.** Running it needs Playwright's Chromium
(`playwright install chromium`, roughly 150-300MB), and the environment this
was written in was already critically low on disk space (a few hundred MB
free) while doing the rest of this project's work - installing a browser
there risked breaking other things. Run it yourself:

```
pip install playwright
playwright install chromium
python3 run_baseline.py --out baseline_report.json
```

Before trusting the generated report, skim it for anything obviously wrong
(a crash caught and logged as a case, an empty mesh) - this script has only
been read-reviewed against the actual function names in `app/index.html`,
not run.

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
