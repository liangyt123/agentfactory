function normalizeObjectiveIds(objectiveIds) {
  if (!Array.isArray(objectiveIds) || objectiveIds.length === 0 ||
      objectiveIds.some(id => typeof id !== "string" || !id.trim()) ||
      new Set(objectiveIds).size !== objectiveIds.length) {
    throw new TypeError("quest objective ids must be a non-empty unique string list");
  }
  return [...objectiveIds];
}

export function createQuestState(objectiveIds) {
  const ids = normalizeObjectiveIds(objectiveIds);
  return { accepted: false, completed: false, objectives: Object.fromEntries(ids.map(id => [id, false])) };
}

export function isQuestState(state, objectiveIds) {
  let ids;
  try { ids = normalizeObjectiveIds(objectiveIds); } catch (_) { return false; }
  if (!state || typeof state.accepted !== "boolean" || typeof state.completed !== "boolean" ||
      !state.objectives || typeof state.objectives !== "object" || Array.isArray(state.objectives)) return false;
  const keys = Object.keys(state.objectives);
  if (keys.length !== ids.length || ids.some(id => typeof state.objectives[id] !== "boolean") ||
      keys.some(id => !ids.includes(id))) return false;
  const allComplete = ids.every(id => state.objectives[id]);
  if (state.completed && (!state.accepted || !allComplete)) return false;
  if (!state.accepted && ids.some(id => state.objectives[id])) return false;
  return true;
}

export function acceptQuest(state, objectiveIds) {
  if (!isQuestState(state, objectiveIds)) throw new TypeError("invalid quest state");
  if (state.accepted || state.completed) return state;
  return { ...state, accepted: true, objectives: { ...state.objectives } };
}

export function recordQuestObjective(state, objectiveId, objectiveIds) {
  if (!isQuestState(state, objectiveIds)) throw new TypeError("invalid quest state");
  if (!state.accepted || state.completed || !Object.hasOwn(state.objectives, objectiveId) || state.objectives[objectiveId]) return state;
  return { ...state, objectives: { ...state.objectives, [objectiveId]: true } };
}

export function canCompleteQuest(state, objectiveIds) {
  return isQuestState(state, objectiveIds) && state.accepted && !state.completed &&
    normalizeObjectiveIds(objectiveIds).every(id => state.objectives[id]);
}

export function completeQuest(state, objectiveIds) {
  if (!isQuestState(state, objectiveIds)) throw new TypeError("invalid quest state");
  if (!canCompleteQuest(state, objectiveIds)) return state;
  return { ...state, completed: true, objectives: { ...state.objectives } };
}
