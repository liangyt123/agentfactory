export const EDITOR_DOCUMENT_ENVELOPE = "agentfactory.editor-document/v1";
const isRecord = value => value !== null && typeof value === "object" && !Array.isArray(value);
const nonEmpty = value => typeof value === "string" && value.trim().length > 0;
const clone = value => structuredClone(value);

export function createEditorDocument({projectId,moduleId,schemaId,schemaVersion,payload,revision=1,provenance=[]}) {
  return {
    envelope: EDITOR_DOCUMENT_ENVELOPE,
    project_id: projectId,
    module_id: moduleId,
    schema_id: schemaId,
    schema_version: schemaVersion,
    revision,
    payload: clone(payload),
    provenance: clone(provenance)
  };
}

// The shell validates only transport/envelope invariants. Payload semantics belong
// to the game module registered for module_id + schema_id + schema_version.
export function validateEditorEnvelope(document) {
  const errors = [];
  if (!isRecord(document) || document.envelope !== EDITOR_DOCUMENT_ENVELOPE) {
    return ["编辑器文档 envelope 不受支持"];
  }
  for (const key of ["project_id","module_id","schema_id","schema_version"]) {
    if (!nonEmpty(document[key])) errors.push(key + " 必须是非空字符串");
  }
  if (!Number.isSafeInteger(document.revision) || document.revision < 1) {
    errors.push("revision 必须是大于零的安全整数");
  }
  if (!Object.prototype.hasOwnProperty.call(document,"payload")) {
    errors.push("payload 字段缺失");
  }
  if (!Array.isArray(document.provenance)) errors.push("provenance 必须是数组");
  return errors;
}

export function validateWithGameModule(document,module) {
  const envelopeErrors = validateEditorEnvelope(document);
  if (envelopeErrors.length) return envelopeErrors;
  if (!module || module.id !== document.module_id ||
      !Array.isArray(module.schemas) ||
      !module.schemas.some(s => s.id === document.schema_id && s.version === document.schema_version) ||
      typeof module.validate !== "function") {
    return ["找不到匹配的游戏编辑模块或 schema validator"];
  }
  const result = module.validate(clone(document.payload));
  return Array.isArray(result) ? result : ["游戏模块 validator 必须返回错误数组"];
}

export function normalizeEditorDocument(document) {
  const sort = value => {
    if (Array.isArray(value)) return value.map(sort);
    if (!isRecord(value)) return value;
    return Object.fromEntries(Object.keys(value).sort().map(key => [key,sort(value[key])]));
  };
  return sort(clone(document));
}

export function cloneEditorDocument(document) {
  return clone(document);
}
