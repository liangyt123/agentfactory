export const INVENTORY_SLOT_LIMIT = 20;
export const EQUIPMENT_SLOTS = Object.freeze(["weapon", "armor", "accessory"]);

export const ITEM_CATALOG = Object.freeze({
  "spirit-herb": Object.freeze({ id: "spirit-herb", name: "灵息草", kind: "material", maxStack: 99, description: "青岚谷常见灵草，可用于后续炼丹。" }),
  "recovery-pill": Object.freeze({ id: "recovery-pill", name: "回气散", kind: "consumable", maxStack: 5, description: "恢复 30 点气血与 20 点灵力。", effect: Object.freeze({ hp: 30, mp: 20 }) }),
  "iron-ore": Object.freeze({ id: "iron-ore", name: "玄铁矿", kind: "material", maxStack: 99, description: "蕴含少量灵气的炼器材料。" }),
  "bamboo-sword": Object.freeze({ id: "bamboo-sword", name: "青竹剑", kind: "equipment", slot: "weapon", maxStack: 1, description: "外门弟子的制式长剑。", stats: Object.freeze({ attack: 8 }) }),
  "training-robe": Object.freeze({ id: "training-robe", name: "青布道袍", kind: "equipment", slot: "armor", maxStack: 1, description: "轻便耐磨的入门道袍。", stats: Object.freeze({ defense: 2 }) }),
  "jade-pendant": Object.freeze({ id: "jade-pendant", name: "青纹玉佩", kind: "equipment", slot: "accessory", maxStack: 1, description: "平息灵泉异象后获得的护身玉佩。", stats: Object.freeze({ maxHp: 12, maxMp: 6 }) }),
  "iron-sword": Object.freeze({ id: "iron-sword", name: "玄铁剑", kind: "equipment", slot: "weapon", maxStack: 1, description: "以青岚谷玄铁锻造的精钢长剑。", stats: Object.freeze({ attack: 16 }) }),
  "spirit-robe": Object.freeze({ id: "spirit-robe", name: "凝气法衣", kind: "equipment", slot: "armor", maxStack: 1, description: "以灵丝织成，可护住经脉。", stats: Object.freeze({ defense: 4, maxHp: 8 }) }),
  "guardian-talisman": Object.freeze({ id: "guardian-talisman", name: "镇脉玉符", kind: "equipment", slot: "accessory", maxStack: 1, description: "镇脉妖王留下的灵核凝成玉符，可稳固气海。", stats: Object.freeze({ attack: 8, defense: 3, maxHp: 20, maxMp: 12 }) })
});

const EMPTY_EQUIPMENT = Object.freeze({ weapon: null, armor: null, accessory: null });
const own = (object, key) => Object.prototype.hasOwnProperty.call(object, key);
const clone = state => ({ items: state.items.map(item => ({ ...item })), equipment: { ...state.equipment } });

export function createInventoryState() {
  return { items: [], equipment: { ...EMPTY_EQUIPMENT } };
}

export function createStartingInventory({ herbCount = 0, pillCount = 1 } = {}) {
  if (!Number.isInteger(herbCount) || herbCount < 0 || herbCount > 99 ||
      !Number.isInteger(pillCount) || pillCount < 0 || pillCount > ITEM_CATALOG["recovery-pill"].maxStack) {
    throw new TypeError("starting inventory counts are invalid");
  }
  const items = [
    ...(herbCount ? [{ id: "spirit-herb", count: herbCount }] : []),
    ...(pillCount ? [{ id: "recovery-pill", count: pillCount }] : []),
    { id: "bamboo-sword", count: 1 },
    { id: "training-robe", count: 1 }
  ];
  return { items, equipment: { weapon: "bamboo-sword", armor: "training-robe", accessory: null } };
}

export function createLegacyInventory(player = {}) {
  return createStartingInventory({ herbCount: player.herbCount ?? 0, pillCount: player.pills ?? 1 });
}

export function isInventoryState(state) {
  if (!state || typeof state !== "object" || Array.isArray(state) ||
      Object.keys(state).length !== 2 || !Array.isArray(state.items) || state.items.length > INVENTORY_SLOT_LIMIT ||
      !state.equipment || typeof state.equipment !== "object" || Array.isArray(state.equipment)) return false;
  if (Object.keys(state.equipment).length !== EQUIPMENT_SLOTS.length ||
      EQUIPMENT_SLOTS.some(slot => !own(state.equipment, slot))) return false;
  const ids = new Set();
  for (const stack of state.items) {
    if (!stack || typeof stack !== "object" || Object.keys(stack).length !== 2 ||
        typeof stack.id !== "string" || !own(ITEM_CATALOG, stack.id) || ids.has(stack.id)) return false;
    const definition = ITEM_CATALOG[stack.id];
    if (!Number.isInteger(stack.count) || stack.count < 1 || stack.count > definition.maxStack) return false;
    ids.add(stack.id);
  }
  const equipped = new Set();
  for (const slot of EQUIPMENT_SLOTS) {
    const id = state.equipment[slot];
    if (id === null) continue;
    const definition = ITEM_CATALOG[id];
    if (!definition || definition.kind !== "equipment" || definition.slot !== slot || !ids.has(id) || equipped.has(id)) return false;
    equipped.add(id);
  }
  return true;
}

export function countItem(state, id) {
  if (!isInventoryState(state) || !own(ITEM_CATALOG, id)) return 0;
  return state.items.find(item => item.id === id)?.count ?? 0;
}

export function addItem(state, id, amount = 1) {
  if (!isInventoryState(state) || !own(ITEM_CATALOG, id) || !Number.isSafeInteger(amount) || amount <= 0) return null;
  const definition = ITEM_CATALOG[id];
  const current = countItem(state, id);
  const freeSlots = INVENTORY_SLOT_LIMIT - state.items.length;
  const capacity = current ? definition.maxStack - current : freeSlots > 0 ? definition.maxStack : 0;
  if (amount > capacity || (definition.maxStack === 1 && current > 0)) return null;
  const next = clone(state);
  const existing = next.items.find(item => item.id === id);
  if (existing) existing.count += amount;
  else next.items.push({ id, count: amount });
  return next;
}

export function addItems(state, rewards) {
  if (!isInventoryState(state) || !Array.isArray(rewards) || rewards.length === 0) return null;
  let next = state;
  for (const reward of rewards) {
    if (!reward || typeof reward !== "object" || Array.isArray(reward) || typeof reward.id !== "string") return null;
    next = addItem(next, reward.id, reward.amount ?? 1);
    if (!next) return null;
  }
  return next;
}

export function removeItem(state, id, amount = 1) {
  if (!isInventoryState(state) || !own(ITEM_CATALOG, id) || !Number.isSafeInteger(amount) || amount <= 0 || countItem(state, id) < amount) return null;
  const definition = ITEM_CATALOG[id];
  if (definition.kind === "equipment" && state.equipment[definition.slot] === id && countItem(state, id) === amount) return null;
  const next = clone(state);
  const stack = next.items.find(item => item.id === id);
  stack.count -= amount;
  if (stack.count === 0) next.items = next.items.filter(item => item.id !== id);
  return next;
}

export function consumeItem(state, id, amount = 1) {
  if (!own(ITEM_CATALOG, id) || ITEM_CATALOG[id].kind !== "consumable") return null;
  return removeItem(state, id, amount);
}

export function useConsumable(state, id, resources) {
  if (!isInventoryState(state) || !own(ITEM_CATALOG, id) || ITEM_CATALOG[id].kind !== "consumable" ||
      !resources || ![resources.hp, resources.mp, resources.maxHp, resources.maxMp].every(Number.isFinite) ||
      resources.hp < 0 || resources.mp < 0 || resources.maxHp < resources.hp || resources.maxMp < resources.mp) return null;
  const effect = ITEM_CATALOG[id].effect;
  const hpGain = Math.min(effect.hp, resources.maxHp - resources.hp);
  const mpGain = Math.min(effect.mp, resources.maxMp - resources.mp);
  if (hpGain <= 0 && mpGain <= 0) return { state, hpGain: 0, mpGain: 0, consumed: false };
  const next = consumeItem(state, id);
  if (!next) return null;
  return { state: next, hpGain, mpGain, consumed: true };
}

export function equipItem(state, id) {
  if (!isInventoryState(state) || !own(ITEM_CATALOG, id)) return null;
  const definition = ITEM_CATALOG[id];
  if (definition.kind !== "equipment" || countItem(state, id) < 1) return null;
  if (state.equipment[definition.slot] === id) return state;
  const next = clone(state);
  next.equipment[definition.slot] = id;
  return next;
}

export function unequipItem(state, slot) {
  if (!isInventoryState(state) || !EQUIPMENT_SLOTS.includes(slot)) return null;
  if (state.equipment[slot] === null) return state;
  const next = clone(state);
  next.equipment[slot] = null;
  return next;
}

export function listInventoryItems(state, { filter = "all", sort = "default" } = {}) {
  const filters = ["all", "material", "consumable", "equipment"];
  const sorts = ["default", "name", "count"];
  if (!filters.includes(filter) || !sorts.includes(sort)) throw new TypeError("invalid inventory view options");
  if (!isInventoryState(state)) return [];
  const items = state.items
    .filter(stack => filter === "all" || ITEM_CATALOG[stack.id].kind === filter)
    .map(stack => ({ ...stack }));
  if (sort === "name") {
    items.sort((a, b) => ITEM_CATALOG[a.id].name.localeCompare(ITEM_CATALOG[b.id].name, "zh-CN") || a.id.localeCompare(b.id));
  } else if (sort === "count") {
    items.sort((a, b) => b.count - a.count ||
      ITEM_CATALOG[a.id].name.localeCompare(ITEM_CATALOG[b.id].name, "zh-CN") || a.id.localeCompare(b.id));
  }
  return items;
}

export function equipmentStats(state) {
  if (!isInventoryState(state)) throw new TypeError("invalid inventory state");
  const totals = { attack: 0, defense: 0, maxHp: 0, maxMp: 0, firePower: 0 };
  for (const slot of EQUIPMENT_SLOTS) {
    const id = state.equipment[slot];
    if (!id) continue;
    const stats = ITEM_CATALOG[id].stats || {};
    for (const key of Object.keys(totals)) totals[key] += stats[key] || 0;
  }
  return totals;
}
