import test from "node:test";
import assert from "node:assert/strict";
import { advanceEnemyAttack, enemyAttackProfile, resolvePlayerDamage, ENEMY_ATTACK_COOLDOWN_SECONDS, ENEMY_SHOCKWAVE_RECOVERY_SECONDS } from "../combat-model.mjs";

const enemy = (patch = {}) => ({ kind: "fox", windup: 0, cooldown: 0, recovery: 0, windupDuration: .72, attackType: null, nextAttackType: "strike", ...patch });

test("enemy begins a visible wind-up instead of dealing immediate contact damage", () => {
  const next = advanceEnemyAttack(enemy(), true, .016);
  assert.deepEqual(next, { windup: .72, cooldown: 0, recovery: 0, attackType: "strike", nextAttackType: "strike", resolvedType: null, started: true, hit: false });
});

test("enemy attack resolves only after the wind-up expires while the player remains in range", () => {
  const first = advanceEnemyAttack(enemy({ windup: .2, attackType: "strike" }), true, .1);
  assert.equal(first.windup, .1);
  assert.equal(first.hit, false);
  const impact = advanceEnemyAttack(enemy({ windup: .1, attackType: "strike" }), true, .1);
  assert.equal(impact.windup, 0);
  assert.equal(impact.hit, true);
  assert.equal(impact.cooldown, ENEMY_ATTACK_COOLDOWN_SECONDS);
});

test("leaving attack range during the wind-up produces a miss", () => {
  const miss = advanceEnemyAttack(enemy({ windup: .1, attackType: "strike" }), false, .12);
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


test("Stone Ape alternates a close strike and a wide telegraphed shockwave", () => {
  assert.deepEqual(enemyAttackProfile("wolf", "strike"), { type: "strike", range: 34, damage: 7, label: "蓄势" });
  assert.deepEqual(enemyAttackProfile("wolf", "shockwave"), { type: "shockwave", range: 116, damage: 14, label: "震地" });
  assert.equal(enemyAttackProfile("fox", "shockwave"), null);
  const started = advanceEnemyAttack(enemy({ kind: "wolf" }), true, .016);
  assert.equal(started.attackType, "strike");
  const strike = advanceEnemyAttack(enemy({ kind: "wolf", windup: .1, attackType: "strike" }), true, .1);
  assert.equal(strike.resolvedType, "strike");
  assert.equal(strike.nextAttackType, "shockwave");
  const wave = advanceEnemyAttack(enemy({ kind: "wolf", nextAttackType: "shockwave" }), true, .016);
  assert.equal(wave.attackType, "shockwave");
  const impact = advanceEnemyAttack(enemy({ kind: "wolf", windup: .1, attackType: "shockwave", nextAttackType: "shockwave" }), true, .1);
  assert.equal(impact.hit, true);
  assert.equal(impact.resolvedType, "shockwave");
  assert.equal(impact.nextAttackType, "strike");
});

test("Stone Ape shockwave misses when the player escapes its marked radius", () => {
  const miss = advanceEnemyAttack(enemy({ kind: "wolf", windup: .1, attackType: "shockwave", nextAttackType: "shockwave" }), false, .12);
  assert.equal(miss.hit, false);
  assert.equal(miss.nextAttackType, "strike");
});


test("Stone Ape exposes a short damage window after the shockwave resolves", () => {
  const impact = advanceEnemyAttack(enemy({ kind: "wolf", windup: .1, attackType: "shockwave", nextAttackType: "shockwave" }), true, .1);
  assert.equal(impact.recovery, ENEMY_SHOCKWAVE_RECOVERY_SECONDS);
  assert.equal(resolvePlayerDamage(46, impact), 69);
  const during = advanceEnemyAttack(enemy({ kind: "wolf", cooldown: .8, recovery: .4, nextAttackType: "strike" }), false, .1);
  assert.ok(Math.abs(during.recovery - .3) < 1e-9);
  assert.equal(resolvePlayerDamage(46, during), 69);
  const expired = advanceEnemyAttack(enemy({ kind: "wolf", cooldown: .8, recovery: .05, nextAttackType: "strike" }), false, .1);
  assert.equal(expired.recovery, 0);
  assert.equal(resolvePlayerDamage(46, expired), 46);
});

test("ordinary strikes do not create the shockwave damage window", () => {
  const impact = advanceEnemyAttack(enemy({ kind: "wolf", windup: .1, attackType: "strike" }), true, .1);
  assert.equal(impact.recovery, 0);
  assert.equal(resolvePlayerDamage(46, impact), 46);
  assert.equal(resolvePlayerDamage(46, { recovery: -1 }), null);
});


test("the eastern guardian has three distinct telegraphed attacks", () => {
  assert.deepEqual(enemyAttackProfile("guardian","strike"),{type:"strike",range:42,damage:15,label:"裂爪"});
  assert.deepEqual(enemyAttackProfile("guardian","shockwave"),{type:"shockwave",range:138,damage:24,label:"裂地"});
  assert.deepEqual(enemyAttackProfile("guardian","spirit-flare"),{type:"spirit-flare",range:198,damage:30,label:"灵焰"});
  assert.equal(enemyAttackProfile("guardian","unknown"),null);
  const state={kind:"guardian",windup:0,cooldown:0,recovery:0,windupDuration:1.05,attackType:null,nextAttackType:"strike",phase:1};
  const started=advanceEnemyAttack(state,true,.016);
  assert.equal(started.attackType,"strike");
  const strike=advanceEnemyAttack({...state,windup:.1,attackType:"strike"},true,.1);
  assert.equal(strike.nextAttackType,"shockwave");
  const wave=advanceEnemyAttack({...state,nextAttackType:"shockwave"},true,.016);
  assert.equal(wave.attackType,"shockwave");
  const flare=advanceEnemyAttack({...state,nextAttackType:"spirit-flare"},true,.016);
  assert.equal(flare.attackType,"spirit-flare");
});

test("guardian phase two increases pressure while preserving readable warning ranges", () => {
  const normal=enemyAttackProfile("guardian","spirit-flare",1);
  const enraged=enemyAttackProfile("guardian","spirit-flare",2);
  assert.equal(enraged.range,normal.range,"phase changes damage, not the telegraph footprint");
  assert.equal(enraged.damage,38);
  assert.equal(enemyAttackProfile("wolf","strike",2),null);
  const impact=advanceEnemyAttack({kind:"guardian",windup:.1,cooldown:0,recovery:0,windupDuration:.7,attackType:"spirit-flare",nextAttackType:"spirit-flare",phase:2},true,.1);
  assert.equal(impact.recovery,1.1);
  assert.equal(resolvePlayerDamage(54,impact),81);
  assert.equal(impact.nextAttackType,"strike");
});

test("guardian rejects impossible pattern and phase combinations", () => {
  const base={kind:"guardian",windup:0,cooldown:0,recovery:0,windupDuration:1,attackType:null,nextAttackType:"strike"};
  assert.equal(advanceEnemyAttack({...base,nextAttackType:"shockwave"},true,.1),null);
  assert.equal(advanceEnemyAttack({...base,phase:3},true,.1),null);
  assert.equal(advanceEnemyAttack({...base,kind:"fox",phase:2},true,.1),null);
});
