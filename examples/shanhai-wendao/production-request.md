# AgentFactory production request — 山海问道：青岚谷

Create the first browser-playable Chinese cultivation RPG using the supplied tutorial as the reference outcome. Do not generalize into a universal game factory. The implementation route may differ from the tutorial, but the externally observable game result and behavior must match the reference contract.

## Reference-fidelity contract

The tutorial is an outcome reference, not an implementation blueprint.

- Do not copy the tutorial's source code, engine, framework, editor workflow, or internal architecture. A different technical route is explicitly allowed.
- Do preserve the externally observable result: scene/map composition, object placement, controls, collision behavior, animation, interaction, UI, progression, feedback, and asset appearance wherever the supplied evidence shows them.
- Keep object-specific tuning separate. A building, tree, rock, NPC, pickup, and decoration may require different collision policies, anchors, offsets, shapes, or no collider at all. Never force them into one generic default.
- Preserve exact values, ranges, conditions, order, exceptions, and before/after outcomes with source locators. Do not average, normalize, or replace them with guessed defaults.
- Mark every item as confirmed, transcript-only, visually observed, measured, unknown, or conflicting. Unknown is a blocking evidence gap, not permission to invent a plausible value.
- A different implementation passes only when browser interaction traces and visual comparison show the same reference outcome within an explicitly documented tolerance.
- The currently available subtitle transcript is not enough to confirm visual/editor settings. Until original video frames or screenshots are added and compared, the game is a provisional implementation and must not be marked as reference-faithful.

## Product intent

Deliver a compact top-down 2D xianxia RPG vertical slice with a coherent visual identity and one complete player loop. The player is 林砚, a new outer disciple entering 青岚谷. The player receives a trial from 玄清道人, gathers three 灵息草, defeats at least one corrupted beast, returns to complete the quest, and receives a reward.

## Required gameplay

- Keyboard movement in eight directions with world collision.
- A named NPC with proximity-based dialogue and a quest state transition.
- Three collectible spirit herbs and visible inventory counts.
- At least two hostile creatures with chase/attack behavior, health, player sword combat and a resource-costing spell.
- A spirit spring that restores health/resource and accumulates qi.
- Quest completion and a reward.
- Local save/load preserving meaningful progress.
- Visible health, mana, qi, currency, quest and inventory UI.

## Visual direction

Original Chinese fantasy mountain valley: layered pine forest, stone paths, a small mountain shrine, a glowing spring, muted jade/teal, moss green, warm parchment and bronze accents. The player, NPC and creatures must be visually distinct. Prefer cohesive procedural/vector art over unlicensed borrowed assets.

## Technical constraints

- Browser-first, static-hostable, no backend.
- Keep runtime dependencies minimal.
- Preserve source and tests in the repository.
- Include clear controls and local run instructions.
- Automated browser smoke test must cover the critical quest loop and save/load.
- Do not claim reference parity from a playable build alone. Reference fidelity requires a completed evidence ledger, real-input gameplay comparison, and visual comparison.

## Image-derived object collision (required for raster world assets)

Object collision follows the actual per-asset image silhouette, not a shared circle/rectangle guess. The implementation method may differ from the tutorial; preserve the same observable blocking/non-blocking result.

- Use the offline generator in `scripts/build-colliders.mjs` for raster sprites.
- Keep an exact packed pixel mask as the runtime collision source. Concavities, transparent holes and disconnected opaque components must remain meaningful; do not replace them with a convex hull.
- Extract contour rings and generate a debug overlay for human inspection. Contour simplification is for preview/export only and must not alter runtime mask collision.
- Require per-asset alpha threshold, component filtering, contour tolerance, anchor, offset, collision mode and measured world placement. Do not fill missing values with global defaults.
- If the rendered image includes shadows/glows/effects that must not collide, use a separate same-sized `mask_image` matte for that asset. Never modify the render source to force collision behavior.
- Opaque flat-background assets may use an explicit color key. Complex backgrounds require a reviewed matte; do not infer a color key.
- Preserve render and mask hashes, source evidence, and each tuning revision.
- If the actual sprite or its reference appearance is missing, leave the collider unverified and block reference-fidelity acceptance. Do not fabricate sprite inputs to make the generator appear integrated.
- The current game scene is procedurally drawn and has no world-object raster sprites. The empty manifest is intentional; current procedural colliders are provisional placeholders, not proof of image-silhouette parity.
