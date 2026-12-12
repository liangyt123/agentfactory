export const REALM_STAGES = Object.freeze([
  "炼气一层","炼气二层","炼气三层","炼气四层","炼气五层","炼气六层",
  "炼气七层","炼气八层","炼气九层","筑基初期","筑基中期","筑基后期"
]);
const MAX_REALM_INDEX = REALM_STAGES.length - 1;
export function createProgressionState() { return { realm: 0, xp: 0 }; }
export function experienceRequired(realmIndex) {
  if (!Number.isInteger(realmIndex) || realmIndex < 0 || realmIndex > MAX_REALM_INDEX) throw new RangeError("realm index is outside the progression table");
  return realmIndex === MAX_REALM_INDEX ? 0 : 100 + realmIndex * 60;
}
export function isProgressionState(state) {
  return !!state && Number.isInteger(state.realm) && state.realm >= 0 &&
    state.realm <= MAX_REALM_INDEX && Number.isSafeInteger(state.xp) &&
    state.xp >= 0 && (state.realm < MAX_REALM_INDEX || state.xp === 0);
}
export function awardExperience(state, amount) {
  if (!isProgressionState(state) || !Number.isSafeInteger(amount) || amount < 0) throw new TypeError("progression state and experience amount must be valid");
  if (state.realm === MAX_REALM_INDEX) return { state: { ...state }, gained: 0, breakthroughs: [], breakthroughReady: false };
  const xp = state.xp + amount;
  if (!Number.isSafeInteger(xp)) throw new RangeError("experience total exceeds the safe integer range");
  return {
    state: { realm: state.realm, xp },
    gained: amount,
    breakthroughs: [],
    breakthroughReady: state.realm < MAX_REALM_INDEX && xp >= experienceRequired(state.realm)
  };
}
export function breakthroughProgression(state) {
  if (!isProgressionState(state) || state.realm >= MAX_REALM_INDEX) return null;
  const required = experienceRequired(state.realm);
  if (state.xp < required) return null;
  const realm = state.realm + 1;
  return {
    state: { realm, xp: realm === MAX_REALM_INDEX ? 0 : state.xp - required },
    realm,
    name: REALM_STAGES[realm]
  };
}
export function realmStats(realmIndex) {
  if (!Number.isInteger(realmIndex) || realmIndex < 0 || realmIndex > MAX_REALM_INDEX) throw new RangeError("realm index is outside the progression table");
  return { maxHp: 100 + realmIndex * 12, maxMp: 60 + realmIndex * 6 };
}
export function realmProgress(state) {
  if (!isProgressionState(state)) throw new TypeError("invalid progression state");
  const required = experienceRequired(state.realm);
  return { current: state.xp, required, fraction: required === 0 ? 1 : Math.min(1, state.xp / required) };
}
