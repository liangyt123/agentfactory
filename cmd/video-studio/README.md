# AgentFactory 视频制作工作台

工作台在本机提供上传、模板库、任务进度、成片预览和下载。浏览器不直接读写规则库、文件路径、模板证据或审批状态。视听决策和质量验收仍由 AgentFactory 既有生产流程执行，见[编排与验收](../../docs/VIDEO-STUDIO-ORCHESTRATION.zh-CN.md)。

只想先验证 SQLite？见[空 Studio 和可重建的合成规则库](../../docs/FROZEN-TEMPLATE.md#可复现的公开-sqlite-示例)。

## 本机启动

在仓库根目录运行。依赖 Go 1.25、FFmpeg 和 FFprobe（位于 PATH）。运行真实流程前先按[视频生产手册](../../docs/AUTONOMOUS-VIDEO.md)准备 HyperFrames、Chrome、本地语音识别模型，以及已获授权、支持视频工作流所需模态的 MCP 决策服务。以下路径是示例，必须改为本机绝对路径：

```sh
mkdir -p bin
go build -o ./bin/agentfactory .
go build -o ./bin/video-studio ./cmd/video-studio
export AF_STUDIO_CLI="$PWD/bin/agentfactory"
export AF_STUDIO_HF_EXECUTABLE=/opt/node/bin/node
export AF_STUDIO_HF_ENTRY=/opt/hyperframes/cli.js
export AF_STUDIO_DECISION_MCP=/private/agentfactory/decisions.json
export AF_STUDIO_PYTHON=/opt/asr/bin/python
export AF_STUDIO_ASR_MODEL=/private/agentfactory/faster-whisper
./bin/video-studio
```

浏览器打开 [http://127.0.0.1:8791/](http://127.0.0.1:8791/)。改端口或数据位置可使用 `-port 8792 -data /private/studio`，以启动日志里的地址为准。未配置制作引擎也能打开页面、接收并校验视频，但任务会显示服务未配置，不会创建可用模板或假成片。

- **上传参考视频**：选择有权使用的带声音视频，输入模板名称。任务在后台分析；模板通过校验才出现「使用模板」。上传过的参考视频只用来分析与审计，不是新片可直接复用的素材。
- **模板库**：选择已就绪的模板，回到创作台上传另一条口播视频。相同字节的参考成片不能作为自己的原稿。检查名称和本机预览，点击「开始制作」。
- **我的作品**：点开进度查看已执行的阶段。离开页面后服务仍需保持运行。必要素材缺失、决策服务中断或验收失败时不会开放下载；授权与补料依赖已配置的生产服务，网页本身不会把原稿外发到搜索引擎。只有匹配验收凭据、文件摘要及长度的成片才会提供预览和下载。

## 范围与数据

- 服务只监听 IPv4 回环地址，按浏览器随机的 HttpOnly / SameSite 私有凭据隔离工作区，不是公网多租户登录系统。不要通过反向代理直接暴露。固定浏览器和主机名使用；清除站点凭据后无法直接恢复访问。涉及外部服务时，应先配置可信账号、访问控制、TLS、隔离执行、配额与数据保留政策。
- 数据保存在系统用户配置目录下的 `agentfactory/video-studio`（或指定私有 0700 目录）。一份目录运行一个实例。该目录含私有媒体、缩略图、步骤记录、验证凭据、CAS 和 SQLite，不能放在网页静态目录或提交进 Git。备份须停机并包含整个目录。不会自动删除已受理的项目或原稿；每次启动仅清除超过一天的未受理上传残留。
- 支持一个视频轨、至少一个音频轨的 MP4/MOV/M4V 容器；单文件不超过 512 MiB、最长 30 分钟（与生产引擎一致）、单边不超过 4096 且不超过 900 万像素。两路并发上传；每个工作区最多三个待执行或执行中的任务。按摘要去重后原稿每个工作区 4 GiB、全部工作区 16 GiB。制作缓存、CAS 和产物另占空间，需配置主机磁盘配额。单次制作时限两小时，结果下载上限 4 GiB。
- Studio 自有表分别保存媒体、项目、已就绪的不可变模板版本、任务、事件、已验收交付件。StepHarbor 任务与项目共用一次 SQLite 接纳事务。排队中的任务可由持久队列恢复；结果不明的中断作业停止并保留记录，不盲目重放外部操作。浏览器只显示最近 100 个制作项目，已学习模板独立保留。
- 参考视频和原稿必须来自不同文件；字节摘要防止误选同一文件，不构成语义判重或进程级隔离。模板库的「已就绪」表示这一版规则与专用 Skill 能被解析、绑定，不表示已验证对所有题材都能还原。

## 回归

```sh
go test -count=1 ./cmd/video-studio ./internal/studioengine
go test -race -count=1 ./cmd/video-studio
# 可选：Node.js 可加载 playwright 且已安装 Chromium、支持 libx264 的 FFmpeg
AF_STUDIO_BROWSER=/absolute/path/to/chrome go test -count=1 -run '^TestBrowser$' -v ./cmd/video-studio
```

浏览器测试可设置 `AF_STUDIO_SHOTS` 为已有私有截图目录。它会在独立数据目录启动真实 HTTP、SQLite、StepHarbor，使用仅编入 Go 测试的引擎和合成文件检查桌面、手机、模板复用、预览及下载字节。该测试不是实际成片的质量声明，也没有任何生产环境开关能启用测试引擎。

模板卡只展示该不可变版本已提取的能力摘要：画面组织、镜头节奏、调色、转场来源和仍未知的项。摘要在版本入库时同时绑定规则与 Skill 摘要，不能由上传内容或网页直接填写。旧版本没有摘要时显示「未附风格资料」，不补编能力。安全默认或新片策略会单独标记，不代表原片采用了同一转场。

## 人工审片

打开「我的作品」→「只看待审」→「开始审片」。播放时点「标记起点」，需要标注一段时再点「标记终点」，也可输入秒数。选择分类并保存，点批注回看。母版对照和整片观看需分别确认。请先打开自己的参考视频作对照。

- 工作台新制作且已有有效生产回执的成片会进入人工复核。确认通过后才显示正式下载。打回重做会在同一事务中保留旧版、创建新的 StepHarbor 任务并绑定原口播和模板，批注传给导演决策。旧版不可重新通过。仍需配置制作引擎。历史已交付版本保持原有下载校验。
- 「导入待审 MP4」支持独立候选片，无需模型回调。导入仅供预览和记录人工意见。没有生产绑定的文件无法自动返工或升级为已验证成片。
- SQLite 视图 studio_skill_cases 按 owner、模板、文件摘要、时间范围、类别、意见和返工结果关联。工作区查询必须限定 owner。批注用于回归和后续技能评估，不直接覆盖共享规则。浏览器会话是私有工作区的访问凭证。
