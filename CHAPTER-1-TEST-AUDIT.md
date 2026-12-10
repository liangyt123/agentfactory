# 第一章测试用例与现有代码审计

- 审计对象：`examples/shanhai-wendao`
- PR：[#3](https://github.com/liangyt123/agentfactory/pull/3)
- 审计分支：`feat/shanhai-wendao-first-playable`
- 审计提交：`f84c4e199b3fa47ca643574a0a1b25da82a49a59`
- CI 证据：[Run 48575132585](https://github.com/liangyt123/agentfactory/actions/runs/48575132585)
- 本文目的：先冻结验收行为并审查现有实现；本文提交不修改游戏实现，也不修改现有测试预期。

## 1. 审计结论摘要

当前不是“第一章所有逻辑都没做好”。现有领域模型、地图几何和大部分完整游戏流程已有较充分实现及测试。当前 CI 的两个失败集中在：

1. **存档往返的运行时状态契约不一致**：新游戏初始化时，普通敌人的 `dormant` 是 `undefined`；读取存档后，`loadGame()` 将它规范化为 `false`。语义相同，但只读快照暴露的结构不同，导致存档往返断言失败。应统一产品状态初始化，不应放宽测试。
2. **编辑器真实输入碰撞用例的输入时长不足**：用例从玩家与灵狐相距约 160px 的位置开始，只推进 350ms；玩家移动速度为 168px/s，最多移动约 58.8px，灵狐仍会追击并改变碰撞边界。该时长不足以证明玩家已经接触并停在动态碰撞边缘。当前失败不能据此认定运行时碰撞失效。

CI Run 48575132585：
- 规格/素材、领域状态机、地图可达性/碰撞几何三个门禁通过。
- 真实游戏浏览器流程在 `tests/smoke.mjs:692` 失败。
- 编辑器浏览器验收在 `tests/editor-smoke.mjs:286` 失败。

**审计阶段不修改实现或断言。** 先将以下用例和根因作为共同基准。

## 2. 测试用例矩阵

状态说明：
- **通过（本次 CI）**：本次运行中对应门禁通过，或浏览器脚本已执行到该断言之前且相关断言通过。
- **失败（已定位）**：本次 CI 明确失败，并已定位到实现契约或测试场景问题。
- **未执行**：同一个串行浏览器脚本在更早断言失败，后续用例没有运行；不能把“测试文件里有断言”当作“本次已验证”。
- **待补证据**：当前自动化覆盖不足，或验收规范明确指出仍缺外部参考证据。

| ID | 验收域 | Given / When | Then / 不变量 | 现有实现 | 现有测试与证据 | 审计状态 |
|---|---|---|---|---|---|---|
| MAP-01 | 地图结构 | 加载默认世界 | 地图矩形、图块合法、边界封闭、尺寸与行列一致 | `world.js`：地图校验、图块与边界碰撞 | `tests/world.test.cjs`：地图结构；CI 地图门禁 | 通过 |
| COL-01 | 静态碰撞 | 玩家接近水、岩石、树、祠堂、箱子、灵泉、NPC | 完整玩家半径不得进入阻挡区域；可通行区域不得误阻挡 | `world.js:isBlocked/moveCircle` | `world.test.cjs`：圆碰撞、滑动、穿透与边界 | 通过 |
| COL-02 | 对象碰撞策略 | 每个场景对象加载碰撞配置 | 每个对象显式声明 none/circle/rect 等策略；锚点和偏移独立生效 | `world.js:colliderAt/isBlocked`、`editor-model.mjs` | `world.test.cjs`、`editor-model.test.mjs`、`collider-generator.test.mjs` | 通过（模型/几何） |
| MOVE-01 | 移动状态 | 输入四方向及八方向键盘组合 | 对角速度归一化；朝向正确；松键回 idle；位移状态不得与攻击/死亡冲突 | `runtime-state.mjs`、`game.js:movePlayer/update` | `runtime-state.test.mjs`、`tests/smoke.mjs:276-383` | 通过（本次已执行部分） |
| PATH-01 | 路径可执行性 | 从出生点到 NPC、采集物、敌人、交互点寻路 | 每条路径边必须由同一个运行时移动解析器真实执行到达 | `world.js:moveCircle/canTraverse/findPath` | `world.test.cjs`：路径边执行、移动对象碰撞；CI 地图门禁 | 通过 |
| PATH-02 | 路径与真实输入一致 | 玩家通过真实键盘走完整主线 | 不得出现寻路可达但键盘移动卡住；不能跳过碰撞验证路点 | `tests/smoke.mjs:89-120` 导航辅助；`game.js:movePlayer` | `tests/smoke.mjs` 完整流程；本次已走到存档回归断言 | 部分通过；需保留端到端回归 |
| ANIM-01 | 角色动画 | 行走、停止、攻击、待机、无敌闪烁 | 状态选择与可见帧一致；攻击姿态与行走姿态分离 | `game.js` 渲染/姿态选择 | `tests/smoke.mjs:261-383`、`sprite-sheet-validator.test.mjs` | 当前程序化姿态有测试；参考素材一致性待补 |
| COMBAT-01 | 普通战斗 | 敌人进入攻击范围、前摇、玩家离开范围或被命中 | 前摇期间不提前伤害；离开范围应落空；冷却有效；伤害/恢复窗口正确 | `combat-model.mjs`、`game.js:update` | `combat-model.test.mjs`、`tests/smoke.mjs:441-480` | 通过（本次完整流程已到最终存档） |
| COMBAT-02 | 最终首领 | 完成前置任务后接受最终试炼 | 首领解封；三种预警攻击；重击恢复窗口；半血二阶段；真实键盘击败 | `combat-model.mjs`、`game.js:update`、任务状态 | `combat-model.test.mjs`、`tests/smoke.mjs:579-635` | 通过（本次已执行至后续存档断言） |
| INV-01 | 背包与装备 | 获得、堆叠、筛选、排序、装备、卸下、使用消耗品 | 数量上限、装备引用合法、派生属性正确、无效使用不扣物品 | `inventory.mjs` | `inventory.test.mjs`、`tests/smoke.mjs:219-240,450-455,502-575` | 通过 |
| CRAFT-01 | 制作/炼丹 | 材料足够、不足、背包容量不足、配方错误 | 材料扣除与产物发放原子化；失败不改变原背包 | `crafting.mjs`、`inventory.mjs` | `crafting.test.mjs` | 领域测试通过；完整 UI 操作未作为本次主线必经步骤 |
| QUEST-01 | 第一主线 | 接取任务、采集三株灵草、击败妖兽、回 NPC | 未接取不得推进；条件齐全才完成；奖励只发一次 | `quest-model.mjs`、`game.js:interact/collectNearby` | `quest-model.test.mjs`、`tests/smoke.mjs:424-510` | 通过 |
| QUEST-02 | 第二主线 | 第一主线完成后调查祠堂并在灵泉吐纳 | 两个目标都完成才能交付；奖励只发一次 | `quest-model.mjs`、`game.js:interact` | `quest-model.test.mjs`、`tests/smoke.mjs:511-557` | 通过 |
| QUEST-03 | 支线与首领解锁 | 第二主线完成后接支线、灵泉吐纳、回 NPC | 支线奖励一次；首领任务不得提前解锁 | `quest-model.mjs`、`game.js` | `quest-model.test.mjs`、`tests/smoke.mjs:558-588` | 通过 |
| CULT-01 | 修炼与突破 | 灵泉修炼、经验达到阈值、在祠堂提交材料突破 | 经验不自动改境界；冷却/灵气/材料成本准确；失败不扣资源 | `progression.mjs`、`meditation.mjs`、`breakthrough.mjs` | 对应四组领域测试、`tests/smoke.mjs:193-206,482-550` | 通过 |
| SAVE-01 | 当前版本存档往返 | 击败首领后保留一只受伤且移动过的敌人，保存、刷新、读取 | 位置、HP、存活状态、派生生命周期及可观察状态一致 | `game.js:saveGame/validateSave/loadGame` | `tests/smoke.mjs:656-692` | **失败：状态字段规范化不一致** |
| SAVE-02 | 存档损坏原子性 | 加载损坏/不可能的存档 | 拒绝加载；玩家、背包、任务、敌人等当前状态不得部分改变 | `game.js:validateSave/loadGame` | `tests/smoke.mjs:714-736` | 未执行（被 SAVE-01 阻断） |
| SAVE-03 | 旧版本迁移 | 依次加载 v9 至 v2 合法旧存档 | 保留旧进度；新字段使用明确默认值；迁移不丢失既有布局/任务 | `game.js:validateSave/loadGame` | `tests/smoke.mjs:737-822` | 未执行（被 SAVE-01 阻断） |
| MOBILE-01 | 触屏控制 | 窄屏按住方向、松开、点击攻击 | 按下传入真实输入；松开清除输入；动作走同一业务处理器；布局不横向溢出 | `game.js` 触屏输入、`style.css` | `tests/smoke.mjs:825-858` | 未执行（被 SAVE-01 阻断）；取消/失焦等边界需单独用例 |
| EDIT-01 | 地图编辑 | 绘制图块、缩放地图、导入导出、恢复草稿、保存 | 草稿可恢复；导入导出结构不丢；缩放保留内区并维持边界 | `editor.js`、`editor-model.mjs` | `editor-model.test.mjs`、`tests/editor-smoke.mjs:59-120` | 通过（本次已执行） |
| EDIT-02 | 外观与阴影 | 修改 NPC 锚点、阴影参数、禁用/启用阴影 | 画面立即反映；无效值阻止预览和保存；刷新后保留 | `editor.js`、`scene-assets.mjs` | `tests/editor-smoke.mjs:127-201` | 通过（本次已执行） |
| EDIT-03 | 碰撞编辑往返 | 移动对象、修改形状/锚点/偏移，保存并重载游戏 | 运行时实体和碰撞体同步；旧位置解除阻挡、新位置产生阻挡；轮廓随相机移动 | `editor.js`、`world.js` | `tests/editor-smoke.mjs:202-278`、`editor-model.test.mjs` | 通过（到真实输入断言之前） |
| EDIT-04 | 动态碰撞真实输入 | 玩家出生在 y=410，灵狐位于 y=250 并追击；按 W 接近碰撞边缘 | 真实键盘移动最终停在移动中的圆形碰撞体边缘；不得传送/直接改玩家状态 | `game.js:movePlayer/update`、`world.js:moveCircle/isBlocked` | `tests/editor-smoke.mjs:239-293` | **失败：当前用例输入时长不足，尚不能判定产品碰撞缺陷** |
| EDIT-05 | 敌人攻击/死亡/复活/出生点回退 | 玩家在动态碰撞边缘受击、死亡后恢复；敌人死亡后不再阻挡 | 攻击按状态机结算；恢复到合法出生/备用点；死亡敌人碰撞消失 | `game.js:update/respawnPlayer`、`world.js` | `tests/editor-smoke.mjs:287-334` | 未执行（被 EDIT-04 阻断） |
| FACTORY-01 | AgentFactory 自主生产闭环 | 工厂读取证据、生成规格/代码、执行测试并迭代 | 必须由 AgentFactory 自己生产并留下执行轨迹，不能以人工编写代码冒充 | 生产流程 | `ACCEPTANCE.md` 第 3.G 节 | 尚未实现；不属于本次游戏 CI 失败 |
| FIDELITY-01 | 教程参考一致性 | 对照原始视频帧、素材与运行画面 | 地图构图、角色帧、阴影、对象碰撞参数有来源证据 | 素材/渲染管线 | `ACCEPTANCE.md` 第 1-2、5-6 节 | 待补证据；当前文档明确标记参考视觉比较受阻 |

## 3. 两个当前失败的根因审查

### 3.1 SAVE-01：普通敌人的 dormant 字段初始化不一致

证据：
- `game.js` 初始化敌人时，profile 只有最终 guardian 声明了 `dormant:true`；普通敌人对象没有显式 `dormant:false`。
- `loadGame()` 重建敌人时明确写入 `dormant: enemy.kind === "guardian" && !guardianQuest.accepted`，因此普通敌人变为 `false`。
- 只读测试快照 `window.__GAME_TEST__.snapshot()` 直接暴露 `dormant:e.dormant`。
- CI 实际差异：`mist-fox` 与 `stone-wolf` 的期望值为 `undefined`，读取存档后的实际值为 `false`；位置、HP、alive 等字段没有显示出不同。

判定：**产品状态初始化契约缺陷（低风险、明确）**。`dormant` 是运行时状态字段，应该始终为 boolean。保存文件不必持久化这个派生字段；应在新游戏初始化时给普通敌人显式默认值，使新建和读取后的状态形状一致。不能删掉快照字段，也不能把存档断言改成只比较部分字段。

### 3.2 EDIT-04：真实键盘输入用例没有推进到碰撞边缘

现有用例：
- 玩家出生点：`(235, 410)`。
- 灵狐编辑后出生点：`(235, 250)`。
- 先推进 900ms 让灵狐追击，再按住 W 仅推进 350ms。
- 玩家速度：`168px/s`，350ms 理论最大位移约 `58.8px`。
- 灵狐速度：`38px/s`；其追击还会改变动态碰撞边缘。
- 断言却要求玩家在这 350ms 后已经位于动态碰撞圆的接触边缘（`tests/editor-smoke.mjs:286`）。

从初始间距和双方速度估算，350ms 不足以让玩家到达该接触边界；当前失败不能证明 `moveCircle/isBlocked` 漏掉碰撞。现有静态测试和编辑器前置断言已证明：
- 配置已保存并加载到游戏；
- 圆形碰撞半径、锚点、偏移进入运行时；
- 轮廓位置跟随移动中的敌人；
- 碰撞查询对动态对象使用实时坐标。

判定：**测试场景/输入时长缺陷，产品碰撞仍需通过正确用例验证**。正式修订用例应采用逐帧真实键盘输入，并以“玩家与动态 collider 的距离达到接触阈值，随后继续保持输入若干帧仍不穿透”为成功条件；等待必须有明确上限，超时应输出双方坐标、距离、碰撞几何、输入状态和逐帧位移。不要单纯把固定时间改大后就宣布通过。

## 4. 现有测试体系的结构性问题

1. `tests/smoke.mjs` 和 `tests/editor-smoke.mjs` 是很长的串行脚本。前段失败会让后续存档迁移、移动端、攻击/复活、预览等用例完全不执行。应按上表用例 ID 拆成独立场景，保留一个全章端到端流程作为最终集成门禁。
2. 当前状态机和领域模型测试覆盖较好，但它们不能替代浏览器输入、渲染、真实碰撞和存档 round-trip。
3. 只读快照目前把内部可选字段直接暴露出来。对状态机状态，需定义稳定的快照 schema：布尔字段必须是布尔值；派生字段要说明是否属于快照契约；不应让 `undefined` 偶然泄漏。
4. `ACCEPTANCE.md` 的“Current status”仍写着“Current playable flow — Real-input browser test passed”，与本次 PR head 的实际失败状态不一致，属于过期状态记录，应在修复后更新。
5. 参考视觉一致性与 AgentFactory 自主生产是独立验收门禁。即使游戏 CI 全绿，也不能自动宣称这两项已完成。

## 5. 修复顺序（审计后建议）

| 顺序 | 工作 | 类型 | 完成条件 |
|---|---|---|---|
| P0 | 统一新建/读取敌人的 dormant boolean 默认值 | 产品代码 | SAVE-01 原断言不变并通过；新建、存档读取快照结构一致 |
| P0 | 重写 EDIT-04 的输入场景为基于动态接触状态的逐帧验证 | 测试用例 | 真实键盘输入到达碰撞边界；继续输入不会穿透；失败有逐帧证据 |
| P1 | 将长浏览器脚本拆为独立用例场景 | 测试架构 | 任一场景失败不会阻止其它用例执行；全章主线仍有一条真实输入集成回归 |
| P1 | 补充移动端 pointercancel、失焦、交互/修炼/消耗品触屏操作 | 测试覆盖 | 对应 `game-spec.json` 要求有独立用例 |
| P1 | 修正过期验收状态与报告 | 文档 | 文档状态与实际 CI run/head SHA 一致 |
| P2 | 补齐参考帧与视觉对照证据 | 产品验收证据 | 每项视觉要求有来源定位、对照图和人工签收 |
| P2 | 验证 AgentFactory 自主生成与失败迭代 | 工厂验收 | 留下真实生产 trace，不能用人工直接写游戏代码替代 |

## 6. 本次审计边界

- 本次提交只建立测试用例和代码审计记录。
- 没有修改游戏代码。
- 没有修改现有测试断言。
- 没有将未执行的测试标记为通过。
- 下一步应按第 5 节顺序修复两个明确问题，再拆分浏览器场景并跑完整第一章回归。
