# Reconstruction development: exterior-background anchoring

Development commit: 5eaf331610a0c4cccab4dab12bccedbfa8e0ea64.

The initial Otsu threshold could treat bright highlights on actual metal as openings. In automatic mode, when the outside background's 5th–95th percentile luminance range is at most 24 levels, the new code uses a threshold 12 levels inward from the background distribution. It keeps the existing Otsu result if the new threshold produces a nearly empty or full spoke-band mask. Manual and transparent-background paths are unchanged.

## Preliminary regression results

Three existing straight-on reference images were evaluated using identical approximate outer-rim calibrations derived from the visible wheel bounds. Both old and new generated geometry were also independently projected onto the same fixed light-background threshold (235), restricted to the existing 0.42–0.76 radius scoring band. This is a photographic mask proxy, NOT hand-labelled ground truth or 3D accuracy.

| Reference | Old fixed-mask IoU | New fixed-mask IoU | Count | Boundary/nonmanifold edges | Degenerate triangles |
|---|---:|---:|---:|---:|---:|
| Meister S1 3P / image(2).png | 63.91% | 71.58% | 5 | 0 | 0 |
| Emotion CR 2P / image(4).png (six-spoke reference) | 60.47% | 61.06% | 6 | 0 | 0 |
| Emotion / image(6).png (nine-spoke reference) | 93.59% | 93.65% | 9 | 0 | 0 |

No JS page errors in the six fixed-mask runs. Two additional complex references (image(8).png and image.png) still did not produce accepted traces. Full benchmark not completed. No raw third-party reference images are committed. No Windows runtime or game import test has been performed for this change.

Next priority: branch-aware contour reconstruction on fixed, manually validated masks; preserve the simple-spoke baseline and reject unsupported shapes. Depth is still manually estimated.
