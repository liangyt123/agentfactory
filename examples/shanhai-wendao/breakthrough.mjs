import { breakthroughProgression, isProgressionState } from "./progression.mjs";
import { countItem, isInventoryState, removeItem } from "./inventory.mjs";

export const BREAKTHROUGH_COST = Object.freeze({
  "spirit-herb": 3,
  "recovery-pill": 1,
  spiritStones: 30
});

export function canAttemptBreakthrough(progression, inventory, spiritStones) {
  return isProgressionState(progression) &&
    progression.realm < 11 &&
    progression.xp >= 100 + progression.realm * 60 &&
    isInventoryState(inventory) &&
    countItem(inventory, "spirit-herb") >= BREAKTHROUGH_COST["spirit-herb"] &&
    countItem(inventory, "recovery-pill") >= BREAKTHROUGH_COST["recovery-pill"] &&
    Number.isSafeInteger(spiritStones) && spiritStones >= BREAKTHROUGH_COST.spiritStones;
}

export function performBreakthrough(progression, inventory, spiritStones, atRitualSite) {
  if (!isProgressionState(progression) || !isInventoryState(inventory) ||
      !Number.isSafeInteger(spiritStones) || spiritStones < 0 || typeof atRitualSite !== "boolean") {
    return { ok: false, reason: "invalid" };
  }
  if (!atRitualSite) return { ok: false, reason: "location" };
  if (progression.realm >= 11) return { ok: false, reason: "mastery" };
  if (progression.xp < 100 + progression.realm * 60) return { ok: false, reason: "experience" };
  if (countItem(inventory, "spirit-herb") < BREAKTHROUGH_COST["spirit-herb"] ||
      countItem(inventory, "recovery-pill") < BREAKTHROUGH_COST["recovery-pill"]) return { ok: false, reason: "materials" };
  if (spiritStones < BREAKTHROUGH_COST.spiritStones) return { ok: false, reason: "stones" };

  let nextInventory = removeItem(inventory, "spirit-herb", BREAKTHROUGH_COST["spirit-herb"]);
  if (!nextInventory) return { ok: false, reason: "materials" };
  nextInventory = removeItem(nextInventory, "recovery-pill", BREAKTHROUGH_COST["recovery-pill"]);
  if (!nextInventory) return { ok: false, reason: "materials" };
  const advancement = breakthroughProgression(progression);
  if (!advancement) return { ok: false, reason: "experience" };
  return {
    ok: true,
    progression: advancement.state,
    inventory: nextInventory,
    spiritStones: spiritStones - BREAKTHROUGH_COST.spiritStones,
    realm: advancement.state.realm,
    name: advancement.name
  };
}
