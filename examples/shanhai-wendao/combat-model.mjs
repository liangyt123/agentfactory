export const ENEMY_ATTACK_COOLDOWN_SECONDS = 1.35;
export const ENEMY_SHOCKWAVE_RECOVERY_SECONDS = .85;
export const GUARDIAN_SPIRIT_FLARE_RECOVERY_SECONDS = 1.1;

const STRIKE = Object.freeze({ type: "strike", range: 34, damage: 7, label: "蓄势" });
const SHOCKWAVE = Object.freeze({ type: "shockwave", range: 116, damage: 14, label: "震地" });
const GUARDIAN_ATTACKS = Object.freeze({
  strike: Object.freeze({ type: "strike", range: 42, damage: 15, label: "裂爪" }),
  shockwave: Object.freeze({ type: "shockwave", range: 138, damage: 24, label: "裂地" }),
  "spirit-flare": Object.freeze({ type: "spirit-flare", range: 198, damage: 30, label: "灵焰" })
});
const GUARDIAN_PATTERN = Object.freeze(["strike", "shockwave", "spirit-flare"]);

function validPattern(kind, pattern) {
  if (kind === "fox") return pattern === "strike";
  if (kind === "wolf") return pattern === "strike" || pattern === "shockwave";
  return kind === "guardian" && Object.hasOwn(GUARDIAN_ATTACKS, pattern);
}

export function enemyAttackProfile(kind, pattern = "strike", phase = 1) {
  if (!Number.isInteger(phase) || (phase !== 1 && phase !== 2) ||
      (kind !== "guardian" && phase !== 1)) return null;
  const profile = kind === "fox" && pattern === "strike" ? STRIKE
    : kind === "wolf" && pattern === "strike" ? STRIKE
    : kind === "wolf" && pattern === "shockwave" ? SHOCKWAVE
    : kind === "guardian" ? GUARDIAN_ATTACKS[pattern] : null;
  if (!profile) return null;
  return kind === "guardian" && phase === 2
    ? { ...profile, damage: Math.ceil(profile.damage * 1.25) }
    : profile;
}

export function advanceEnemyAttack(state, inRange, deltaSeconds) {
  const phase = state?.phase ?? 1;
  if (!state || typeof state !== "object" || typeof inRange !== "boolean" ||
      !["fox", "wolf", "guardian"].includes(state.kind) ||
      !validPattern(state.kind, state.nextAttackType) ||
      !(state.attackType === null || state.attackType === undefined || validPattern(state.kind, state.attackType)) ||
      (state.kind !== "guardian" && phase !== 1) ||
      !Number.isInteger(phase) || (phase !== 1 && phase !== 2) ||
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
      if (state.kind === "guardian") {
        const index = GUARDIAN_PATTERN.indexOf(resolvedType);
        nextAttackType = GUARDIAN_PATTERN[(index + 1) % GUARDIAN_PATTERN.length];
      }
      if (resolvedType === "shockwave") recovery = ENEMY_SHOCKWAVE_RECOVERY_SECONDS;
      if (resolvedType === "spirit-flare") recovery = GUARDIAN_SPIRIT_FLARE_RECOVERY_SECONDS;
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
