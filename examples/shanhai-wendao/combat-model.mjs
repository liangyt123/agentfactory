export const ENEMY_ATTACK_COOLDOWN_SECONDS = 1.35;
export const ENEMY_SHOCKWAVE_RECOVERY_SECONDS = .85;

const STRIKE = Object.freeze({ type: "strike", range: 34, damage: 7, label: "蓄势" });
const SHOCKWAVE = Object.freeze({ type: "shockwave", range: 116, damage: 14, label: "震地" });

export function enemyAttackProfile(kind, pattern = "strike") {
  if (kind !== "fox" && kind !== "wolf") return null;
  if (pattern === "strike") return STRIKE;
  if (kind === "wolf" && pattern === "shockwave") return SHOCKWAVE;
  return null;
}

export function advanceEnemyAttack(state, inRange, deltaSeconds) {
  if (!state || typeof state !== "object" || typeof inRange !== "boolean" ||
      !["fox", "wolf"].includes(state.kind) ||
      !["strike", "shockwave"].includes(state.nextAttackType) ||
      (state.kind === "fox" && state.nextAttackType !== "strike") ||
      !(state.attackType === null || state.attackType === undefined || enemyAttackProfile(state.kind, state.attackType)) ||
      !Number.isFinite(state.windup) || state.windup < 0 ||
      !Number.isFinite(state.recovery ?? 0) || (state.recovery ?? 0) < 0 ||
      !Number.isFinite(state.cooldown) || state.cooldown < 0 ||
      !Number.isFinite(state.windupDuration) || state.windupDuration <= 0 ||
      !Number.isFinite(deltaSeconds) || deltaSeconds < 0 ||
      (state.windup > 0 && !state.attackType)) return null;

  let windup = state.windup;
  let cooldown = state.cooldown;
  let recovery = Math.max(0, (state.recovery ?? 0) - deltaSeconds);
  let attackType = state.attackType ?? null;
  let nextAttackType = state.nextAttackType;
  let resolvedType = null;
  let started = false;
  let hit = false;

  if (windup > 0) {
    windup = Math.max(0, windup - deltaSeconds);
    if (windup === 0) {
      resolvedType = attackType;
      hit = inRange;
      cooldown = ENEMY_ATTACK_COOLDOWN_SECONDS;
      attackType = null;
      if (state.kind === "wolf") nextAttackType = resolvedType === "shockwave" ? "strike" : "shockwave";
      if (resolvedType === "shockwave") recovery = ENEMY_SHOCKWAVE_RECOVERY_SECONDS;
    }
  } else if (cooldown > 0) {
    cooldown = Math.max(0, cooldown - deltaSeconds);
  } else if (inRange) {
    attackType = nextAttackType;
    windup = state.windupDuration;
    started = true;
  }

  return { windup, cooldown, recovery, attackType, nextAttackType, resolvedType, started, hit };
}

export function resolvePlayerDamage(baseDamage, enemyState) {
  if (!Number.isFinite(baseDamage) || baseDamage <= 0 || !enemyState ||
      !Number.isFinite(enemyState.recovery ?? 0) || (enemyState.recovery ?? 0) < 0) return null;
  return Math.max(1, Math.round(baseDamage * ((enemyState.recovery ?? 0) > 0 ? 1.5 : 1)));
}
