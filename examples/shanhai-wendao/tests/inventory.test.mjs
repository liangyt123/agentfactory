import test from "node:test";
import assert from "node:assert/strict";
import {
  INVENTORY_SLOT_LIMIT, ITEM_CATALOG, addItem, addItems, consumeItem, countItem,
  createInventoryState, createLegacyInventory, createStartingInventory,
  equipmentStats, equipItem, isInventoryState, listInventoryItems, removeItem, unequipItem, useConsumable
} from "../inventory.mjs";

test("starting and migrated inventories include valid default equipment", () => {
  const start = createStartingInventory();
  assert.equal(isInventoryState(start), true);
  assert.equal(start.equipment.weapon, "bamboo-sword");
  assert.equal(start.equipment.armor, "training-robe");
  assert.equal(countItem(start, "recovery-pill"), 1);
  const migrated = createLegacyInventory({ herbCount: 3, pills: 2 });
  assert.equal(countItem(migrated, "spirit-herb"), 3);
  assert.equal(countItem(migrated, "recovery-pill"), 2);
  assert.equal(isInventoryState(migrated), true);
});

test("stacking is bounded, atomic and does not mutate the input", () => {
  let inventory = createInventoryState();
  inventory = addItem(inventory, "spirit-herb", 98);
  const snapshot = structuredClone(inventory);
  assert.equal(addItem(inventory, "spirit-herb", 3), null);
  assert.deepEqual(inventory, snapshot);
  inventory = addItem(inventory, "spirit-herb", 1);
  assert.equal(countItem(inventory, "spirit-herb"), 99);
  assert.equal(isInventoryState(inventory), true);
  assert.equal(addItem(inventory, "unknown-item"), null);
  assert.equal(addItem(inventory, "spirit-herb", 0), null);
});

test("consumables decrement once and cannot be consumed as materials", () => {
  let inventory = addItem(createInventoryState(), "recovery-pill", 2);
  inventory = consumeItem(inventory, "recovery-pill");
  assert.equal(countItem(inventory, "recovery-pill"), 1);
  assert.equal(consumeItem(inventory, "spirit-herb"), null);
  inventory = consumeItem(inventory, "recovery-pill");
  assert.equal(countItem(inventory, "recovery-pill"), 0);
  assert.equal(consumeItem(inventory, "recovery-pill"), null);
});

test("equipment replacement changes derived combat and resource attributes", () => {
  let inventory = createStartingInventory();
  inventory = addItem(inventory, "jade-pendant");
  inventory = addItem(inventory, "iron-sword");
  assert.deepEqual(equipmentStats(inventory), { attack: 8, defense: 2, maxHp: 0, maxMp: 0, firePower: 0 });
  inventory = equipItem(inventory, "jade-pendant");
  inventory = equipItem(inventory, "iron-sword");
  assert.deepEqual(equipmentStats(inventory), { attack: 16, defense: 2, maxHp: 12, maxMp: 6, firePower: 0 });
  assert.equal(inventory.equipment.weapon, "iron-sword");
  assert.equal(inventory.equipment.accessory, "jade-pendant");
  inventory = unequipItem(inventory, "weapon");
  assert.equal(equipmentStats(inventory).attack, 0);
  assert.equal(countItem(inventory, "iron-sword"), 1);
});

test("equipped items cannot be removed and invalid equipment references are rejected", () => {
  const inventory = createStartingInventory();
  assert.equal(removeItem(inventory, "bamboo-sword"), null);
  assert.equal(isInventoryState({ ...inventory, equipment: { ...inventory.equipment, accessory: "bamboo-sword" } }), false);
  assert.equal(isInventoryState({ ...inventory, items: [{ id: "bamboo-sword", count: 2 }] }), false);
  assert.equal(equipItem(inventory, "spirit-herb"), null);
  assert.equal(unequipItem(inventory, "invalid-slot"), null);
});

test("inventory rejects unknown ids, malformed stacks and excess slots", () => {
  assert.equal(isInventoryState({ items: [{ id: "unknown", count: 1 }], equipment: { weapon: null, armor: null, accessory: null } }), false);
  assert.equal(isInventoryState({ items: [{ id: "spirit-herb", count: 0 }], equipment: { weapon: null, armor: null, accessory: null } }), false);
  const tooMany = { items: Array.from({ length: INVENTORY_SLOT_LIMIT + 1 }, () => ({ id: "iron-ore", count: 1 })), equipment: { weapon: null, armor: null, accessory: null } };
  assert.equal(isInventoryState(tooMany), false);
});


test("full resources do not waste a consumable and partial recovery consumes exactly one", () => {
  const inventory = createStartingInventory();
  const full = useConsumable(inventory, "recovery-pill", { hp: 100, mp: 60, maxHp: 100, maxMp: 60 });
  assert.equal(full.consumed, false);
  assert.strictEqual(full.state, inventory);
  assert.equal(countItem(full.state, "recovery-pill"), 1);
  const partial = useConsumable(inventory, "recovery-pill", { hp: 85, mp: 55, maxHp: 100, maxMp: 60 });
  assert.equal(partial.consumed, true);
  assert.equal(partial.hpGain, 15);
  assert.equal(partial.mpGain, 5);
  assert.equal(countItem(partial.state, "recovery-pill"), 0);
});


test("inventory filters preserve the source state and default acquisition order", () => {
  const inventory = createStartingInventory();
  const before = structuredClone(inventory);
  assert.deepEqual(listInventoryItems(inventory).map(item => item.id), ["recovery-pill", "bamboo-sword", "training-robe"]);
  assert.deepEqual(listInventoryItems(inventory, { filter: "equipment" }).map(item => item.id), ["bamboo-sword", "training-robe"]);
  assert.deepEqual(listInventoryItems(inventory, { filter: "consumable" }).map(item => item.id), ["recovery-pill"]);
  assert.deepEqual(listInventoryItems(inventory, { filter: "material" }), []);
  assert.deepEqual(inventory, before);
});

test("inventory sorting is deterministic by localized name and descending stack count", () => {
  let inventory = createInventoryState();
  inventory = addItem(inventory, "spirit-herb", 7);
  inventory = addItem(inventory, "recovery-pill", 2);
  inventory = addItem(inventory, "iron-ore", 4);
  const byCount = listInventoryItems(inventory, { sort: "count" });
  assert.deepEqual(byCount.map(item => item.id), ["spirit-herb", "iron-ore", "recovery-pill"]);
  const byName = listInventoryItems(inventory, { sort: "name" });
  assert.deepEqual(byName.map(item => item.id), ["iron-ore", "recovery-pill", "spirit-herb"].sort((a,b) =>
    ITEM_CATALOG[a].name.localeCompare(ITEM_CATALOG[b].name, "zh-CN") || a.localeCompare(b)));
  assert.deepEqual(inventory.items.map(item => item.id), ["spirit-herb", "recovery-pill", "iron-ore"]);
});

test("inventory view rejects unknown filters and sort modes", () => {
  const inventory = createStartingInventory();
  assert.throws(() => listInventoryItems(inventory, { filter: "quest" }), /invalid inventory view options/);
  assert.throws(() => listInventoryItems(inventory, { sort: "rarity" }), /invalid inventory view options/);
  assert.deepEqual(listInventoryItems({ items: [], equipment: {} }), []);
});


test("multi-item rewards commit atomically and preserve the original inventory on failure", () => {
  const inventory = addItem(createInventoryState(), "spirit-herb", 98);
  const before = structuredClone(inventory);
  assert.equal(addItems(inventory, [{ id: "spirit-herb", amount: 2 }, { id: "iron-ore" }]), null);
  assert.deepEqual(inventory, before);
  const rewarded = addItems(inventory, [{ id: "spirit-herb" }, { id: "iron-ore", amount: 3 }]);
  assert.equal(countItem(rewarded, "spirit-herb"), 99);
  assert.equal(countItem(rewarded, "iron-ore"), 3);
  assert.equal(countItem(inventory, "iron-ore"), 0);
});

test("multi-item rewards reject malformed and empty reward batches", () => {
  const inventory = createStartingInventory();
  assert.equal(addItems(inventory, []), null);
  assert.equal(addItems(inventory, [{ id: "unknown-item" }]), null);
  assert.equal(addItems(inventory, [{ id: "spirit-herb", amount: 0 }]), null);
  assert.equal(addItems(inventory, [null]), null);
});


test("the guardian's unique accessory is a real equippable reward with derived combat stats", () => {
  let inventory=addItem(createStartingInventory(),"guardian-talisman");
  assert.equal(countItem(inventory,"guardian-talisman"),1);
  inventory=equipItem(inventory,"guardian-talisman");
  assert.equal(inventory.equipment.accessory,"guardian-talisman");
  assert.deepEqual(equipmentStats(inventory),{attack:16,defense:5,maxHp:20,maxMp:12,firePower:0});
  assert.equal(addItem(inventory,"guardian-talisman"),null,"unique boss equipment cannot be duplicated");
});
