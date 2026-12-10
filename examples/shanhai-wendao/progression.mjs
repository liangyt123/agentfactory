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
  if (!state || !Number.isInteger(state.realm) || state.realm < 0 || state.realm > MAX_REALM_INDEX || !Number.isSafeInteger(state.xp) || state.xp < 0) return false;
  const required = experienceRequired(state.realm);
  return required === 0 ? state.xp === 0 : state.xp < required;
}
export function awardExperience(state, amount) {
  if (!isProgressionState(state) || !Number.isSafeInteger(amount) || amount < 0) throw new TypeError("progression state and experience amount must be valid");
  let realm = state.realm, xp = state.xp + amount;
  if (!Number.isSafeInteger(xp)) throw new RangeError("experience total exceeds the safe integer range");
  const breakthroughs = [];
  while (realm < MAX_REALM_INDEX) {
    const required = experienceRequired(realm);
    if (xp < required) break;
    xp -= required; realm++;
    breakthroughs.push({ realm, name: REALM_STAGES[realm] });
  }
  if (realm === MAX_REALM_INDEX) xp = 0;
  return { state: { realm, xp }, gained: amount, breakthroughs };
}
export function realmStats(realmIndex) {
  if (!Number.isInteger(realmIndex) || realmIndex < 0 || realmIndex > MAX_REALM_INDEX) throw new RangeError("realm index is outside the progression table");
  return { maxHp: 100 + realmIndex * 12, maxMp: 60 + realmIndex * 6 };
}
export function realmProgress(state) {
  if (!isProgressionState(state)) throw new TypeError("invalid progression state");
  const required = experienceRequired(state.realm);
  return { current: state.xp, required, fraction: required === 0 ? 1 : state.xp / required };
}
