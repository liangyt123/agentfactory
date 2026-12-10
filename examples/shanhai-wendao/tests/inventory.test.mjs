import test from "node:test";
import assert from "node:assert/strict";
import {
  INVENTORY_SLOT_LIMIT, ITEM_CATALOG, addItem, consumeItem, countItem,
  createInventoryState, createLegacyInventory, createStartingInventory,
  equipmentStats, equipItem, isInventoryState, removeItem, unequipItem, useConsumable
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
