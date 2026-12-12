import { cloneEditorDocument, validateEditorEnvelope, validateWithGameModule } from "./content-model.mjs";
const clone = value => structuredClone(value);
const nonEmpty = value => typeof value === "string" && value.trim().length > 0;

export class GameEditorRegistry {
  #modules = new Map();
  register(module) {
    if (!module || !nonEmpty(module.id) || !nonEmpty(module.version)) throw new TypeError("游戏编辑模块必须提供 id 和 version");
    if (this.#modules.has(module.id)) throw new Error("游戏编辑模块已注册：" + module.id);
    if (!Array.isArray(module.schemas) || !module.schemas.length) throw new TypeError("游戏编辑模块必须声明 schemas");
    for (const schema of module.schemas) if (!nonEmpty(schema.id) || !nonEmpty(schema.version)) throw new TypeError("每个 schema 必须提供 id 和 version");
    for (const method of ["validate","applyCommand","createInspector","createPreviewAdapter"]) if (typeof module[method] !== "function") throw new TypeError("游戏编辑模块缺少方法：" + method);
    this.#modules.set(module.id,Object.freeze({...module,schemas:Object.freeze(module.schemas.map(s=>Object.freeze({...s})))}));
    return () => this.unregister(module.id);
  }
  unregister(id) { return this.#modules.delete(id); }
  get(id) { return this.#modules.get(id) ?? null; }
  resolve(document) {
    if (validateEditorEnvelope(document).length) return null;
    const module=this.get(document.module_id);
    return module?.schemas.some(s=>s.id===document.schema_id&&s.version===document.schema_version) ? module : null;
  }
  list() { return [...this.#modules.values()].map(({id,version,schemas})=>({id,version,schemas:clone(schemas)})); }
}

// Reference implementation. Production persistence can replace this adapter without
// changing game modules or the editor's document/command contract.
export class VersionedContentStore {
  #documents=new Map();
  #history=new Map();
  #key(d) { return [d.project_id,d.module_id,d.schema_id].join("::"); }
  seed(document,registry) {
    const module=registry.resolve(document);
    if(!module) throw new Error("没有可处理该文档的游戏编辑模块");
    const errors=validateWithGameModule(document,module);
    if(errors.length) throw new Error(errors.join("\n"));
    const key=this.#key(document);
    if(this.#documents.has(key)) throw new Error("文档已存在");
    const snapshot=cloneEditorDocument(document);
    this.#documents.set(key,snapshot);this.#history.set(key,[snapshot]);
    return clone(snapshot);
  }
  load({projectId,moduleId,schemaId}) {
    const d=this.#documents.get([projectId,moduleId,schemaId].join("::"));
    return d?clone(d):null;
  }
  history({projectId,moduleId,schemaId}) {
    return (this.#history.get([projectId,moduleId,schemaId].join("::"))||[]).map(clone);
  }
  commit(candidate,{expectedRevision,registry}) {
    const errors=validateEditorEnvelope(candidate);
    if(errors.length)return {ok:false,errors};
    const key=this.#key(candidate),current=this.#documents.get(key);
    if(!current)return {ok:false,errors:["目标文档不存在"]};
    if(current.revision!==expectedRevision)return {ok:false,conflict:true,errors:["版本冲突：预期 revision "+expectedRevision+"，当前 revision "+current.revision]};
    if(candidate.revision!==expectedRevision+1)return {ok:false,errors:["新文档 revision 必须递增 1"]};
    const module=registry.resolve(candidate);
    if(!module)return {ok:false,errors:["没有匹配的游戏编辑模块或 schema"]};
    const domainErrors=validateWithGameModule(candidate,module);
    if(domainErrors.length)return {ok:false,errors:domainErrors};
    const snapshot=cloneEditorDocument(candidate);
    this.#documents.set(key,snapshot);this.#history.get(key).push(snapshot);
    return {ok:true,document:clone(snapshot)};
  }
}

// Both direct human edits and AI proposals use this same domain-command path.
export function applyGameEdit({document,command,registry,store,source="human"}) {
  const module=registry.resolve(document);
  if(!module)return {ok:false,errors:["没有匹配的游戏编辑模块"]};
  let payload;
  try { payload=module.applyCommand(clone(document.payload),clone(command)); }
  catch(error) { return {ok:false,errors:[error instanceof Error?error.message:String(error)]}; }
  if(payload===undefined)return {ok:false,errors:["游戏模块命令没有返回候选 payload"]};
  const candidate={...cloneEditorDocument(document),revision:document.revision+1,payload:clone(payload),
    provenance:[...document.provenance,{source,command_id:command?.id||null}]};
  return store.commit(candidate,{expectedRevision:document.revision,registry});
}

export function createRuntimeSnapshot(store,identity) {
  const document=store.load(identity);
  return document?Object.freeze(clone(document)):null;
}
