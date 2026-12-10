# 山海问道：青岚谷

原创东方奇幻俯视角 2D 修仙 RPG 可玩原型。它借鉴教程中出现的游戏开发知识，但不是对教程游戏的逐项复刻。本版本用原生 Canvas 2D，避免额外运行时依赖，把重点放在一条完整、可验证的修行闭环上。

## 运行游戏

无需构建步骤。在本目录运行：

```sh
python3 -m http.server 8080
```

浏览器打开 `http://localhost:8080/`。如果从仓库启动，先进入 `examples/shanhai-wendao`；如果使用打包文件，解压后进入游戏目录即可。

## 场景编辑器

打开 `http://localhost:8080/editor.html`，进入青岚谷场景工坊。这个编辑器是为当前游戏设计的工作台，不是对缺失的视频界面进行猜测复刻。

- **地图绘制：** 编辑 48px 图块地图，支持草地、石径、水域和阻挡边界；可调整地图宽高与图块尺寸。
- **逐对象碰撞调校：** 为岩石、树干、山祠、木匣、灵泉、NPC、灵草和妖兽分别配置圆形、矩形或明确的无碰撞策略。
- **锚点与偏移：** 每个对象独立保存局部锚点坐标、额外偏移和碰撞尺寸；碰撞中心/矩形原点按 `对象原点 + 局部锚点 + 额外偏移` 计算。移动对象时会同步更新游戏实体和碰撞体。
- **验证：** 检查地图封闭边界、图块合法性、出生点、任务目标可达性、碰撞体完整性和可见对象/碰撞位置一致性。
- **本地应用：** 编辑器先保存本地草稿；通过全部校验后点击“保存并应用”，游戏运行时会从同一浏览器来源的 localStorage 读取配置。重新打开游戏即可看到修改。大地图使用固定 960×576 视口和跟随镜头；扩大世界尺寸不会把整个世界缩小塞进画布。
- **导入/导出：** 可导入或导出 `shanhai-wendao.world/v3` JSON 配置。导出文件可备份或迁移到另一浏览器。

编辑器不上传地图数据，也不自动改写仓库文件。对象位置暂时由游戏逻辑管理；本版聚焦地图与碰撞调校。八方向键盘移动、固定视口相机和可见图块裁剪已实现；林砚已接入原创八方向 SVG 精灵表，每个方向包含待机与行走两帧；角色阴影独立配置。该素材是为本项目创作的合理替代设计，不冒充教程原素材。玄清道人已接入独立八方向原创精灵表，并按玩家相对位置转向；妖兽、技能特效和环境物件的原创素材继续补齐。原教程视频帧仍未作为视觉对照证据，因此替代素材不代表教程像素级复刻。

## 第一版玩法

1. 与玄清道人交谈，接取「谷中初试」。
2. 在青岚谷采集三株灵息草。
3. 驱逐雾尾灵狐或山魈。
4. 回到玄清道人处交付历练，领取灵石与灵气奖励。
5. 到灵泉旁按 R 吐纳，恢复灵力、积攒灵气。
6. 使用 J 御剑斩、K 火符术战斗；E 与 NPC/木匣交互。
7. 使用右上角按钮保存或读取本地存档。

## 控制

- WASD / 方向键：移动（支持八方向）
- E：对话、开启木匣、灵泉交互
- J：御剑斩
- K：火符术（消耗灵力与灵气）
- R：灵泉吐纳

## 技术与边界

- 原生 HTML/CSS/JavaScript + Canvas 2D，无第三方运行时依赖。
- 地图、NPC、妖兽、植被和特效仍有程序绘制占位；林砚使用原创八方向精灵表；图标标识为原创 SVG。
- 存档和编辑器配置使用浏览器 localStorage，仅保存在当前浏览器来源。
- 第一版没有联网、账号、多人、复杂装备词条或完整境界系统。
- 当前版本为可玩垂直切片，不声称已复刻教程中的全部功能。

## 验证

需要 Node.js 22+：

```sh
npm install
npm test
```

测试分成规格契约、PNG 碰撞生成器、地图/碰撞几何、编辑器模型、真实键盘游戏流程和编辑器浏览器集成。浏览器测试不允许通过内部接口修改游戏状态；游戏测试通过键盘完成移动、碰撞、任务、战斗、暂停与存档验收。编辑器测试会真实绘制图块、应用碰撞偏移，并重新加载游戏确认运行时消费了配置。

## Reference fidelity

The tutorial's implementation technology is not copied, but the observable result is the acceptance target. The current subtitle-derived collision/anchor clues and unresolved visual evidence are tracked in [`tutorial-evidence.md`](./tutorial-evidence.md). Do not mark reference parity as passed until video frames and real-input outcome comparisons are complete.

## Final acceptance

The complete, source-specific pass/fail standard is in [`ACCEPTANCE.md`](./ACCEPTANCE.md). A green gameplay smoke test is not final reference acceptance; visual evidence and autonomous AgentFactory production remain separate gates.

## Sprite-silhouette collision pipeline

Full per-asset manifest fields, coordinate conventions, matte handling and review procedure are documented in [`ASSET-COLLISION.md`](./ASSET-COLLISION.md).

The project includes an offline PNG collision generator:

```sh
npm run test:assets
npm run assets:colliders
```

Configure each real sprite in `assets/collision-manifest.json` with its own alpha threshold, component filter, contour tolerance, anchor, offset, collision mode and world placement. If the render PNG contains a shadow, glow or other visual pixels that must not collide, provide a separate same-sized `mask_image` matte for that asset; the original render image is never modified. No tuning values are inferred or shared between assets. The generator preserves the exact thresholded pixel mask (including concavities, holes and disconnected islands), emits simplified contours for inspection, and writes a per-asset PNG overlay to `assets/collision-debug/`. Runtime circle-vs-mask collision uses the exact mask; contour simplification never changes collision behavior.

**Current asset limitation:** the world is still drawn procedurally with Canvas 2D and `assets/` contains no world-object sprite PNGs. The manifest is intentionally empty, so no fabricated image collider is active. Existing procedural colliders remain explicitly unverified placeholders until real sprite assets are supplied and individually calibrated. The decorative seal SVG is not treated as a world collider.
