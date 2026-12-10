export const ENEMY_ATTACK_COOLDOWN_SECONDS = 1.35;

export function advanceEnemyAttack(state, inRange, deltaSeconds) {
  if (!state || typeof state !== "object" || typeof inRange !== "boolean" ||
      !Number.isFinite(state.windup) || state.windup < 0 ||
      !Number.isFinite(state.cooldown) || state.cooldown < 0 ||
      !Number.isFinite(state.windupDuration) || state.windupDuration <= 0 ||
      !Number.isFinite(deltaSeconds) || deltaSeconds < 0) return null;

  let windup = state.windup;
  let cooldown = state.cooldown;
  let started = false;
  let hit = false;

  if (windup > 0) {
    windup = Math.max(0, windup - deltaSeconds);
    if (windup === 0) {
      hit = inRange;
      cooldown = ENEMY_ATTACK_COOLDOWN_SECONDS;
    }
  } else if (cooldown > 0) {
    cooldown = Math.max(0, cooldown - deltaSeconds);
  } else if (inRange) {
    windup = state.windupDuration;
    started = true;
  }

  return { windup, cooldown, started, hit };
}
