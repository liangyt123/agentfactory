import { ITEM_CATALOG, addItems, countItem, isInventoryState, removeItem } from "./inventory.mjs";

export const CRAFTING_RECIPES = Object.freeze({
  "recovery-pill": Object.freeze({
    id: "recovery-pill",
    name: "回气散",
    ingredients: Object.freeze([
      Object.freeze({ id: "spirit-herb", amount: 2 }),
      Object.freeze({ id: "iron-ore", amount: 1 })
    ]),
    outputs: Object.freeze([Object.freeze({ id: "recovery-pill", amount: 1 })])
  })
});

export function canCraft(state, recipeId) {
  const recipe = CRAFTING_RECIPES[recipeId];
  if (!recipe || !isInventoryState(state) ||
      !recipe.ingredients.every(item => countItem(state, item.id) >= item.amount)) return false;
  let candidate = state;
  for (const ingredient of recipe.ingredients) {
    candidate = removeItem(candidate, ingredient.id, ingredient.amount);
    if (!candidate) return false;
  }
  candidate = addItems(candidate, recipe.outputs);
  return Boolean(candidate && isInventoryState(candidate));
}

export function craftItem(state, recipeId) {
  const recipe = CRAFTING_RECIPES[recipeId];
  if (!recipe || !isInventoryState(state) || !canCraft(state, recipeId)) return null;
  let next = state;
  for (const ingredient of recipe.ingredients) {
    next = removeItem(next, ingredient.id, ingredient.amount);
    if (!next) return null;
  }
  next = addItems(next, recipe.outputs);
  if (!next || !isInventoryState(next)) return null;
  return { state: next, recipeId, outputs: recipe.outputs.map(item => ({ ...item })) };
}
