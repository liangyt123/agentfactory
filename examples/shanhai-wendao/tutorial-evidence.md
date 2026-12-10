# Tutorial evidence ledger — collision and anchor tuning

## Source status

- Source artifacts recovered from the prior project input: `output.srt` and `output.json`.
- `output.json` contains word-level ASR timestamps.
- **Modality available here:** transcript only.
- **Missing:** original video frames, editor screenshots, asset images, and a before/after screen recording for this passage.
- Therefore the entries below are leads from speech recognition, not confirmed editor state or measured game behavior. Do not silently repair ASR wording or infer numeric settings.

## Time-coded evidence

| Video time | Transcript clue (verbatim ASR text) | Safe interpretation | Status |
|---|---|---|---|
| 24:13.100–24:14.620 | “它這個一個碰撞點” | A collision point/region is being discussed for an object. Exact UI control and geometry are unknown. | transcript-only |
| 25:02.910–25:04.390 | “透過調整這裡的錨點” | The anchor is adjusted. Which anchor (sprite origin, collider anchor, or placement pivot) is not established by speech alone. | transcript-only |
| 25:06.660–25:08.800 | “給切換它這個碰撞的 / 一個東西” | A collision-related option/object is switched. The precise control is unclear. | transcript-only |
| 25:18.060–25:19.480 | “到底有沒有用 / 有沒有起作用” | The tutorial explicitly checks whether the adjustment takes effect. This implies a verification step, not just setting a value. | transcript-only |
| 25:20.520–25:21.800 | “還有這種巨型的” | ASR rendered a shape word as “巨型”; it may be another shape name, but that cannot be assumed. | ambiguous ASR |
| 25:26.010–25:27.330 | “還有這種圓形的” | A circular collision shape is mentioned. Its radius and target object are not available in the transcript. | transcript-only |
| 25:27.330–25:32.350 | “還無碰撞 / 就直接沒有碰撞的” | At least one object/asset may intentionally have no collision. Which object is unknown. | transcript-only |

## Additional source-specific clues

These entries are also transcript-only. They are not a complete specification of the video, and their exact visual meaning still requires frame review.

| Video time | Transcript clue | What must be preserved | What is still unknown |
|---|---|---|---|
| 01:33–01:47 | The tutorial praises the map and says character movement is smooth and supports eight directions. | Map presentation quality, smooth movement, eight-direction behavior. | Actual map composition, dimensions, movement speed, animation frame rate and camera behavior. |
| 17:21–17:31 | A large seamless map is discussed. | Large-map continuity and seamless transitions are part of the outcome. | Chunking method, world dimensions, streaming strategy, edge treatment and performance target. |
| 19:28–19:31 | Map editor and item editor are mentioned. | Map placement and item placement are distinct authoring concerns in the demonstrated workflow. | Exact editor features and whether they are runtime tools or authoring tools. |
| 21:41–21:45 | Objects are placed on the map and previewed. | Object placement must be checked in the scene, not only generated as isolated assets. | Placement coordinates, layer order, snapping and preview rules. |
| 33:04–35:50 | The scene and character movement are tested; an eight-direction walking image is prepared. | The character must actually walk on the map in eight directions. | Exact sprite-sheet dimensions, frame order, frame duration and diagonal animation mapping. |
| 43:01–43:05 | Each asset inside a sprite-sheet cell must not exceed that cell. | Sprite-sheet cell boundaries are a hard asset contract. | Exact grid dimensions, padding, transparency and export settings. |
| 49:02–49:07 | The map is judged too small and the tutorial asks to enlarge it. | Map scale is an iterated quality decision, not a fixed default. | Final dimensions and how much larger it became. |
| 01:01:24–01:01:58 | Missing foot shadow is called unrealistic; a shadow is added, then judged too solid and adjusted. | Shadow presence and appearance are tuned by visual inspection. | Exact opacity, blur, offset, color and which asset uses this shadow. |
| 01:10:38–01:11:19 | Combat character dynamic effects and a battle pose are discussed, including a left-facing pose. | Combat stance and directional pose are distinct from the ordinary walking pose. | Exact frame sets, timing, transition rules and effect layering. |
| 01:19:31–01:19:36 | A monster asset is generated. | Monster art is a separate asset-generation task. | Monster identity, size, animation and collision policy. |
| 01:20:39–01:20:51 | Smoke/light/dust around the character are removed, body-only output is retained, and a black outline is added for cutout. | Asset extraction has explicit cleanup and outline requirements. | Which final sprites use the outline and whether it remains in-game or is only a cutout aid. |
| 01:31:06–01:31:09 | An NPC asset is generated. | NPC art is a separate asset task. | NPC count, style, animation, dimensions and interaction footprint. |
| 01:35:15–01:35:27 | A prompt says not to include a shadow; the resulting asset has no shadow. | Some assets intentionally require no shadow. | Which asset this applies to. It must not be generalized to the player or all objects. |

### Important non-generalization examples

- One passage says the player foot shadow is missing and should be added/adjusted; a later passage explicitly says a particular asset should have no shadow. These are not contradictory global rules. They have different asset scopes, which are currently unknown.
- The map is described as too small and then enlarged, but no final size is spoken. Do not invent a tile count or resolution.
- The tutorial mentions eight-direction movement and a sprite sheet, but the transcript alone does not reveal the exact row/column layout or frame timing.
- A battle pose is discussed separately from walking. Do not reuse one pose for all states just because the implementation is simpler.
- Asset cleanup (remove surrounding VFX, retain body, add outline) may be a generation/cutout step rather than an in-game visual effect. Confirm from frames before applying it globally.

## Protected details — do not generalize

1. Collision is configured at object/asset level, not safely assumed to be one universal shape.
2. Anchor adjustment is a separate operation whose meaning and offset must be confirmed visually.
3. Shape choice appears to vary; a circular option is explicitly mentioned. The earlier ASR shape term is ambiguous and must not be normalized to “rectangle” without frame evidence.
4. Some objects may intentionally have no collision. Do not add a collider to every visible object by default.
5. The tutorial checks whether the change actually works. A configuration value alone is not acceptance; runtime contact/overlap behavior must be tested.
6. No numeric radius, offset, anchor coordinate, or collision mask can be recovered from this transcript passage. Leave those values unknown until the frames or an actual experiment establish them.

## Required follow-up evidence

- Capture the original video around 24:10–25:40, including the editor inspector, selected object, anchor/pivot visualization, collider outline, and game view.
- Identify which asset is selected for each adjustment.
- Record the exact collider type, anchor/pivot, offsets, dimensions/radius, and whether collision is enabled or disabled.
- Capture before/after screenshots and a short real-input test showing the player/object interaction.
- Keep each object's policy separate. A result for one asset must not be generalized to other assets without evidence.

## Acceptance rule

This ledger remains **incomplete** until the missing frames are reviewed and the object-specific settings are mapped to executable tests. A different implementation technology is allowed, but the resulting collision, placement, and interaction behavior must match the observed reference.


## User-confirmed project requirement (separate from video evidence)

The project owner clarified in the implementation discussion that object collision is based on the shape/edge of the image itself, rather than assuming a circle or rectangle for every object. The tutorial's specific implementation method is not mandatory: a different or better technical route is allowed if the observable collision result is preserved.

This is a confirmed project requirement, **not additional visual evidence from the source video**. The original video frames and actual world-object sprite files are still missing. Do not assign image-specific thresholds, anchors, offsets, object identities, shadow treatment or collision policies until the corresponding assets and reference observations are available.

The implementation route added to this branch uses an offline per-asset PNG pipeline. It preserves the exact thresholded pixel mask for runtime collision and emits contours/debug overlays for review. It does not replace the source evidence ledger or mark the tutorial's collision settings as learned.
