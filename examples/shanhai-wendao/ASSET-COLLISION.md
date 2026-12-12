# Per-sprite image collision pipeline

## Purpose

Generate collision geometry from the actual silhouette of each raster asset. This is an implementation route, not a claim that the tutorial used the same algorithm. The required result is the per-object collision behavior, including intentional gaps, holes, detached parts, anchors and offsets.

The runtime source of truth is an **exact packed pixel mask**. Contours are also extracted and simplified for human inspection and export, but simplification never changes runtime collision. This avoids filling concavities with a convex hull and avoids approximating an irregular silhouette with one circle.

## Current status

The game and scene editor use the same `assets/sprite-sheet-manifest.json` image registry and world configuration. World objects include the three cutout watercolor tree variants, moss rock, shrine, chest (with a separate open image), and spring. `scripts/rasterize-collision-sources.mjs` draws each exact visible PNG to its authored game display scale to produce collision source images. `scripts/build-colliders.mjs` creates exact packed alpha masks and inspection contours. Tree masks use a per-tree trunk-only frame so transparent spaces and the overhanging canopy remain walkable. Each tree instance maps to the exact species used by runtime and editor. Rocks, shrine, chest and spring use their full irregular image silhouette. Herbs, NPCs and monsters are explicitly non-blocking with separate interaction or attack ranges.

## Commands

From `examples/shanhai-wendao`:

```sh
npm install
npm run test:assets
npm run assets:colliders
npm run test:world
```

The generator writes:

- `assets/collision-data.js`: deterministic browser runtime masks.
- `assets/collision-debug/<asset-id>.collision.png`: source image with outer contour (red) and hole contour (cyan).

CI rebuilds the generated data and fails if the checked-in output is stale. When art or display scale changes, rerun the rasterizer and collider generator before testing.

## Per-asset manifest

Every asset entry must supply its own tuning. No shared collision threshold, anchor, offset or noise policy is silently applied.

```json
{
  "id": "pine-tree-01",
  "image": "sprites/pine-tree-01.png",
  "mask_source": "alpha",
  "alpha_threshold": 96,
  "min_component_area_px": 0,
  "contour_simplify_px": 1.0,
  "anchor": { "x": 48, "y": 112 },
  "offset": { "x": 0, "y": 4 },
  "collision_mode": "mask",
  "frame": { "x": 0, "y": 0, "width": 96, "height": 128 }
}
```

The values above are a schema example only, **not recommended or pre-approved tuning values**. Use measured/source-backed values for each actual asset.

- `image`: original render asset; it is never rewritten.
- `mask_source`: explicitly `alpha` or `color_key`.
- `alpha_threshold`: required integer from 1–255. Soft edges are treated according to this per-asset threshold.
- `min_component_area_px`: required non-negative integer. Set 0 to preserve every connected component; only filter specks when the decision is intentional and reviewed.
- `contour_simplify_px`: required non-negative pixel tolerance. This affects debug/export contours only, not the runtime mask.
- `anchor`: required pixel coordinate relative to the selected frame. It identifies the image pixel placed at the instance world coordinate.
- `offset`: required world-space offset applied after the anchor placement. Preserve this separately per asset.
- `collision_mode`: required `mask` or `none`. Non-blocking assets should not be added as blocking instances.
- `frame`: optional explicit sprite-sheet rectangle. If omitted, the whole PNG is used.
- `mask_image`: optional same-sized manually authored collision matte, relative to the render image. Use it when visual shadows, glows, particles or decorative pixels should not collide. Both render and matte hashes are recorded. This changes collision input only; it does not edit the render image.
- `color_key`: required `{r,g,b,tolerance}` when `mask_source` is `color_key`. Use only for a known flat background; do not guess a key for photographic/painted backgrounds.

Each placed instance in the manifest requires its own stable `id`, `asset_id`, world-space anchor position `x/y`, and positive `scale`.

## What the generator preserves

- Transparent margins and source frame coordinates.
- Concave silhouettes, enclosed holes and disconnected opaque components.
- Separate components unless a per-asset minimum-area filter explicitly removes them.
- The original render-image SHA-256 and, where supplied, the independent matte SHA-256.
- Per-asset alpha threshold, component filtering, contour tolerance, anchor and offset.
- Reproducible debug overlays for manual review.

Components use 4-neighbor connectivity for island accounting. Contour loops are traced along pixel-cell boundaries. The packed mask remains authoritative even if the simplified debug outline is imperfect.

## Review before enabling a real collider

For every new sprite:

1. Confirm the sprite and selected frame against the intended in-game object.
2. Inspect the debug overlay over the original image.
3. Check whether shadows/glows are intended to block; if not, author a dedicated matte rather than changing the render asset.
4. Verify the anchor and offset against the actual scene placement.
5. Add measured placement(s) to the manifest.
6. Test player movement against concave gaps, holes, narrow edges and detached parts in the browser.
7. Preserve the previous generated output and test result as regression evidence when tuning changes.

Until these checks are complete, keep the asset's collision state unverified. A green synthetic fixture test validates the generator mechanics; it does not prove parity with a missing tutorial sprite.
