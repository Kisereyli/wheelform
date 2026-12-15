#!/usr/bin/env python3
"""
WheelForm Studio reconstruction baseline harness (section 8 of the
foundation-and-release-infrastructure brief).

This does NOT try to improve the reconstruction engine - it only records
its current behavior on a fixed set of test wheels, so a future change to
the engine can be compared against this snapshot. Nothing in app/index.html
is touched or driven differently than a real user would drive it: this
script loads the page in a real (headless) browser and calls the same
global functions (setState, setPhoto, rebuild, audit) the UI itself calls.

Two kinds of test case:
  - "parametric" cases exercise the preset/parametric wheel builder
    directly (setState + the existing preset values) - deterministic,
    needs no photo.
  - "photo" cases exercise the actual front-photo tracing/reconstruction
    pipeline (the same one real users' photos go through), using
    procedurally-generated synthetic photos (the same canvas-drawing
    technique the app's own "Load example" button already uses), NOT real
    wheel photographs.

IMPORTANT LIMITATION: synthetic photos are a convenient stand-in, not a
substitute for real ones. They're generated with simple shapes and clean
edges, which is close to the easiest case the tracer will ever see. A
baseline built only from these will not tell you how the tracer performs
on a real photo's noise, uneven lighting, reflections, or an off-center
shot - only that the pipeline still runs and produces a mesh without
crashing. The brief's named categories (deep-dish, chrome/polished, a
genuinely complex multi-piece mesh) are much more meaningfully tested with
Caleb's own reference photos of real wheels in those categories. This
script accepts a --photos-dir of real images and will use them in place of
the synthetic generator for any case you provide a matching file for (see
--help); it falls back to synthetic only when a real photo isn't supplied.

Requires: pip install playwright && playwright install chromium
(not run in the environment that produced this script - see the project's
README/status notes for why, and run it yourself before trusting its
output.)

Usage:
    python3 run_baseline.py --out baseline_report.json [--photos-dir DIR]
"""
import argparse
import json
import pathlib
import sys
import time

HERE = pathlib.Path(__file__).resolve().parent
APP_HTML = HERE.parent.parent / "app" / "index.html"

# Parametric cases: (name, preset-equivalent state overrides). These mirror
# the app's own presets (see <select id="preset"> in app/index.html) plus a
# couple of extra points the brief asks for that aren't one of the four
# built-in presets.
PARAMETRIC_CASES = [
    ("simple_five_spoke",   dict(spokes=5, split=0, sweep=0, spokeWidth=45, crown=0)),
    ("sculpted_five_spoke", dict(spokes=5, split=0, sweep=18, spokeWidth=38, crown=6)),
    ("six_spoke",           dict(spokes=6, split=0, sweep=0, spokeWidth=40, crown=2)),
    ("multi_spoke_ten",     dict(spokes=10, split=0, sweep=0, spokeWidth=20, crown=0)),
    ("split_spoke",         dict(spokes=5, split=1, sweep=8, spokeWidth=32, crown=2)),
    ("deep_dish",           dict(spokes=5, split=0, sweep=0, spokeWidth=45, lip=55, dish=60)),
    ("complex_mesh",        dict(spokes=7, split=1, sweep=24, spokeWidth=28, crown=10, detail="high")),
]

# Material-only variants (not separate geometry): finish is layered onto
# whichever base geometry is current, so these are checked against one
# representative case rather than regenerating every combination.
FINISH_CASES = ["silver", "black", "bronze", "gunmetal"]


def run(photos_dir: pathlib.Path | None, out_path: pathlib.Path):
    try:
        from playwright.sync_api import sync_playwright
    except ImportError:
        sys.exit("playwright is not installed: pip install playwright && playwright install chromium")

    if not APP_HTML.exists():
        sys.exit(f"Could not find app/index.html at {APP_HTML}")

    report = {"generated_at": time.strftime("%Y-%m-%dT%H:%M:%SZ", time.gmtime()), "cases": []}

    with sync_playwright() as p:
        browser = p.chromium.launch()
        page = browser.new_page()
        page.on("console", lambda msg: print(f"[page console] {msg.text}", file=sys.stderr) if msg.type == "error" else None)
        page.on("pageerror", lambda exc: print(f"[page error] {exc}", file=sys.stderr))
        page.goto(APP_HTML.as_uri())
        page.wait_for_selector("#meshStatus")

        for name, overrides in PARAMETRIC_CASES:
            t0 = time.time()
            page.evaluate("(o) => { setState(o); }", overrides)
            page.wait_for_timeout(50)  # let rebuild()/audit() settle
            elapsed = time.time() - t0
            quality = page.evaluate("() => quality")
            tri_count = page.evaluate("() => meshes.reduce((n,m)=>n+m.idx.length/3,0)")
            # A fingerprint of the output geometry shape, for a quick
            # same-input-same-output check across runs/engine versions -
            # not a claim that the geometry is "correct".
            fingerprint = page.evaluate(
                "() => meshes.map(m=>m.idx.length/3).join(',')"
            )
            report["cases"].append({
                "name": name,
                "kind": "parametric",
                "state_overrides": overrides,
                "generation_time_s": round(elapsed, 3),
                "triangle_count": tri_count,
                "mesh_component_fingerprint": fingerprint,
                "quality": quality,
            })
            print(f"parametric/{name}: {tri_count} tris in {elapsed:.3f}s, "
                  f"edges={quality.get('edges')} degenerate={quality.get('degenerate')}")

        for finish in FINISH_CASES:
            page.evaluate("(f) => { $('finish').value = f; rebuild(); }", finish)
            page.wait_for_timeout(30)
            quality = page.evaluate("() => quality")
            report["cases"].append({
                "name": f"finish_{finish}",
                "kind": "material",
                "quality": quality,
            })

        # Photo/trace cases. If the caller supplied real photos (named
        # <case_name>.jpg/.png in --photos-dir), use those; otherwise fall
        # back to the app's own synthetic example generator, clearly
        # labeled as synthetic in the report. Each case drives the actual
        # "Generate from photo" button (auto-calibrates if needed, then
        # traces) - the same path a real user takes - rather than just
        # loading a photo and stopping, so a rejection is an outcome this
        # harness can actually observe and record, not something it
        # silently never reaches.
        photo_case_names = ["simple_five_spoke", "deep_dish", "complex_mesh"]
        for name in photo_case_names:
            real_photo = None
            if photos_dir:
                for ext in (".jpg", ".jpeg", ".png"):
                    candidate = photos_dir / f"{name}{ext}"
                    if candidate.exists():
                        real_photo = candidate
                        break
            t0 = time.time()
            if real_photo:
                data_url = _to_data_url(real_photo)
                page.evaluate("(url) => setPhoto(0, url)", data_url)
                source = f"real:{real_photo.name}"
            else:
                page.evaluate("() => { document.getElementById('sample').click(); }")
                source = "synthetic:sample-generator"
            page.wait_for_timeout(200)
            page.evaluate("() => { document.getElementById('generate').click(); }")
            page.wait_for_timeout(200)
            elapsed = time.time() - t0
            quality = page.evaluate("() => quality")
            trace_status = page.evaluate("() => document.getElementById('traceStatus').textContent")
            rejected = page.evaluate("() => !!(quality && quality.fitInfo && quality.fitInfo.rejected)")
            trace_applied = page.evaluate("() => trace !== null")
            report["cases"].append({
                "name": f"photo_{name}",
                "kind": "photo",
                "source": source,
                "generation_time_s": round(elapsed, 3),
                "trace_status": trace_status,
                "trace_applied": trace_applied,
                "rejected": rejected,
                "quality": quality,
            })
            print(f"photo/{name} ({source}): rejected={rejected} trace_applied={trace_applied} status={trace_status!r}")

        # Deliberately adverse case: a flat, near-zero-contrast synthetic
        # "photo" that the pipeline should refuse rather than silently
        # accept - this is here specifically to confirm the rejection path
        # itself is exercised and recorded, not just the happy path.
        t0 = time.time()
        page.evaluate("""() => {
            const c = document.createElement('canvas');
            c.width = c.height = 600;
            const ctx = c.getContext('2d');
            ctx.fillStyle = '#808080';
            ctx.fillRect(0, 0, 600, 600); // uniform flat gray: no edges, no contrast anywhere
            return setPhoto(0, c.toDataURL());
        }""")
        page.wait_for_timeout(100)
        page.evaluate("() => { document.getElementById('autoCal').click(); }")
        page.wait_for_timeout(100)
        page.evaluate("() => { document.getElementById('generate').click(); }")
        page.wait_for_timeout(200)
        elapsed = time.time() - t0
        trace_status = page.evaluate("() => document.getElementById('traceStatus').textContent")
        trace_applied = page.evaluate("() => trace !== null")
        report["cases"].append({
            "name": "photo_adverse_no_contrast",
            "kind": "photo",
            "source": "synthetic:flat-gray-adversarial",
            "generation_time_s": round(elapsed, 3),
            "trace_status": trace_status,
            "trace_applied": trace_applied,
            "expected_outcome": "rejected (no usable contrast/edges to trace)",
        })
        print(f"photo/adverse_no_contrast: trace_applied={trace_applied} status={trace_status!r}")

        browser.close()

    out_path.write_text(json.dumps(report, indent=2))
    print(f"\nWrote {out_path}")


def _to_data_url(path: pathlib.Path) -> str:
    import base64
    import mimetypes
    mime = mimetypes.guess_type(str(path))[0] or "image/jpeg"
    b64 = base64.b64encode(path.read_bytes()).decode("ascii")
    return f"data:{mime};base64,{b64}"


if __name__ == "__main__":
    ap = argparse.ArgumentParser(description=__doc__, formatter_class=argparse.RawDescriptionHelpFormatter)
    ap.add_argument("--out", type=pathlib.Path, default=pathlib.Path("baseline_report.json"))
    ap.add_argument("--photos-dir", type=pathlib.Path, default=None,
                     help="Directory of real reference photos named <case>.jpg/.png, e.g. deep_dish.jpg")
    args = ap.parse_args()
    run(args.photos_dir, args.out)
