import test from "node:test";
import assert from "node:assert/strict";
import { advanceEnemyAttack, ENEMY_ATTACK_COOLDOWN_SECONDS } from "../combat-model.mjs";

const enemy = (patch = {}) => ({ windup: 0, cooldown: 0, windupDuration: .72, ...patch });

test("enemy begins a visible wind-up instead of dealing immediate contact damage", () => {
  const next = advanceEnemyAttack(enemy(), true, .016);
  assert.deepEqual(next, { windup: .72, cooldown: 0, started: true, hit: false });
});

test("enemy attack resolves only after the wind-up expires while the player remains in range", () => {
  const first = advanceEnemyAttack(enemy({ windup: .2 }), true, .1);
  assert.equal(first.windup, .1);
  assert.equal(first.hit, false);
  const impact = advanceEnemyAttack(enemy({ windup: .1 }), true, .1);
  assert.equal(impact.windup, 0);
  assert.equal(impact.hit, true);
  assert.equal(impact.cooldown, ENEMY_ATTACK_COOLDOWN_SECONDS);
});

test("leaving attack range during the wind-up produces a miss", () => {
  const miss = advanceEnemyAttack(enemy({ windup: .1 }), false, .12);
  assert.equal(miss.hit, false);
  assert.equal(miss.windup, 0);
  assert.equal(miss.cooldown, ENEMY_ATTACK_COOLDOWN_SECONDS);
});

test("cooldown prevents a new wind-up until it has fully elapsed", () => {
  const cooling = advanceEnemyAttack(enemy({ cooldown: .2 }), true, .1);
  assert.equal(cooling.cooldown, .1);
  assert.equal(cooling.started, false);
  const ready = advanceEnemyAttack(enemy({ cooldown: .1 }), true, .1);
  assert.equal(ready.cooldown, 0);
  assert.equal(ready.started, false);
  const next = advanceEnemyAttack(enemy(), true, .016);
  assert.equal(next.started, true);
});

test("invalid attack state and elapsed time are rejected", () => {
  assert.equal(advanceEnemyAttack(enemy({ windup: -1 }), true, .1), null);
  assert.equal(advanceEnemyAttack(enemy({ windupDuration: 0 }), true, .1), null);
  assert.equal(advanceEnemyAttack(enemy(), true, -1), null);
  assert.equal(advanceEnemyAttack(enemy(), "yes", .1), null);
});
