# AgentFactory Game Studio

A local-first authoring workspace for generated top-down 2D browser games. This editor is an AgentFactory engineering decision, not a claim about an editor shown in the source tutorial.

## Why this editor exists

The tutorial provides no editor video that can be faithfully reproduced. We therefore design the editor around the output contract the game must satisfy:

- scenes and tile layers with explicit walkability;
- imported assets with dimensions, SHA-256 identity, per-asset collision mode, alpha threshold, anchor and offset;
- player, NPC, enemy, prop and pickup entities;
- dialogue graphs and quest dependencies;
- inventory items, equipment slots, stat modifiers and skills;
- executable acceptance scenarios with state assertions.

The editor is deliberately data-first. It does not pretend to be a general-purpose visual game engine or copy an unseen editor UI.

## Run

From the repository root:

```sh
python3 -m http.server 8080
```

Open `http://localhost:8080/studio/`. The editor runs entirely in the browser. Import and export use local files; no project data is uploaded.

## Authoring flow

1. Create or import a `agentfactory.game-project/v1` JSON project.
2. Paint scene tilemaps and set tile walkability.
3. Add assets and explicitly choose a collision policy per asset. Use `none` for decoration, `alpha_mask` for irregular silhouettes, or a deliberately authored polygon/circle/rectangle.
4. Place entities and link NPCs to dialogue graphs.
5. Define quests with explicit objectives, prerequisites and item rewards.
6. Define items, equipment slots, stat modifiers and skills.
7. Add at least one acceptance scenario that performs real player actions and asserts resulting game state.
8. Export the project JSON and run the authoritative Go validator in AgentFactory.

## Collision authoring rule

There is no universal collision default. Every asset carries its own profile. The anchor is normalized to the source image (0..1); offsets are explicit. Alpha masks preserve transparent gaps and concavities at runtime. Polygon geometry is an intentional authored alternative, not a replacement guessed by the generator. Decorations may explicitly have no collider.

## Validation boundary

The browser validator gives immediate feedback while editing. AgentFactory's Go `DecodeGameProject` / `ValidateGameProject` is the authoritative structural validator and rejects unknown JSON fields, unsafe asset paths, missing cross-references, malformed map dimensions, quest cycles, and acceptance scenarios without actions/assertions.

Passing this schema is not game acceptance. Generated games must still build, launch, run their acceptance scenarios in a real browser, preserve failure screenshots/traces, and pass independent visual and gameplay review. A schema-valid project is never described as a playable or tutorial-faithful game by itself.
