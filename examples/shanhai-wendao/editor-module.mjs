import {
  WORLD_CONFIG_SCHEMA, validateWorldConfig, paintTile,
  updateCollision, moveObject, resizeWorld, cloneWorldConfig
} from "./editor-model.mjs";

const clone=value=>JSON.parse(JSON.stringify(value));

export function createShanhaiWendaoEditorModule() {
  return {
    id:"shanhai-wendao.rpg",
    version:"0.1.0",
    schemas:[{id:WORLD_CONFIG_SCHEMA,version:"3"}],
    contributions:{
      navigation:[
        {id:"world",label:"地图",icon:"map"},
        {id:"collision",label:"碰撞",icon:"scan"}
      ],
      panels:[
        {id:"world-canvas",title:"青岚谷地图",kind:"game-canvas"},
        {id:"world-inspector",title:"地图属性",kind:"game-inspector"},
        {id:"collision-inspector",title:"逐对象碰撞",kind:"game-inspector"}
      ]
    },
    validate(payload) {
      return validateWorldConfig(payload);
    },
    applyCommand(payload,command) {
      const candidate=cloneWorldConfig(payload);
      switch(command.type) {
        case "world.paint-tile":
          paintTile(candidate,command.row,command.column,command.tile);
          break;
        case "world.move-object":
          moveObject(candidate,command.objectId,command.x,command.y);
          break;
        case "world.resize":
          Object.assign(candidate,resizeWorld(candidate,command.width,command.height,command.tileSize??candidate.tileSize));
          break;
        case "world.update-collision":
          updateCollision(candidate,command.objectId,command.patch);
          break;
        default:
          throw new Error("青岚谷编辑器不支持命令："+command.type);
      }
      const errors=validateWorldConfig(candidate);
      if(errors.length) throw new Error(errors.join("\n"));
      return candidate;
    },
    createInspector(context={}) {
      return {
        project:"shanhai-wendao",
        selectedObjectId:context.selectedObjectId||null,
        panels:clone(this.contributions.panels)
      };
    },
    createPreviewAdapter({loadWorld}={}) {
      if(typeof loadWorld!=="function") throw new TypeError("preview adapter requires loadWorld(config)");
      return {
        load(document) {
          const errors=validateWorldConfig(document.payload);
          if(errors.length) throw new Error(errors.join("\n"));
          return loadWorld(clone(document.payload),{revision:document.revision});
        }
      };
    }
  };
}
