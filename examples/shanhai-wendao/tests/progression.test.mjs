import test from "node:test";
import assert from "node:assert/strict";
import { REALM_STAGES, awardExperience, breakthroughProgression, createProgressionState, experienceRequired, isProgressionState, realmProgress, realmStats } from "../progression.mjs";

test("a new character starts at the first Qi Refining stage", () => {
  const state = createProgressionState();
  assert.deepEqual(state, { realm: 0, xp: 0 });
  assert.equal(REALM_STAGES[state.realm], "炼气一层");
  assert.equal(experienceRequired(state.realm), 100);
  assert.equal(isProgressionState(state), true);
  assert.deepEqual(realmProgress(state), { current: 0, required: 100, fraction: 0 });
});
test("experience accumulates without automatically changing realm", () => {
  const first = awardExperience(createProgressionState(), 99);
  assert.deepEqual(first.state, { realm: 0, xp: 99 });
  assert.deepEqual(first.breakthroughs, []);
  const second = awardExperience(first.state, 1);
  assert.deepEqual(second.state, { realm: 0, xp: 100 });
  assert.deepEqual(second.breakthroughs, []);
  assert.equal(second.breakthroughReady, true);
  assert.equal(isProgressionState(second.state), true);
});
test("large rewards preserve all experience while waiting for explicit breakthroughs", () => {
  const result = awardExperience({ realm: 0, xp: 90 }, 250);
  assert.deepEqual(result.state, { realm: 0, xp: 340 });
  assert.deepEqual(result.breakthroughs, []);
  assert.equal(result.breakthroughReady, true);
});
test("realm breakthroughs derive character resource ceilings", () => {
  assert.deepEqual(realmStats(0), { maxHp: 100, maxMp: 60 });
  assert.deepEqual(realmStats(1), { maxHp: 112, maxMp: 66 });
  assert.deepEqual(realmStats(REALM_STAGES.length - 1), { maxHp: 232, maxMp: 126 });
});
test("the final stage caps progression without leaving an invalid overflow state", () => {
  const last = REALM_STAGES.length - 1;
  const result = awardExperience({ realm: last - 1, xp: experienceRequired(last - 1) - 1 }, 100000);
  assert.equal(result.state.realm,last-1,"experience must not skip the final breakthrough ritual");
  assert.equal(result.breakthroughReady,true);
  const final = breakthroughProgression(result.state);
  assert.deepEqual(final.state,{realm:last,xp:0});
  assert.equal(realmProgress(final.state).fraction,1);
  assert.equal(isProgressionState(final.state),true);
  assert.deepEqual(awardExperience(final.state,1000).state,final.state,"the final realm caps further experience");
});
test("invalid states and unsafe rewards are rejected", () => {
  assert.equal(isProgressionState({ realm: 0, xp: 100 }), true);
  assert.equal(isProgressionState({ realm: 999, xp: 0 }), false);
  assert.throws(() => awardExperience({ realm: 0, xp: 0 }, -1), TypeError);
  assert.throws(() => awardExperience({ realm: 0, xp: 99 }, Number.MAX_SAFE_INTEGER), RangeError);
});

test("realm advances only when the explicit breakthrough action is applied", () => {
  const ready = awardExperience({ realm: 0, xp: 90 }, 10).state;
  const next = breakthroughProgression(ready);
  assert.deepEqual(next, { state: { realm: 1, xp: 0 }, realm: 1, name: "炼气二层" });
  assert.deepEqual(ready, { realm: 0, xp: 100 }, "breakthrough must not mutate the source progression");
  assert.equal(breakthroughProgression({ realm: 0, xp: 99 }), null);
});
