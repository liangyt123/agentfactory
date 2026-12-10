# Runtime State Model

This document defines the first explicit state-model boundary for the Shanhai Wendao runtime. It is intentionally a small domain model, not a generic state-machine framework.

## Design rules

- A state describes observable behavior; counters such as HP, XP, cooldowns and coordinates remain data, not duplicate state flags.
- Transition guards are pure predicates. They must not mutate the world.
- A rejected transition preserves the current state and returns a reason.
- State changes and their side effects happen in one event/update step; the next input is processed only after the current handler completes.
- Independent concerns remain separate. Game flow does not absorb player locomotion, enemy combat, quest progression, or editor history into one giant machine.
- Derived lifecycle values are for decisions, HUD and diagnostics. Persistent domain data remains the source of truth.

## Current domains and implementation status

| Domain | Explicit lifecycle | Implementation |
|---|---|---|
| Game flow | title, exploration, dialogue, paused, dead, completed | runtime-state.mjs transitions; setMode dispatches only declared transitions |
| Player motion | idle, moving, attacking, casting, dead | normalized input and resolvePlayerMotionState; actual displacement is authoritative |
| Enemy | dormant, idle, chasing, windup, cooldown, recovery, dead | shouldChaseEnemy, combat-model.mjs, deriveEnemyLifecycle |
| Quest | locked, available, active, ready, completed | deriveQuestLifecycle; quest-model.mjs validates objective invariants |
| Cultivation | cultivating, awaiting_materials, awaiting_ritual_site, ready_to_breakthrough, mastered | deriveCultivationLifecycle; breakthrough.mjs performs resource and realm transition |
| Editor | selecting, painting, object_transform, collision_edit, preview, saving, dirty/error | Not yet migrated; current editor uses direct UI/data operations |

## Important invariants

### Game flow
- Only transitions listed in GAME_FLOW_TRANSITIONS are accepted.
- Dialogue and pause suspend world simulation.
- Closing dialogue and resuming pause return to exploration; arbitrary mode jumps are rejected.

### Player
- Input is normalized before applying speed, so diagonal and cardinal input have equal intended speed.
- moving is derived from actual collision-resolved displacement, never from key state alone.
- Animation state is derived from life/action/displacement and is not saved as persistent progression.

### Enemy
- Dead and dormant enemies never chase.
- Enemies do not chase while a windup is active.
- Attack windup, cooldown and recovery are owned by combat-model.mjs; chase is a separate movement decision.
- deriveEnemyLifecycle is a read-only projection of authoritative values.

### Quest
- A completed quest must have been accepted and all objectives completed.
- An unaccepted quest cannot have recorded objectives.
- Prerequisite completion determines whether the next quest is locked or available.

### Cultivation
- Experience alone never changes realm.
- Breakthrough requires sufficient XP, all materials, spirit stones, and the ritual location.
- performBreakthrough returns new progression and inventory together; failed attempts consume nothing.

## Verification

Run:

    npm run test:runtime-state
    npm run test:quests
    npm run test:combat
    npm run test:breakthrough
    npm run test:e2e

The browser smoke test must use real keyboard/touch input. Its failure artifact includes the last authoritative game snapshot so input state, displacement, enemy lifecycle and cultivation/quest lifecycle can be inspected without relaxing assertions.

## Next migration

1. Finish converting the first legacy scalar quest (kill counter plus accepted/completed flags) into the same objective lifecycle without changing rewards or save semantics.
2. Add editor undo/redo as a document command history separate from pointer/save interaction state.
3. Add deterministic interrupted-write and draft-recovery browser tests, including storage quota failures.
4. Only then add more content to White Cloud Peak through AgentFactory's production pipeline.
