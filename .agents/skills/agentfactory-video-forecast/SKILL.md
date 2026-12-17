---
name: agentfactory-video-forecast
description: Predict editorial risks in an AgentFactory storyboard before rendering. Use after a typed plan exists to flag likely readability, timing or continuity problems; this is not playback review or release acceptance.
---

Compare the typed plan against the same reviewed paragraph handoff, actual asset identities, exact word reveals, and authorized carry windows. Check the actual timed progression, not whether an asset was shortlisted. Return a short list with the exact interval (inclusive start, exclusive end), the observed plan evidence, likely viewer impact, and which step should fix it. Distinguish a definite contract violation from a risk needing playback.

- Flag an image planned before its approved word or after expiry, an omitted required progression, insufficient approved reading time, an unsupported required layout, a false implication, or an unapproved transition as a blocker. Verify identity and intervals with the existing validators.
- Flag a momentary card that may be unreadable, an unnecessary return to the speaker between related states, or a long stretch with no new visual information. A long presenter interval is a playback risk only if no required progression was omitted. A known required omission is a blocker even if each slot validates. Do not treat an intentional hold as a defect merely because it stays still.
- If plan metadata cannot tell whether an image will actually be readable or aligned, request a local render of that exact boundary and name what to inspect. Do not infer an audiovisual result from plan data, move approvals, amend the storyboard, or lower quality thresholds.

Report `blocked`, `needs-playback`, or `no identified pre-render risk`. Do not downgrade a known missing requirement to needs-playback. The default CLI provides host preflight; it does not automatically call another Forecast model. Record findings explicitly when Forecast is run. None of these statuses approves delivery. The existing [delivery review](../agentfactory-video-production/references/delivery-review.md) still judges the actual output.
