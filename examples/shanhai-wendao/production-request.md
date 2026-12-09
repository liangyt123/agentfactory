# AgentFactory production request — 山海问道：青岚谷

Create a new, original, browser-playable Chinese cultivation RPG. This is the first narrow product target: do not generalize into a universal game factory and do not reproduce the tutorial game one-to-one.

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
- Do not claim full tutorial parity; this is a new game using selected knowledge from the tutorial.
