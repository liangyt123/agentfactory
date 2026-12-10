import test from "node:test";
import assert from "node:assert/strict";
import {
  GAME_FLOW_TRANSITIONS, EDITOR_FLOW_TRANSITIONS, EDITOR_INTERACTION_TRANSITIONS, transitionState, normalizeMovementInput,
  resolvePlayerMotionState, shouldChaseEnemy, deriveQuestLifecycle,
  isValidQuestLifecycle, deriveEnemyLifecycle, deriveCultivationLifecycle
} from "../runtime-state.mjs";

test("game flow accepts only declared transitions", () => {
  assert.deepEqual(transitionState("title", "START", GAME_FLOW_TRANSITIONS), { accepted: true, state: "exploration", reason: null });
  assert.equal(transitionState("title", "PAUSE", GAME_FLOW_TRANSITIONS).accepted, false);
  assert.equal(transitionState("paused", "RESUME", GAME_FLOW_TRANSITIONS).state, "exploration");
});

test("transition guards are pure gates and rejected transitions preserve state", () => {
  const table = { locked: { UNLOCK: { target: "available", guard: context => context.keyFound === true } } };
  assert.deepEqual(transitionState("locked", "UNLOCK", table, { keyFound: false }), { accepted: false, state: "locked", reason: "guard_rejected" });
  assert.equal(transitionState("locked", "UNLOCK", table, { keyFound: true }).state, "available");
});

test("movement intent is normalized and keeps cardinal and diagonal speed equal", () => {
  const cardinal = normalizeMovementInput(1, 0), diagonal = normalizeMovementInput(1, -1);
  assert.equal(Math.hypot(cardinal.dx, cardinal.dy), 1);
  assert.ok(Math.abs(Math.hypot(diagonal.dx, diagonal.dy) - 1) < 1e-12);
  assert.equal(diagonal.facing, "up-right");
  assert.deepEqual(normalizeMovementInput(0, 0), { dx: 0, dy: 0, moving: false, facing: null });
  assert.throws(() => normalizeMovementInput(Number.NaN, 0), /finite/);
});

test("player motion state has deterministic priority and no contradictory terminal state", () => {
  assert.equal(resolvePlayerMotionState({ alive: false, attacking: true }), "dead");
  assert.equal(resolvePlayerMotionState({ attacking: true, displaced: true }), "attacking");
  assert.equal(resolvePlayerMotionState({ casting: true, displaced: true }), "casting");
  assert.equal(resolvePlayerMotionState({ displaced: true }), "moving");
  assert.equal(resolvePlayerMotionState({}), "idle");
});

test("enemy chase decision respects life, seal, windup and hysteresis boundaries", () => {
  assert.equal(shouldChaseEnemy({ distance: 100 }), true);
  assert.equal(shouldChaseEnemy({ distance: 235 }), false);
  assert.equal(shouldChaseEnemy({ distance: 30 }), false);
  assert.equal(shouldChaseEnemy({ distance: 100, dormant: true }), false);
  assert.equal(shouldChaseEnemy({ distance: 100, windingUp: true }), false);
  assert.equal(shouldChaseEnemy({ distance: 100, alive: false }), false);
});

test("quest lifecycle derives one legal phase from progression facts", () => {
  const cases = [
    [{ accepted: false, completed: false, objectivesComplete: false, unlocked: false }, "locked"],
    [{ accepted: false, completed: false, objectivesComplete: false }, "available"],
    [{ accepted: true, completed: false, objectivesComplete: false }, "active"],
    [{ accepted: true, completed: false, objectivesComplete: true }, "ready"],
    [{ accepted: true, completed: true, objectivesComplete: true }, "completed"]
  ];
  for (const [facts, expected] of cases) {
    const actual = deriveQuestLifecycle(facts);
    assert.equal(actual, expected);
    assert.equal(isValidQuestLifecycle(actual), true);
  }
});

test("enemy lifecycle is derived from combat phase before locomotion", () => {
  assert.equal(deriveEnemyLifecycle({ alive: false, moving: true }), "dead");
  assert.equal(deriveEnemyLifecycle({ dormant: true, moving: true }), "dormant");
  assert.equal(deriveEnemyLifecycle({ windup: .2, moving: true }), "windup");
  assert.equal(deriveEnemyLifecycle({ recovery: .2 }), "recovery");
  assert.equal(deriveEnemyLifecycle({ cooldown: .2 }), "cooldown");
  assert.equal(deriveEnemyLifecycle({ moving: true }), "chasing");
  assert.equal(deriveEnemyLifecycle({}), "idle");
});

test("cultivation lifecycle distinguishes experience, materials and ritual-site gates", () => {
  const base = { realm: 0, maxRealm: 11, xp: 100, requiredXp: 100 };
  assert.equal(deriveCultivationLifecycle({ ...base, resourcesAvailable: false, atRitualSite: true }), "awaiting_materials");
  assert.equal(deriveCultivationLifecycle({ ...base, resourcesAvailable: true, atRitualSite: false }), "awaiting_ritual_site");
  assert.equal(deriveCultivationLifecycle({ ...base, resourcesAvailable: true, atRitualSite: true }), "ready_to_breakthrough");
  assert.equal(deriveCultivationLifecycle({ ...base, xp: 99, resourcesAvailable: true, atRitualSite: true }), "cultivating");
  assert.equal(deriveCultivationLifecycle({ ...base, realm: 11, resourcesAvailable: true, atRitualSite: true }), "mastered");
  assert.equal(deriveCultivationLifecycle({ ...base, xp: -1 }), "invalid");
});

test("editor mode changes are explicit and cannot enter unknown tools", () => {
  assert.equal(transitionState("map", "OPEN_COLLISION", EDITOR_FLOW_TRANSITIONS).state, "collision");
  assert.equal(transitionState("collision", "OPEN_MAP", EDITOR_FLOW_TRANSITIONS).state, "map");
  assert.equal(transitionState("map", "OPEN_PREVIEW", EDITOR_FLOW_TRANSITIONS).accepted, false);
});

test("editor pointer and save interactions reject invalid event order and duplicate completion", () => {
  assert.equal(transitionState("idle", "END_POINTER", EDITOR_INTERACTION_TRANSITIONS).accepted, false);
  assert.equal(transitionState("idle", "BEGIN_PAINT", EDITOR_INTERACTION_TRANSITIONS).state, "painting");
  assert.equal(transitionState("painting", "BEGIN_PAINT", EDITOR_INTERACTION_TRANSITIONS).accepted, false);
  assert.equal(transitionState("painting", "END_POINTER", EDITOR_INTERACTION_TRANSITIONS).state, "idle");
  assert.equal(transitionState("idle", "BEGIN_SAVE", EDITOR_INTERACTION_TRANSITIONS).state, "saving");
  assert.equal(transitionState("saving", "SAVE_SUCCESS", EDITOR_INTERACTION_TRANSITIONS).state, "idle");
  assert.equal(transitionState("idle", "SAVE_SUCCESS", EDITOR_INTERACTION_TRANSITIONS).accepted, false);
  assert.equal(transitionState("saving", "SAVE_FAILURE", EDITOR_INTERACTION_TRANSITIONS).state, "idle");
});

test("cancelled editor pointer gestures return to idle without entering save or preview", () => {
  assert.equal(transitionState("selecting", "CANCEL", EDITOR_INTERACTION_TRANSITIONS).state, "idle");
  assert.equal(transitionState("painting", "CANCEL", EDITOR_INTERACTION_TRANSITIONS).state, "idle");
  assert.equal(transitionState("painting", "BEGIN_PREVIEW", EDITOR_INTERACTION_TRANSITIONS).accepted, false);
});
