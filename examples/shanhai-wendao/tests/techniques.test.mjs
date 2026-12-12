import test from "node:test";
import assert from "node:assert/strict";
import {
  TECHNIQUE_CATALOG, activeTechnique, createTechniqueState, equipActiveTechnique,
  isTechniqueState, learnTechnique, techniqueStats
} from "../techniques.mjs";

test("new cultivator knows the basic fire talisman", () => {
  const state = createTechniqueState();
  assert.deepEqual(state, { learned: ["fire-talisman"], active: "fire-talisman" });
  assert.equal(isTechniqueState(state, 0), true);
  assert.equal(activeTechnique(state, 0).mpCost, 18);
});

test("passive techniques unlock by realm and consume spirit stones once", () => {
  let state = createTechniqueState();
  assert.equal(learnTechnique(state, "spirit-barrier", 0, 100), null);
  const barrier = learnTechnique(state, "spirit-barrier", 1, 25);
  assert.ok(barrier);
  assert.equal(barrier.spiritStones, 5);
  state = barrier.state;
  assert.equal(learnTechnique(state, "spirit-barrier", 1, 5), null);
  assert.deepEqual(techniqueStats(state, 1), { defense: 3, maxMp: 0 });
});

test("active techniques can be equipped only after learning and unlocking", () => {
  let state = createTechniqueState();
  assert.equal(equipActiveTechnique(state, "flame-burst", 3), null);
  const learned = learnTechnique(state, "flame-burst", 3, 60);
  assert.ok(learned);
  state = equipActiveTechnique(learned.state, "flame-burst", 3);
  assert.equal(state.active, "flame-burst");
  assert.equal(activeTechnique(state, 3).powerMultiplier, 1.55);
  assert.equal(equipActiveTechnique(state, "spirit-barrier", 3), null);
});

test("technique validation rejects duplicate, locked and malformed entries", () => {
  assert.equal(isTechniqueState({ learned: ["fire-talisman", "fire-talisman"], active: "fire-talisman" }, 5), false);
  assert.equal(isTechniqueState({ learned: ["fire-talisman", "flame-burst"], active: "flame-burst" }, 2), false);
  assert.equal(isTechniqueState({ learned: ["spirit-barrier"], active: "spirit-barrier" }, 5), false);
  assert.equal(isTechniqueState({ learned: ["fire-talisman"], active: "unknown" }, 5), false);
  assert.deepEqual(TECHNIQUE_CATALOG["spirit-barrier"].stats, { defense: 3 });
});

test("learning is immutable and rejects insufficient resources or unknown ids", () => {
  const state = createTechniqueState();
  const before = structuredClone(state);
  assert.equal(learnTechnique(state, "spirit-barrier", 1, 19), null);
  assert.equal(learnTechnique(state, "unknown", 5, 100), null);
  assert.deepEqual(state, before);
});
