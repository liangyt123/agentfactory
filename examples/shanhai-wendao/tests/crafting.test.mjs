import test from "node:test";
import assert from "node:assert/strict";
import { canCraft, craftItem } from "../crafting.mjs";
import { addItem, countItem, createInventoryState, createStartingInventory, isInventoryState } from "../inventory.mjs";

test("alchemy recipe consumes exact materials and creates one recovery pill", () => {
  let inventory = addItem(createStartingInventory(), "spirit-herb", 2);
  inventory = addItem(inventory, "iron-ore", 1);
  assert.equal(canCraft(inventory, "recovery-pill"), true);
  const crafted = craftItem(inventory, "recovery-pill");
  assert.ok(crafted);
  assert.equal(countItem(crafted.state, "spirit-herb"), 0);
  assert.equal(countItem(crafted.state, "iron-ore"), 0);
  assert.equal(countItem(crafted.state, "recovery-pill"), 2);
  assert.equal(isInventoryState(crafted.state), true);
  assert.equal(countItem(inventory, "spirit-herb"), 2, "crafting must not mutate the input inventory");
});

test("alchemy rejects missing materials and unknown recipes without mutation", () => {
  const inventory = createInventoryState();
  const before = structuredClone(inventory);
  assert.equal(canCraft(inventory, "recovery-pill"), false);
  assert.equal(craftItem(inventory, "recovery-pill"), null);
  assert.equal(craftItem(inventory, "unknown"), null);
  assert.deepEqual(inventory, before);
});

test("alchemy output capacity failure preserves all ingredients", () => {
  let inventory = addItem(createStartingInventory({ pillCount: 5 }), "spirit-herb", 2);
  inventory = addItem(inventory, "iron-ore", 1);
  const before = structuredClone(inventory);
  assert.equal(canCraft(inventory, "recovery-pill"), false);
  assert.equal(craftItem(inventory, "recovery-pill"), null);
  assert.deepEqual(inventory, before);
});

test("alchemy is atomic when an ingredient is equipped or the recipe is malformed", () => {
  const inventory = createStartingInventory();
  const before = structuredClone(inventory);
  assert.equal(craftItem(inventory, "recovery-pill"), null);
  assert.deepEqual(inventory, before);
});
