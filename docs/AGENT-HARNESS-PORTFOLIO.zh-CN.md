# Harness 实施清单与代码映射

对外项目定位和演示验收标准见[参考边界与作品集场景](HARNESS-REFERENCE-AND-PORTFOLIO.zh-CN.md)。本文负责把路线映射到当前代码和后续工程步骤。

## 目标

把 AgentFactory 逐步整理成一套可运行、可审查、能展示真实长程工作的 Agent Harness。展示材料来自实际任务、运行记录、测试和交付物；每个案例都写清楚哪些通过了验证，哪些仍未完成。

## 参考项目：OpenHands Software Agent SDK

采用 OpenHands Software Agent SDK 作为架构参照。它把 Agent SDK、Agent Server、workspace、事件/API、插件与示例分层；配套的 OpenHands Extensions 仓库分别组织 skills、plugins、apps 和可运行集成示例。SDK 与扩展目录为 MIT 许可。

- SDK：<https://github.com/OpenHands/software-agent-sdk>
- 扩展目录：<https://github.com/openhands/extensions>
- Agent Server 架构：<https://github.com/OpenHands/software-agent-sdk/tree/main/openhands-agent-server>

AgentFactory 按现有 Go 与 StepHarbor 合约实现对应边界，不引入第二套必需的调度器或模型运行时。若后续直接复用上游代码，保留其 MIT 版权与许可文件，并在案例和依赖清单中标明来源。

## 与现有 AgentFactory 的对应关系

| Harness 职责 | AgentFactory 的现有边界 | 下一步 |
| --- | --- | --- |
| Agent run 与决策会话 | StepHarbor 生产 DAG、外部决策请求/响应、request digest | 把一次任务的阶段、决策、重试、停止原因汇总成可回放的 run 记录 |
| 工具调用 | 注册的 StepHarbor capability、MCP/ACP decision provider | 继续通过显式 allowlist、类型校验和 effect 策略接入外部工具 |
| Middleware | StepHarbor Worker Middleware；已用于注入安全的 job identity、attempt、replay count 和 generation | 把可复用的决策上下文、追踪与策略接入放在现有 middleware/typed capability 边界 |
| Workspace 与产物 | 私有 artifact store、证据清单、媒体附件与外部决策目录 | 每个 demo 固定输入摘要、产物摘要、运行配置和清理规则 |
| Skills 与版本治理 | Recipe/Skill catalog、held-out evaluation、promotion、rollback | 用独立的可运行示例证明升级与回滚的判断依据 |
| 服务与扩展示例 | `cmd/agentfactory-service`、MCP 配置及现有 examples | 统一示例入口、配置、README、fixture 和验收命令 |
| 事件与可观测性 | CLI 阶段事件、日志、执行报告和决策收据 | 补一份面向使用者的事件时间线，显示每阶段耗时、状态和证据链接 |

Skill catalog 的数据热更新不会热换 Go handler 或 StepHarbor 执行引擎；代码变更仍需构建和受控重启。运行恢复也必须以已记录的持久化边界为准。

## 现有能力和未完成项

当前分支已包含 StepHarbor 中间件上下文、外部决策的文件/MCP/ACP 接口、Recipe catalog 的评估/晋升/回滚契约，以及 production-cycle 和阶段日志等基础。参见：

- [外部决策契约](EXTERNAL-DECISIONS.md)
- [Skill 目录与晋升](SKILL-CATALOG.md)
- [Skill 评估](SKILL-EVALUATION.md)
- [生产生命周期](PRODUCTION-CYCLE.md)
- [剩余工程工作](TODO.md)

仍需取得并验证 Agent Extend 的真实 MCP 工具 schema、授权方式和媒体传输契约，才能完成自动派发。全进程崩溃恢复、真实音频审听能力，以及无人值守视频从输入到独立验收的完整记录，都不能从 mock 或单节点成功推断。继续遵守现有 P0 门禁。

## 分阶段实现

### 阶段 1：一个最小 Harness 示例

建立一个短任务示例，覆盖 run 创建、StepHarbor capability 调用、一次外部决策、middleware 上下文、artifact 收据和可读阶段事件。先用确定性 fixture 验证完整合约，再接入经授权的真实 host。沿用既有决策 provider，不增加独立 agent loop。

验收材料：一条从输入摘要到最终结果的完整 run；请求/响应 digest；中间件字段；取消和超时结果；本地测试命令。

### 阶段 2：插件和 Skill 示例

整理可复制的插件接入示例：注册一个有版本、输入输出类型和 effect 声明的 capability；演示通过 middleware 执行；演示 allowlist 拒绝不安全配置。另提供 Skill evaluation、promotion、rollback 示例，使用独立 holdout，并展示晋升收据与回滚后的 active revision。

验收材料：新用户能按 README 运行；无凭据的离线测试覆盖成功、错误和拒绝路径；真实模型输出不会被标记为独立验证。

### 阶段 3：长程任务恢复示例

选择一个有真实阶段边界的既有项目，演示进程中断、恢复、重复响应、过期响应、取消和失败恢复。仅在框架和应用确实能重启后恢复时，才宣传 durable resume；否则如实显示受限于 live handoff 或本地阶段 journal。

验收材料：崩溃前后 run ID 与 artifact lineage；外部副作用的幂等/拒绝重放证据；最终验收收据。

### 阶段 4：作品集案例页

先在项目 README 中提供案例索引；案例稳定后，可从同一份机器可读 manifest 生成公开页面，避免 README 和网页状态分叉。每个案例采用统一结构：

1. 目标与输入类型。
2. 运行架构图和插件边界。
3. 持续时间、阶段数、模型/工具调用数、成本与耗时（能可靠测量时）。
4. 真实输出和可复核的运行/CI/测试证据。
5. 失败过的边界、修复过程和仍未支持的部分。

公开前移除私有视频、token、个人路径和敏感模型请求；公开视频/样例必须由用户授权或使用合成数据。

## 招聘能力映射

| 目标能力 | 作品集证据 |
| --- | --- |
| Agent Runtime 与长程执行 | run 状态、恢复语义、事件时间线、取消与超时处理 |
| 插件、MCP/ACP 与工具治理 | 类型化 capability、allowlist、effect/授权策略、传输 fixture 和真实握手 |
| Skill lifecycle 与评估 | holdout 设计、评估结果、promotion/rollback 收据及防数据泄漏说明 |
| 工作流与可靠性工程 | StepHarbor DAG、middleware、重试/幂等策略、故障注入和 CI/Race 证据 |
| 多模态产品交付 | 原始媒体来源、ASR/画面证据、编辑决策、渲染成片和独立质量门禁 |
| 系统性能 | 与真实任务绑定的耗时、吞吐、资源和成本数据，并注明测量条件 |

该映射先按 Agent Platform / Agent Infrastructure / AI 应用工程岗位准备。之后用目标岗位的真实招聘描述替换通用能力标签，不把“写了某个框架”当作能力证明。

## 用当前招聘样本校准能力映射

2026-12-17 核对的官方岗位样本包括 [OpenAI Software Engineer, Agent Platform](https://openai.com/careers/software-engineer-agent-platform-san-francisco/)、[OpenAI Software Engineer, API Agents](https://openai.com/careers/software-engineer-api-agents-san-francisco/) 和 [Microsoft AI Software Engineer, Agent Platform](https://microsoft.ai/careers/job/4524536009/)。这些岗位反复强调：长程任务的状态/资源/重试/恢复，受控工具与安全执行，API 和可复用能力，可靠性/时延/成本，事件轨迹、评估和端到端产品交付。招聘页会变化；正式求职时应按目标岗位的最新描述校准。

| 招聘能力 | AgentFactory / StepHarbor 展示方式 |
| --- | --- |
| Harness、工作流和长程恢复 | StepHarbor DAG、middleware、任务身份、重试/取消语义，以及一次可复核的中断恢复演示 |
| 工具接入与授权 | MCP/ACP typed capability、allowlist、effect 边界、拒绝路径测试、真实 host 授权记录 |
| 评估与轨迹 | Agent 决策事件、失败分析、独立 holdout、Skill 晋升/回滚收据 |
| 生产可靠性与效率 | 可复跑的 CI/Race、真实工作负载的并发/时延/资源/成本数据和测量条件 |
| 产品交付 | 原口播与模板生成的实际成片、独立质量门禁；游戏案例用独立可玩性回归证明跨领域复用 |

表格描述的是需要展示的证据，不是当前完成状态。任何尚未通过的 host 授权、整任务恢复、真实音视频评估或端到端验收都保持为开放项。

## 首批作品案例来源

| 项目 | 展示的长程工作 | 发布前需要的可复核证据 |
| --- | --- | --- |
| StepHarbor | Go 工作流/编排、Worker Middleware、并发与故障处理、存储和性能演进 | 固定 commit 与运行配置；可复现的基准/故障场景；测试、Race 和 CI 结果；注明机器与数据规模，不把合成测量写成真实视频吞吐 |
| AgentFactory 视频 | 从原口播与模板到粗剪、精剪、字幕/音画审查、导出和验收 | 私有输入摘要、各阶段事件和决策收据、可播放的实际成片、媒体质量验收和任务恢复结果；未跑通时标成实验并列出阻塞项 |
| 山海问道游戏 | 从内容知识到第一章游戏，覆盖碰撞、NPC/任务/装备和浏览器回归 | 来源证据与推断分开；可运行游戏产物、脚本化浏览器验收、测试和 CI 记录；编辑器结构校验不代替可玩性验收 |
| Skill 生命周期 | 研究材料形成 Recipe/Skill，经留出评估、晋升，再验证回滚 | 候选与基线版本、留出集摘要、逐项评估结果、晋升与回滚收据；单次成功或模型自评不算泛化证明 |

这些是作品集的案例来源，不是完成声明。公开页只链接实际存在的 commit、workflow run、测试报告和授权产物；某项证据尚未生成时，清楚标记为待验收。

## 上游示例的复现规则

按示例的用途和接口复现到 AgentFactory：保留上游示例可说明的功能边界，再用 AgentFactory 的 Go capability、StepHarbor middleware、artifact 和验收契约完成对应实现。每个示例独立可运行、记录上游来源和版本；只搬运代码时履行上游许可证要求。示例的数量不作为完成标准，真实长程任务的验收证据才是。

## 首个执行顺序

1. 先完成当前 P0：核实真实 host tool contract，跑通有授权的自动决策派发和响应提交。
2. 用这条路径做阶段 1 示例，避免单独另建一套 harness。
3. 再补插件/Skill 的可复制 examples 和长程恢复案例。
4. 最后整理作品集索引，并按目标招聘描述补充能力映射。
