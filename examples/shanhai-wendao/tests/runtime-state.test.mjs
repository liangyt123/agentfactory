import test from "node:test";
import assert from "node:assert/strict";
import {
  GAME_FLOW_TRANSITIONS, transitionState, normalizeMovementInput,
  resolvePlayerMotionState, shouldChaseEnemy, deriveQuestLifecycle,
  isValidQuestLifecycle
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
