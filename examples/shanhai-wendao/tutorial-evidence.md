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
