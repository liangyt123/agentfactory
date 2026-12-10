import { awardExperience, createProgressionState, experienceRequired, isProgressionState } from "./progression.mjs";

export const MEDITATION_QI_COST = 8;
export const MEDITATION_COOLDOWN_SECONDS = 25;

export function createMeditationState() {
  return { cooldown: 0, sessions: 0 };
}

export function isMeditationState(state) {
  return !!state && typeof state === "object" && !Array.isArray(state) &&
    Object.keys(state).length === 2 &&
    Number.isFinite(state.cooldown) && state.cooldown >= 0 &&
    state.cooldown <= MEDITATION_COOLDOWN_SECONDS &&
    Number.isSafeInteger(state.sessions) && state.sessions >= 0;
}

export function advanceMeditationCooldown(state, elapsedSeconds) {
  if (!isMeditationState(state) || !Number.isFinite(elapsedSeconds) || elapsedSeconds < 0) {
    throw new TypeError("meditation state and elapsed time must be valid");
  }
  return { ...state, cooldown: Math.max(0, state.cooldown - elapsedSeconds) };
}

export function practiceMeditation(state, progression, qi) {
  if (!isMeditationState(state) || !isProgressionState(progression) ||
      !Number.isFinite(qi) || qi < 0 || qi > 100) {
    throw new TypeError("meditation inputs must be valid");
  }
  if (progression.realm < 11 && progression.xp >= experienceRequired(progression.realm)) return { ok: false, reason: "breakthrough", state, progression, qi, gained: 0, breakthroughs: [], breakthroughReady: progression.realm < 11 && progression.xp >= experienceRequired(progression.realm) };
  if (state.cooldown > 0) return { ok: false, reason: "cooldown", state, progression, qi, gained: 0, breakthroughs: [], breakthroughReady: false };
  if (qi < MEDITATION_QI_COST) return { ok: false, reason: "qi", state, progression, qi, gained: 0, breakthroughs: [] };
  if (progression.realm >= 11) return { ok: false, reason: "mastery", state, progression, qi, gained: 0, breakthroughs: [] };
  const gained = 10 + progression.realm * 2;
  const advancement = awardExperience(progression, gained);
  return {
    ok: true, reason: null,
    state: { cooldown: MEDITATION_COOLDOWN_SECONDS, sessions: state.sessions + 1 },
    progression: advancement.state,
    qi: qi - MEDITATION_QI_COST,
    gained,
    breakthroughs: advancement.breakthroughs,
    breakthroughReady: advancement.breakthroughReady
  };
}
