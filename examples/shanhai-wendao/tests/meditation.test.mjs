import test from "node:test";
import assert from "node:assert/strict";
import { createProgressionState } from "../progression.mjs";
import {
  MEDITATION_COOLDOWN_SECONDS, MEDITATION_QI_COST, advanceMeditationCooldown,
  createMeditationState, isMeditationState, practiceMeditation
} from "../meditation.mjs";

test("meditation consumes qi and grants realm-scaled cultivation experience", () => {
  const result = practiceMeditation(createMeditationState(), createProgressionState(), 20);
  assert.equal(result.ok, true);
  assert.equal(result.qi, 20 - MEDITATION_QI_COST);
  assert.equal(result.gained, 10);
  assert.deepEqual(result.progression, { realm: 0, xp: 10 });
  assert.equal(result.state.cooldown, MEDITATION_COOLDOWN_SECONDS);
  assert.equal(result.state.sessions, 1);
});

test("meditation cannot be repeated during cooldown or without qi", () => {
  const first = practiceMeditation(createMeditationState(), createProgressionState(), 30);
  const cooling = practiceMeditation(first.state, first.progression, first.qi);
  assert.equal(cooling.ok, false);
  assert.equal(cooling.reason, "cooldown");
  const noQi = practiceMeditation(createMeditationState(), createProgressionState(), 7);
  assert.equal(noQi.ok, false);
  assert.equal(noQi.reason, "qi");
  assert.equal(noQi.qi, 7);
});

test("cooldown advances only by non-negative simulation time", () => {
  const first = practiceMeditation(createMeditationState(), createProgressionState(), 30);
  const next = advanceMeditationCooldown(first.state, 10);
  assert.equal(next.cooldown, 15);
  assert.equal(advanceMeditationCooldown(next, 30).cooldown, 0);
  assert.throws(() => advanceMeditationCooldown(next, -1), TypeError);
});

test("meditation experience carries across realm progression", () => {
  const progression = { realm: 0, xp: 95 };
  const result = practiceMeditation(createMeditationState(), progression, 20);
  assert.deepEqual(result.progression, { realm: 0, xp: 105 });
  assert.deepEqual(result.breakthroughs, []);
  assert.equal(result.breakthroughReady, true);
  assert.equal(result.gained, 10);
});

test("meditation state rejects malformed cooldowns and session counts", () => {
  assert.equal(isMeditationState(createMeditationState()), true);
  assert.equal(isMeditationState({ cooldown: 26, sessions: 0 }), false);
  assert.equal(isMeditationState({ cooldown: -1, sessions: 0 }), false);
  assert.equal(isMeditationState({ cooldown: 0, sessions: -1 }), false);
  assert.equal(isMeditationState({ cooldown: 0, sessions: 1.5 }), false);
});

test("meditation stops granting experience once a realm breakthrough is pending",()=>{
 const ready={realm:0,xp:100};
 const result=practiceMeditation(createMeditationState(),ready,30);
 assert.equal(result.ok,false);
 assert.equal(result.reason,"breakthrough");
 assert.deepEqual(result.progression,ready);
 assert.equal(result.qi,30);
});
