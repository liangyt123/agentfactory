export const GAME_CONTENT_SCHEMA = "agentfactory.game-content/v1";
const clone = value => JSON.parse(JSON.stringify(value));
const groups = ["npc","enemy","item","skill","quest","dialogue"];
const isRecord = value => value !== null && typeof value === "object" && !Array.isArray(value);
const nonEmpty = value => typeof value === "string" && value.trim().length > 0;

export function createGameContent(project = {}) {
  return {
    schema: GAME_CONTENT_SCHEMA,
    project: {
      id: project.id || "new-game",
      name: project.name || "New Game",
      version: project.version || "0.1.0",
      target: project.target || "browser"
    },
    definitions: Object.fromEntries(groups.map(group => [group, []])),
    scenes: [],
    metadata: { revision: 1, created_by: "editor", provenance: [] }
  };
}

export function normalizeGameContent(document) {
  const copy = clone(document);
  const sort = value => {
    if (Array.isArray(value)) return value.map(sort);
    if (!isRecord(value)) return value;
    return Object.fromEntries(Object.keys(value).sort().map(key => [key, sort(value[key])]));
  };
  return sort(copy);
}

export function validateGameContent(document) {
  const errors = [];
  if (!isRecord(document) || document.schema !== GAME_CONTENT_SCHEMA) {
    return ["内容文档 schema 不受支持"];
  }
  if (!isRecord(document.project) || !nonEmpty(document.project.id) ||
      !nonEmpty(document.project.name) || !nonEmpty(document.project.version)) {
    errors.push("project 必须包含非空 id、name 和 version");
  }
  if (!isRecord(document.definitions)) {
    errors.push("definitions 必须是对象");
    return errors;
  }
  for (const group of groups) {
    if (!Array.isArray(document.definitions[group])) {
      errors.push("definitions." + group + " 必须是数组");
    }
  }
  if (!Array.isArray(document.scenes)) errors.push("scenes 必须是数组");
  if (!Array.isArray(document.metadata?.provenance)) errors.push("metadata.provenance 必须是数组");
  if (errors.length) return errors;

  const definitions = new Map();
  const instances = new Set();
  for (const group of groups) {
    for (const [index, entry] of document.definitions[group].entries()) {
      const path = "definitions." + group + "[" + index + "]";
      if (!isRecord(entry) || !nonEmpty(entry.id) || !nonEmpty(entry.name)) {
        errors.push(path + " 必须包含非空 id 和 name");
        continue;
      }
      if (definitions.has(entry.id)) errors.push(path + " 的 ID 重复：" + entry.id);
      else definitions.set(entry.id, group);
      if (entry.type && entry.type !== group) errors.push(path + ".type 与所属定义集合不一致");
    }
  }

  for (const [sceneIndex, scene] of document.scenes.entries()) {
    const path = "scenes[" + sceneIndex + "]";
    if (!isRecord(scene) || !nonEmpty(scene.id) || !nonEmpty(scene.name)) {
      errors.push(path + " 必须包含非空 id 和 name");
      continue;
    }
    if (!Array.isArray(scene.instances)) {
      errors.push(path + ".instances 必须是数组");
      continue;
    }
    for (const [instanceIndex, instance] of scene.instances.entries()) {
      const instancePath = path + ".instances[" + instanceIndex + "]";
      if (!isRecord(instance) || !nonEmpty(instance.id) || !nonEmpty(instance.definition_id)) {
        errors.push(instancePath + " 必须包含 id 和 definition_id");
        continue;
      }
      if (instances.has(instance.id)) errors.push(instancePath + " 的实例 ID 重复：" + instance.id);
      instances.add(instance.id);
      if (!definitions.has(instance.definition_id)) {
        errors.push(instancePath + " 引用了不存在的定义：" + instance.definition_id);
      }
      if (!isRecord(instance.transform) ||
          !Number.isFinite(instance.transform.x) ||
          !Number.isFinite(instance.transform.y)) {
        errors.push(instancePath + ".transform 必须包含有效的 x/y 坐标");
      }
    }
  }

  for (const [index, source] of document.metadata.provenance.entries()) {
    if (!isRecord(source) || !nonEmpty(source.target_id) ||
        !nonEmpty(source.evidence_class)) {
      errors.push("metadata.provenance[" + index + "] 必须包含 target_id 和 evidence_class");
    }
  }
  return [...new Set(errors)];
}

export function assertValidGameContent(document) {
  const errors = validateGameContent(document);
  if (errors.length) throw new Error("游戏内容校验失败：\n" + errors.join("\n"));
  return document;
}

export function cloneGameContent(document) {
  return clone(document);
}

export const GAME_CONTENT_GROUPS = Object.freeze([...groups]);
