export const TECHNIQUE_CATALOG = Object.freeze({
  "fire-talisman": Object.freeze({
    id: "fire-talisman", name: "火符术", type: "active", realm: 0, cost: 0,
    mpCost: 18, qiCost: 8, powerMultiplier: 1, description: "凝聚灵力，以火符远程攻击妖兽。"
  }),
  "spirit-barrier": Object.freeze({
    id: "spirit-barrier", name: "灵盾诀", type: "passive", realm: 1, cost: 20,
    stats: Object.freeze({ defense: 3 }), description: "灵气护体，永久提高 3 点防御。"
  }),
  "qi-circulation": Object.freeze({
    id: "qi-circulation", name: "周天行气", type: "passive", realm: 2, cost: 35,
    stats: Object.freeze({ maxMp: 12 }), description: "经脉周天运转，永久提高 12 点灵力上限。"
  }),
  "flame-burst": Object.freeze({
    id: "flame-burst", name: "烈焰符", type: "active", realm: 3, cost: 50,
    mpCost: 26, qiCost: 14, powerMultiplier: 1.55, description: "高阶火符术，消耗更多灵力，造成更高伤害。"
  })
});

export function createTechniqueState() {
  return { learned: ["fire-talisman"], active: "fire-talisman" };
}

export function isTechniqueState(state, realm = 0) {
  if (!state || typeof state !== "object" || Array.isArray(state) ||
      Object.keys(state).length !== 2 || !Array.isArray(state.learned) ||
      typeof state.active !== "string" || state.learned.length === 0) return false;
  const learned = new Set();
  for (const id of state.learned) {
    const definition = TECHNIQUE_CATALOG[id];
    if (!definition || learned.has(id) || definition.realm > realm) return false;
    learned.add(id);
  }
  return learned.has("fire-talisman") && learned.has(state.active) &&
    TECHNIQUE_CATALOG[state.active].type === "active";
}

export function learnTechnique(state, id, realm, spiritStones) {
  if (!isTechniqueState(state, realm) || !Number.isInteger(realm) || realm < 0 ||
      !Number.isSafeInteger(spiritStones) || spiritStones < 0 ||
      !Object.hasOwn(TECHNIQUE_CATALOG, id)) return null;
  const definition = TECHNIQUE_CATALOG[id];
  if (definition.realm > realm || state.learned.includes(id) || spiritStones < definition.cost) return null;
  return {
    state: { learned: [...state.learned, id], active: state.active },
    spiritStones: spiritStones - definition.cost,
    learned: id
  };
}

export function equipActiveTechnique(state, id, realm) {
  if (!isTechniqueState(state, realm) || !state.learned.includes(id) ||
      TECHNIQUE_CATALOG[id].type !== "active") return null;
  return { learned: [...state.learned], active: id };
}

export function activeTechnique(state, realm) {
  if (!isTechniqueState(state, realm)) return null;
  return TECHNIQUE_CATALOG[state.active];
}

export function techniqueStats(state, realm) {
  if (!isTechniqueState(state, realm)) throw new TypeError("invalid technique state");
  const totals = { defense: 0, maxMp: 0 };
  for (const id of state.learned) {
    const stats = TECHNIQUE_CATALOG[id].stats || {};
    totals.defense += stats.defense || 0;
    totals.maxMp += stats.maxMp || 0;
  }
  return totals;
}
