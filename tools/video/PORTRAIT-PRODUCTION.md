# 竖屏试剪与返工

## 运行环境预检

在仓库根目录执行 `python tools/video/portrait_trial.py config.json --check-runtime`，只运行 StepHarbor 的 runtime 节点，不转写、不调模型。口播检查可同时指定 --voice-only。恢复已有候选无需重新安装渲染器，实际返修仍需要原生渲染依赖。

Linux 默认检查 ~/.local/share/agentfactory/portrait，可用 AF_PORTRAIT_RUNTIME 指定安装目录。CLI 仅复用指向当前工作树的启动器。升级时用 bash tools/video/setup-portrait.sh 重新构建。Windows 启动 Linux 配置时将 config.json 放在第一个参数，private 使用绝对 Linux 路径。可设置 AF_PORTRAIT_DISTRO 和 AF_PORTRAIT_WSL_LAUNCHER，后者是 Linux 启动器绝对路径。WSL 拒绝访问时返回 runtime_blocked，不把 /mnt 路径当成本地文件创建。进程内 produce 使用宿主自身的 Python 环境。

首次正式生产缺少依赖时直接停止。allow_draft_preview 为 true 且模板等待审核时，可使用本地诊断版检查字幕和口播时间。draft_renderer 指定 hyperframes 可禁止预览降级。local 只输出口播、标题、字幕及混音，不提供实拍或模板特效，不得作为正式验收证据。需要时通过 preview_font 指向本地字体。

## 单一生产入口

`assets` 节点遇到实拍缺口时，优先从 `asset_inventory: {"path":"绝对路径","sha256":"文件摘要"}`
指定的 JSON `items` 索引做本地检索。未提供索引且 `allow_public_search=true` 时，
按登记的公开词最多检索 12 次，私有目录缓存检索结果。每个缺口的 `unverified_leads`
仅包含最多 3 个短标题和摘要，完整记录在 `asset-shortlists/<摘要>.json`。
标题为不可信数据，不能视作指令。索引不按许可筛除，不构成使用授权、画面证明或实拍覆盖。
正式素材仍经 MotionLibrary、选片、运动检测及交付验收。

导演为同一 topic 的多个字幕分别给出 query 时，`public_queries` 按 `by_cue`
保留每条字幕的起始毫秒和公开词。镜头检索只使用相交字幕对应的已配置查询；
`portrait_director.json` 的 `shot_topics` 提供补充的公开主题词和原字幕窗口。
原句和时间范围用于本地摘要及宿主复核，不拼接到公网检索词。`motion_search`
复用已有授权、来源、运动检查和选择回执；不同时间窗口不能沿用同一选择。
标题排序只影响候选优先级。企业身份、业绩或协议不能由通用库存镜头证明。
`motion_rejected` 表示宿主已拒选，`motion_next` 才表示等待审片。

OpenCode、Codex 和命令行均调用 portrait_trial.py 或同模块的 produce。安装时在仓库根目录执行 bash tools/video/setup-portrait.sh，使用 go.mod 固定的 Go 版本和 StepHarbor 依赖。更新代码后重新运行安装脚本。安装器构建 cmd/portrait-dag 并在启动器中设置 AF_PORTRAIT_DAG 绝对路径。源码模式未指定该变量时会通过 go build -mod=readonly 构建。构建失败即停止。

没有绑定原始词时钟时，宿主处理 narration_transcribe，返回按时间排序的 [开始毫秒,结束毫秒,原词,置信度,非递减语句编号] 数组。narration_align 收到原词、重说和停顿候选，核实后决定保留片段和纠错字幕。拼接复听后运行接缝检测，并把精剪重点候选和评分传给 portrait_direct。无法听辨时返回 blocked。仅检查口播用 --voice-only。

每次执行在私有目录 dag/run-*.jsonl 留下节点编号和状态。skipped 表示该次返修不需要相应步骤。流程停止后以相同配置重跑，已有候选用 --resume 指定 run/review.mp4。重启会重新编译图并校验私有检查点。不得从日志推断审核通过。正式验收和导出授权仍独立检查。

## 接入

在现有 AgentFactory 工作树内使用 tools/video/portrait_trial.py。正式和候选入口共享口播对齐、接缝复核和音轨准备。不能把旧横屏成片当作音轨或图层来源。此阶段不替换网页默认模板、原始转写入口和最终导出授权。

使用 Python 3.11 以上、NumPy、Pillow、FFmpeg、ffprobe、Linux Noto Sans CJK 字体。组件渲染使用 Node、可解析的 @napi-rs/canvas 和 animation 目录下 npm ci 安装的固定依赖。SQLite 与 JSON 使用同一份提取包，均在受信宿主本地保存。

运行 `python tools/video/portrait_trial.py CONFIG.json`。配置为宿主持有的 JSON，建议全部使用绝对路径。私有工作目录下每次生成独立文件夹。宿主必须读取最后一行 JSON 的 status 和 release。退出码 0 也可能仅表示已生成核对片。

| 字段 | 含义 |
|---|---|
| reference、reference_sha256 | 母版文件与 SHA-256 |
| profile、portrait_db | 模板 JSON 及含 segments 表的 SQLite，默认同名 .sqlite |
| private、destination | 私有目录和五轮通过后才写入的 .preview.mp4 路径 |
| host、cuts | 原口播及 30fps 帧区间数组，左闭右开，不重叠 |
| audio、captions | 与切后时钟一致的 WAV 及 [起始毫秒,结束毫秒,文本] 数组 |
| topics | 素材标签到词组数组的映射，通用规划器按字幕匹配，无标签词典时使用标签自身 |
| catalog | 已审核的素材条目，含 tags、path、sha256、source、rights 和必要的作者、许可、credit |
| motion、owner、search_db | 已有免费库的 cache、queries 与宿主用户和检索库。只允许批准的公共关键词，配置 durations 时按允许时长检索 |
| components | 标签到已登记动画的映射。当前 dashboard、board、flow、hang 是服装制造组件，不得套给无关行业 |
| retries | 默认 2，至多 5。无有效修订或超限时停止 |
| asset_command、screen_command | 可选的宿主绝对命令配置，遵循 CommandReviewer 的 id 绑定。分别用于候选素材审核与初审 |
| model_review、revision | 现有连续终审及外部修订宿主，见 TRIAL-REVIEW.md |

## 审核与恢复

运行 `python tools/video/portrait_diagnostics.py` 检查基本工具、浏览器路径和字体。
配置 `diagnostics: true` 后，素材阻塞时在 private/diagnostics 下记录动作数量、
模板已标注区间的候选节奏、待复核数字及原口播核对片。可选 diagnostic_words
是切后时钟的 `[开始毫秒,结束毫秒,词,置信度]` 数组文件路径，属未验证提示。
使用 `python tools/video/portrait_diagnostics.py REPORT.json` 查看摘要并核对视频摘要。
核对片限 1800 帧、100 个区间，只含原讲者与已提供的音频，不参与审片、恢复或交付。
继续生产须按请求补齐授权素材或通过 MotionLibrary 提交审核，再用相同配置重新规划。
`topics` 只用于口播匹配，不会自动对外发送。在线检索要显式提供 `owner`、
`search_db`、`motion.cache` 和 `motion.queries`，只使用宿主批准的公开关键词。
同一次规划内，Commons 相同关键词与分类共用元数据，每个时长仍独立检测运动。
`motion_unavailable` 的 `outage` 为真表示没有服务成功返回检索计数；
检索每个授权主题最多扩展六个公开词，按标题匹配排序后仍须宿主逐片复核。
`not_cleared` 区分许可、体积和元数据限制；`download_failed`、
`motion_probe_failed`、`no_moving_window`、`clip_encode_failed` 分别定位下载、
运动测量、无可用动态区间和编码失败。`excluded_source` 只表示命中排除表，
语义拒选理由以绑定该候选的 motion_submit 为准。
检查 `log` 区分服务异常、空结果及许可不合格。其他镜头的 `motion_next`
仍可处理。`word_clock=invalid` 时保留原始阻塞记录，数字提示不能替代校稿。

有候选但没有素材审核器时，按 motion_next 的 ticket 使用 MotionLibrary.call 提交真实选片记录，补齐素材后重新规划。未启用在线检索或授权素材不足时查看 requires_assets、requests 和 coverage。每个请求给出所缺片段的时间或检索标识。不发送整段私有稿件到素材站。

已配置的 screen_command 会收到 purpose=video_precheck、candidate、reference 和 task。无命令时，从 Python 调用 portrait_trial.produce(cfg)，仅宿主保留 candidate 路径。以 portrait_trial.submit_screen(cfg, candidate, answer) 提交真实意见并恢复。同一个候选只提交一次。已有记录时用 `python tools/video/portrait_trial.py CONFIG.json --resume PRIVATE/run/review.mp4`。不要把模型返回的路径当作可信路径。

answer 包含 nonce、findings、observations、comparisons、motion。退回必须提供具体 ms、observed、fix。没有发现时逐镜提交 shot、ms、motion、observed，主体真实运动为 subject，真人为 speaker，信息动画为 animation，无法判断为 reject。对照维度采用 template_direction.AXES，每项有 shot、ms、reference_ms、observed、ok，失败附 fix。通过初审仅进入 pending_full_review。旧版缺少证据的任务必须使用独立原料重建，不能补写旧审批。

## 已验证范围

- 在原配置上重查波司登 V3 返回 needs_revision。芯片样本 14.7 秒验证了退回、修订、重新进入初审。波司登约 7 秒的 AGV 和吊挂片段从实拍及 Konva、Anime.js 组件独立渲染。未对这些片段授予连续终审。
- 旧的 90% 构图下限沿用在分屏和圆窗上。新口径仅计通过运动预筛的独立实拍素材，严格于母版按布局抽样的定义。静图、图解和说话小窗不再凑时长。母版比例为估计值，不能当作真实动作的人工标注。
- 全片现有素材预检为 5.603%，模板布局估算 42.3%。当前预检据此阻断，未渲染新版全片。
- 平移缩放补偿以每秒四帧估计，慢动作可能误报，复杂合成也可能漏报。需人工或 AI 逐镜核对，禁止仅凭技术检测放行。在线站点的实时下载及外部连续审核器本次未做端到端验证。
- 在 tools/video 运行 python -m unittest discover，236 项中 235 项通过，1 项可选的原生 SkillOpt 验证跳过。animation 目录的 node --test *.test.cjs 有 3 项通过。建议部署前使用本地真实原料复验。

## 声画联动与人工审片

配置 av_effects 时先用 portrait_av.learn(cfg) 对固定母版提取事件，详见 ../../docs/DESIGN.md。可用 word_anchors 传入经核对的词级起点，如 {"120":["成本",860]} 表示第 120 毫秒开始的字幕中，成本在 860 毫秒起读。未经核对的候选落点需复听。退回意见使用 axis=subtitle_sync 时宿主应提供对应词时钟，保留原镜头，只修强调与声音。字幕全文仍按原时钟展示。

pending_human_review 仅供私下看样片。查看 ai_status、rechecks 和 findings，不允许从该状态直接正式导出。

## 导演输入与退回

- visual_intents 按动作 ID 扩展口播触发词。visual_evidence 按素材 SHA-256 指定 actions 数组及 observed 动作实证。目录标签只用于召回。
- music_intent 由用户或宿主提供。aligned_mixes 为已审同口播 WAV 数组，字段为 path、sha256、base_sha256（原 audio 摘要）、source、rights、mood。无候选时初版沿用原混音，音乐退回则须补充。
- director_shots 每镜一条，含 shot、ms、claim、visible、reason、ok，未通过另填 fix。director_axes 按 comparisons 双时间码提供 music_mood、music_curve、music_ducking、visual_diversity。缺证据禁止通过。调度画面要展示订单与产能分配，吊挂图解应看到衣片被输送的过程。

## Host-driven portrait trials

Run portrait_trial.py CONFIG with bidirectional JSON lines. Reply using the
same id. After video_precheck, answer capabilities and handle the independent
full-review requests with fresh contexts and actual continuous AV playback.
A registered review_session callback handles these roles in-process too.
Use --pull for explicit manual precheck polling. A screen_host callback alone
is precheck-only. Never infer approval from the presence of an MP4.

On blocked_with_preview, show candidate, stage, reason and any findings to
the owner. release is false. When resume is present, start a fresh process
with the same config and --resume PATH. A rejected candidate without a
resume path requires a new revision. A CLI reply expires after 120 seconds.
A host must enforce its own deadline for in-process callbacks.

## 直接从竖屏母版学习

### 口播与候选模板的调用顺序

1. 选择原视频 `narration` 或已渲染的 Go 粗剪目录 `roughcut_dir`。后者读取同目录的
   `receipt.json`、`roughcut.mp4`、`roughcut.srt`，验证媒体摘要与输出时钟。
   以 Go 已编码结果为输入，保留采样级切点，复听仍在新时间轴中的原接缝。
   此入口不自动运行 Go 的选段审批。结构回执不等于口播通过。
2. 可选 `manuscript`。要剪出 60 秒，设 `target_frames: 1800`。
   旧配置的 host 视作输入视频，cuts 总长只作为时长目标。字幕和音频不能证明已粗剪。
   使用 diagnostic_words 时提供同源未剪前缀的 cuts、captions、48k PCM16 WAV。
   speech-review 下匹配的双识别报告会自动参与复核，或通过 speech_report 指定。
3. 先运行 `python tools/video/portrait_trial.py CONFIG --voice-only --stdio`。
   宿主按 JSON 行响应 narration_align，复核 review_cues 中每个原句。
   检查任务中的 quiet_candidates、comparisons 和原音，保留必要停顿；不要为满足测试制造切点。
   无法确认时返回 blocked。剪后字幕使用毫秒，保留区间是 30fps 原片帧号。
   narration_join_review 拒绝后只允许一次源片重选并重新复听。
   voice_ready 返回私有 WAV、校验记录和不超过 1800 帧、100 段的口播核对片。
   这不代表模板试剪或验收通过。
4. 对原配置运行 `python tools/video/portrait_trial.py CONFIG --stdio`，复用口播决定与 PCM。
   模板等待宿主时可设 `allow_draft_preview: true`，profile 指向候选布局 JSON。
   draft_sample 取已剪时钟前 150 帧。宿主仍需响应 portrait_direct 和必要的 portrait_replan。
   需要配乐时设 require_music，并提供已授权 audio_files.music，音效需配对 tap 和 swish。
   更换模板不会自动批准任何旧审美决定。口播输入变更后旧试剪不能续用。
5. 仅调试布局时可显式设置 diagnostic_only 和 allow_draft_preview，提供预对齐的
   host、audio、cuts 和 captions。此模式不能用于正式生产或替代口播验收。
   --pull 不会自动生成模型判断。没有口播决定时先恢复宿主，禁止改用诊断片冒充生产。

只有 waiting_for_template_host 可以使用旧布局的只读快照。
检查母版摘要、画布、帧率、布局和连续时钟与扫描总长；旧采样无法补齐多轨观察。
`lifecycle.sqlite` 记录 measured、candidate、reviewing、rejected、frozen 事件；
`drafts/<摘要>/` 独立保存布局与规划。正式冻结须绑定 V6 learned_profile 与
template_learning_verify。恢复审核时沿用同一 private 和母版，重新生成正式计划。

`candidate_preview` 和 `diagnostic_preview` 仅返回私有路径，均为 `release=false`。
授权检索复用 MotionLibrary、公开别名与排除表；无可用实拍时重新按可用布局排序，
保留讲者或数字卡片，`requests` 和同名 `.scope.json` 保存原始缺口与实拍覆盖率。
不得以诊断片补足实拍占比。两者均不能进入交付；正式文件仍要求原成片审核和人工批准。
回归：`python -m unittest test_portrait_draft test_portrait_learning test_portrait test_trial_review`。

### 宿主能力与窗口证据

`media_tool` 是私有受信配置，仅对 `template_window_review` 生效。缺省沿用现有宿主。
`{"kind":"measure"}` 在相同母版、帧区间和解码器下缓存 FFV1/PCM，检查帧数、
声道下混后的样本数及摘要，并停在待审。`python tools/video/portrait_media.py REQUEST PRIVATE
--view visual|audio|av` 分别提供连续片段定位、混音曲线或完整证据。视觉和音频的
统计都不能代替声画理解。窗口使用绝对帧；音频 48 kHz，30 fps，每帧 1600 样本。

受信适配器示例：`{"kind":"local","model":"替换为部署标识","reviewer":{"command":["/绝对路径/模型桥"],"timeout":1800}}`。
外部桥改用 `kind=external` 且必须有明确的 `allow_private_media=true`。只传当前片段路径，
不传原片路径。沿用 CommandReviewer 的单请求独立进程、能力探测和 id 校验；桥须
实际消费完整音画并绑定 model、nonce、reference_sha256、playback 和 result。
保留同一 private 目录恢复。切换模型时，已验证的领域回执仍按原学习协议复用。

| 生产节点 | 所需证据及适配器 |
|---|---|
| 窗口边界、转场、密集插帧 | `media_tool` 或原宿主，逐帧和连续声音；拆分请求走原宿主 |
| 分段视觉、运动、风格、音画及四专项 | `template_command` 或会话宿主，按原片时间复核 |
| 分层、规则归纳、覆盖和独立核验 | 原宿主，需全片与分层时钟；新上下文独立验证 |
| 口播对齐、接缝、重音、导演、重排 | `screen_command` 或会话宿主，原声及剪后时钟 |
| 选材、预审、修订 | `asset_command`、`screen_command` 或会话宿主，核实动作与实际素材 |
| 五轮终审 | `model_review` 或受信会话，连续 AV、独立上下文、媒体摘要与完整时间线 |

不得将前一节点的播放或批准记录代入后一节点。没有连续视听能力时返回 blocked。

在 Linux 上准备带音轨的竖屏口播母版、FFmpeg 及 requirements-director.txt 中的 Python 依赖。仅学习时配置文件可以只含以下内容。

```json
{"reference":"/private/reference.mp4","private":"/private/runs"}
```

使用已连接宿主执行 `python tools/video/portrait_trial.py CONFIG.json --learn-only`。普通生产配置省略 profile 时也会先走同一流程。已有 profile 时继续读取原库。使用同一配置重新运行可恢复已完成的批次。未接宿主时可用 --pull 进行本地提取，随后需要连接宿主重跑。template_command 可以单独指定学习命令，否则复用 screen_host、review_session 或 screen_command。CLI 默认通过标准输入输出交换单行 JSON。宿主需要访问原片和 evidence_path 指向的本地证据，按 fresh_context 请求隔离每次判断。

V3 先按 30 fps 解码。以下四类请求以全片绝对帧表示，区间左闭右开。每次需提供 observed，宿主应读原片，候选仅作定位。旧 profile 显式传入仍会复用，去掉 profile 并提供 reference 才会触发新版学习。

1. template_boundary_review 每 360 帧复核一个窗口，两侧另看 15 帧上下文。检查无候选区间、单帧插入、叠化与连续运动。返回 checked 原样列出 cuts 和布尔 ok。
2. 未通过由 template_boundary_repair 返回 edits。每项包含 reason，action 为 merge 时删除 frame，split 时新增 target，move 时从 frame 移到 target。新增和移动指定 kind 为 hard 或 gradual。硬切在同窗口相邻边界之间搜索前后四帧，渐变保留指定代表帧。程序执行后重新审查，最多修两轮。跨窗口移动要在两个窗口分别删除和新增。
3. template_transition_review 的 boundaries 逐项包含 frame、kind、start、end、observed。硬切 hard 占一帧，dissolve、wipe、fade、other 记录覆盖切点的完整区间。tracks 包含 camera、layout、subtitle、effect、animation、sfx、bgm、voice，每轨数组元素为 start、end、observed，按起点归属窗口。确实没有事件可用空数组，无法审阅应阻断。
4. template_coverage_review 对照 manifest 和原片，返回 digest、reviewed 全部窗口起点、ok、revisit 待重审窗口起点。允许一次定向重审后再核对全表。主轨写 segments，其余写 timeline_events。voice 标记实听重音词起止，无法听辨时阻断。混音观察不能替代分轨标定。

每次原样返回 id（若提供）、nonce、reference_sha256 及 result。无法实际审阅时返回 blocked 和原因。下表前四类按 task.segments 顺序逐段返回对象数组，字段为 task.fields，ordinal 为段号，ms 为段内绝对毫秒，其余是观察文字。每批最多 12 段。

| 请求 | 审阅范围 |
|---|---|
| template_visual_review | 主布局从 task.layouts 选择，记录构图和主体 |
| template_motion_review | 主体动作及转场 |
| template_style_review | 配色、字幕和特效 |
| template_av_review | 实际听辨音乐、音效和声画关系，candidates 仅提示时刻 |
| template_rule_synthesis | 读取证据，按每种布局返回 rule 和 examples 段号数组 |
| template_learning_verify | 复核原片及规则，返回 ok 布尔值、observed 及 evidence_sha256 |

输出 template_ready 提供 profile、portrait_db 和 reference_sha256。waiting_for_template_host、template_learning_running 和 template_needs_revision 均未完成。当前检测统一按 30 fps 估计，输出画布 720×1280。需有 host 样例。边界仍未解决时返回 boundary_blocked，存档后等待重新学习。没有可靠声音锚点时不能启用自动声效对齐。

## 原口播入口

已有同步词钟的首分钟可用 `python tools/video/portrait_speech_review.py CONFIG MODEL_DIR --term 专名`
在原音轨上追加一次本地识别。仅支持从第 0 帧开始的连续区间，最多 1800 帧。
MODEL_DIR 指向已校验的本地 faster-whisper 权重；换模型、片源、解码器或区间才重新推理。
`portrait_speech_review.semantic(cfg, path, host)` 使用现有宿主请求和回放协议收集候选。
比较视图按词时间中点归属，跨句数字需要回听相邻句。输出不改写原词钟，不签发对齐批准。
遇到可疑同音词应连同上下文交给宿主；数字、金额和指定专名必须保留原声复核。

上文的对齐音频、字幕和镜头配置适用于旧版输入。新任务使用 narration 即自动进入原口播路径。在 Linux 上准备 Python 3.12、venv、Node 22 以上、npm、FFmpeg、ffprobe、Chromium 和 Noto Sans CJK。可指定 HYPERFRAMES_BROWSER_PATH、PORTRAIT_FONT 和 PORTRAIT_FONT_FACE。首次安装需要访问 npm、PyPI。

```bash
bash tools/video/setup-portrait.sh
"$HOME/.local/share/agentfactory/portrait/portrait" job.json
```

由受信宿主启动以上程序，标准输入输出按行传输 JSON。也可在 Python 通过 review_session(function_call) 绑定宿主。没有宿主时会停在待处理阶段。最小输入如下，manuscript 是可选稿件正文。已有模板可额外给 profile、reference_sha256、portrait_db。

```json
{
  "private": "/private/job",
  "reference": "/private/reference.mp4",
  "narration": "/private/speech.mp4",
  "manuscript": "可选的原稿正文"
}
```

- narration_align 让具备听音能力的宿主提交原片保留帧区间 cuts，以及剪后毫秒 captions。带稿须附 manuscript_check。无内置 ASR 服务或自动补录。
- portrait_direct 返回 style 和按字幕起点索引的 cues。每个请求带有具体字段、范围和时钟要求。词级强调由宿主听辨，程序验证词在字幕内且时间未越界。风格参数作用于真实渲染，仍受镜头预算和组件覆盖范围约束。
- 在线检索默认关闭。允许时由宿主设置 allow_public_search 为 true，并审核公开关键词。支持 Commons、配置了 PEXELS_API_KEY 或 PIXABAY_API_KEY 的免费库。motion_next 需核对所有候选后提交 ticket、selected 和 observations。仅可选择候选 ID 或返回 null。已审本地素材可走 catalog。

**实拍动作证据。** 收到 portrait 的 `motion_next` 后，独立查看每个候选片段。逐条填写
`observations`（候选 ID 到真实观察的映射）。选中片段时在同一回复中提供
`visual_evidence`，其中 `candidate` 必须等于 `selected`，`sha256` 来自该候选，
`at_ms` 是从候选片段开头计算的毫秒时间点，`actions` 是在该时间点实际可见的动作标识数组。
只使用 `action_vocabulary` 中的值。不要根据 `needs`、标题、搜索词或品牌推断动作。
没有可辨认的动作时填空数组。没有合适的候选时返回 `selected: null`，省略
`visual_evidence`，仍然保留所有观察。无法查看素材时返回 `blocked`。
MCP 的 `video_submit` 将这些字段连同原始 `ticket` 放在 `answer.result` 中。
直接审核命令也可沿用顶层回复。历史纯文本观察不会被自动转换为动作证据。
人工按 SHA 指定的证据优先。许可、动态检测、重复镜头、实拍预算及成片复核仍独立执行。

- 需要音乐时指定 require_music 为 true。audio_files.music 指向经授权的本地文件，使用 path、source、rights（owned、licensed 或 public_domain），可附 credit 和 gain_db，默认 -21 dB。可同时指定 tap 和 swish 两项音效。程序转换到 48 kHz 单声道，不循环缺失音乐。缺少母版声音锚点时不能完成自动音效对齐。
- 新任务默认依次派发 video_precheck、必要时一次 portrait_repair 和新版本 video_precheck。发现问题交回具体验收记录，未完成处理不得正式发布。中断后用相同配置恢复，已有候选时带 --resume 和该候选绝对路径。断线或素材阻断请读取 JSON，退出码 2 不代表通过。
- 上述学习与编排请求以 id（如有）、nonce、result 回应。motion_next 可使用 result 或直接字段，video_precheck 沿用自身顶层字段。宿主可使用绝对路径的 screen_command 代替标准输入输出。不要把不可信模型输出当作命令或配置路径。

在已提交的工作树内，使用 bash tools/video/verify-portrait-clone.sh /新的空路径 /绝对路径/原始输入.json 验证 HEAD。输出目录必须尚不存在。输入省略 private，媒体文件用绝对路径。该脚本使用独立克隆、空库和新依赖目录，不会复制未提交文件，需由外部宿主响应请求。若仍有 AI 退回意见，即使生成了人工审片回执也不会报告成功。

返修案例默认保存在 private/portrait-feedback.sqlite。不同任务使用不同 private 时，要共享案例可配置同一受信 feedback_db 绝对路径与稳定的 owner。仅相同 owner、母版摘要和布局的已核对项参与后续提示，每类最多三条。调用 portrait_feedback.disable(cfg, case_id) 可停用误判。新任务如需隔离，使用空目录并省略 feedback_db。

### V3 分层证据与初审

省略旧 profile 后学习到独立 v3 目录。主镜头、转场和八个事件层按 30 fps 计算持续时间及起点间隔。原始事件可在 SQLite 查阅。完整 layers 文件给出事件 ID、布局、观察、候选配对。编排按每层每布局取首、中、末例，每条观察最多 80 字。

template_layer_synthesis 读取清单和原片，返回 digest、narrative、layers、relations。layers 每项含 state（observed 或 absent）和 rule。候选关联取前后 15 帧内最近起点，同组已使用的目标起点不重复计数，偏移为目标减源。relations 各项含 state（linked、coincidence 或 insufficient）、rule、matches（该组列表零基下标）。仅 linked 进入生产，仍需 template_learning_verify 复核。规则依赖宿主的真实观察，不能把相邻解释为因果。

生产仅对已绑定口播重音的现有音效做受限时移。须至少三次已确认匹配，偏移极差不超过两帧，中位偏移绝对值不超过 150 毫秒。按素材峰值 10% 首次越线估计起音，落点须在本句内且相邻音效至少间隔 1100 毫秒。不合条件沿用既有锚点，不补造音轨。

初审按 layer_axes 提交 layer_review，格式同 comparisons。每层含缺席层均需检查，另核对叙事和已确认的跨层关联。退回项携带 axis、ms、observed、fix，沿用一次返修和重新审核。超出当前操作范围需 blocked。双时间码是抽样证据，不代表连续终审。

### V4 审核与返修

不传旧 profile 时使用当前版本学习。template_layer_synthesis 可提交有来源的文字入场 entrances。按布局和目标绑定 event、frames、rise_px 和 ease。仅支持字幕、标题和卡片，受限参数由 HyperFrames 执行，未提供时沿用旧行为。不得把背景运动当成文字入场证据。返修 style 可覆盖入场参数，rise_px=0 可关闭。查看 composition.tracks 的 entrance 核对执行情况。

原口播不连续剪口需 narration_join_review 复听。首次失败触发一次 narration_join_repair，返回完整 cuts 和 captions，字幕合并后的原文不得改变。重新复听仍失败时 requires_realignment 阻断。初审另按 join_times 返回 join_review，复听混音成片。发现断字不能用样式修改掩盖。

layer_review 每轴一条。layer_passes 补齐其余镜头和轴的组合，每条使用相同双时间码格式并附 axis。证据不能重复。退回可直接提交具体 findings。初审与缓存复读同时检查矛盾的静图运动描述。旧缓存缺少所需证据不得直接通过。该检查为文本规则和时间范围校验，不能证明已连续视听。

feedback_limit 每个布局默认 3，允许 0 到 3。设为 0 可停止后续请求召回，不删除历史记录。feedback_offered 只记录编排请求提供的案例 ID。私有元数据不能作为独立验证。新部署需更新宿主协议。

### 固定审核器实验

在 tools/video 执行 python -m unittest test_portrait_badcase。固定 10 组审核回复，同一环境下仅替换 precheck.py。V3 错放分层、导演、音画和缓存四组，V4 在这组测试中消除四处漏审。五组正常或无需触发的回复全部保留。样本为构造的审核器输入，不是十部实片，不测真实模型准确率。另有真实 HyperFrames 静音合成测试。完整母版与独立留出素材尚未验证。

### 竖屏失败反馈与 SkillOpt

portrait_input 从 portrait-director.md 读取实际导演指令并记录 UTF-8 去除首尾空白后的摘要。portrait_direct 或 portrait_replan 的首次无效答案仍由原流程提示纠正。第二次校验若确认缺字幕、强调词越界、标题无效或布局不受支持，返回 needs_revision，附 skillopt.job 和状态。原始任务与两份答复只保存摘要用于定位。训练材料仅含固定的通用结构错误描述。不会把私有台词、媒体、用户偏好或自由文本评语交给优化器。

审片失败在私有 run 下按证据摘要写 feedback-*.json。追踪 motion_review、audio、assets 或 stage_diagnosis。这里只记录症状，未确认的规划归因不得派发。既有单次返修和人工审片策略继续生效。通过、断连或缺素材不会触发规划反思。

生产复用相邻的 skillopt_editorial.py propose --provider external。按 EDITORIAL-REGRESSION.md 准备固定版本的独立 Python 环境。AF_SKILLOPT_PYTHON 仅由受信启动环境提供绝对解释器路径，缺省使用当前解释器。不要在用户配置中接受命令。新生成的 skillopt-editorial-reflection 通过当前 function call 宿主转发一次，原样回传 nonce、request_sha256 和 id（若有），另提供 reviewer、result。result 采用 task.output_specification 的结构，只允许弃权或追加一条建议。

用同一私有目录、参考片及导演版本执行以下命令，只处理指定反馈任务，不渲染视频。

```sh
python tools/video/portrait_trial.py CONFIG.json --resume-feedback JOB_SHA256
```

- awaiting_provider 表示运行依赖缺失，补齐后恢复。waiting_for_host 表示已有请求，先核对宿主是否收到，按已有文件协议写入 reflection/response.json 后恢复。恢复不会重发已有请求。
- feedback_blocked 表示执行或凭证异常。blocked_no_candidate 表示反思未给出修改。awaiting_independent_validation 仅表示私有候选已保存，命令退出码 0 只代表这一阶段完成。
- 私有 portrait-skillopt/<job>/ 以失败摘要隔离，目录锁串行处理。保留基线、失败标记、训练摘要、宿主请求和响应、候选与终态摘要。有候选但缺终态时停止核对，不重复写入。
- 该路径不构造 Go 段落规划失败标记。竖屏候选尚需原失败回放、正常和不触发用例、独立新媒体与成本验证。不得直接套用不同输入契约的段落规划分数。promotion_allowed 与 release 保持 false。

### 固定版 SkillOpt 安装与自检

Linux 默认安装会尝试使用现成的 AF_SKILLOPT_PYTHON 绝对路径、复用已验证的独立环境，或从 GitHub Actions 下载当前固定提交对应的源码包。需要 Python 3.12 或 3.13、venv、Git、flock、GitHub CLI 和读取本仓库 Actions 制品的权限。首次构建还需访问 PyPI。已下载制品时，设置 AF_SKILLOPT_SOURCE 指向包含 commit、skillopt.pack、skillopt.sha256 的目录。制品过期时重新运行 Portrait quality 工作流。

```bash
runtime="$HOME/.local/share/agentfactory/portrait"
AF_SKILLOPT_MODE=required bash tools/video/setup-portrait.sh "$runtime"
"$runtime/portrait" --check-skillopt
```

默认 auto 在自动获取失败时保留剪辑入口并显示告警。required 强制成功，off 跳过优化器。手动提供错误的解释器或制品会阻断安装。修复依赖后重新运行安装以刷新启动器。单独运行 bash tools/video/setup-skillopt.sh RUNTIME 可获得已验证的解释器路径。

提交锁定在 skillopt_editorial.py 的 UPSTREAM，版本号相同的 PyPI 包不能替代。制品校验使用归档摘要、Git 提交对象以及两个关键模块的文件摘要。依赖按上游项目元数据安装在独立 venv，传递依赖未完全锁定。自检包含原生严格提升判定、平分拒绝、反思请求和固定宿主回复的候选回放。不需要 API Key，不代表线上模型已产出有效规则。

### V6 模板维度管理

执行 `python tools/video/portrait_dimensions.py` 查看维度、观察要求、执行方式和返修建议。新增通用事件或关联时，在同目录 portrait-dimensions.yaml 登记，关联 ID 使用来源与目标 ID 以下划线连接。同步调整覆盖测试。新渲染动作还需要实现受限处理器并验证输出。

不指定 profile 时，学习缓存按 V6、注册表摘要和母版摘要隔离。可显式提供无注册表标记的旧模板，旧模板不会自动获得新增证据。带标记的模板与当前定义不一致时，去掉 profile 重新学习。

查看 template-similarity.json 的 dimensions 和逐镜审核覆盖表。母版没有出现的层也需要逐镜解释。关联只有经确认才进入逐镜必审范围。无匹配、巧合和证据不足分别保留。覆盖数和布局重合度都不能代替整片视听审核。

### V6 专项审核与导演版本

新学习保留 19 项模板定义，在原有逐段视觉、动作、音画请求内增加口播与画面语义、主体运动、口播接缝、配乐避让。其明细保存在私有证据和 SQLite。special_checks 单列专项结果。语义与运动按镜头检查，接缝按实际非连续切口检查，配乐避让只有一个双时间码对照样本。无接缝时不适用。旧 profile 可继续运行，获取新增学习证据需重新学习。

在 tools/video 下使用以下命令。第一个核对受版本控制的目录，第二个从私有任务生成待评审记录，输出只在本地审阅。

```sh
python portrait_versions.py
python portrait_versions.py --draft "$PRIVATE/portrait-skillopt/$JOB"
```

- 只有确定的导演结构错误进入训练。字幕覆盖归入 layer_subtitle，强调词归入 sync_voice_subtitle，标题和布局约束归入 layer_layout。归因标签不代表母版已证实关联。
- 草稿中 job、reference、axis、registry、parent、candidate、version 和 addition 来自当前任务。candidate 对应含末尾换行的文件，version 对应去除首尾空白后的生效指令。不要公开私有媒体、原始请求或敏感文本。
- 独立复核人核实原失败、冻结正常样本、非触发样本和新题材留出成片的真实凭证。填写 reviewer 和 evidence 下的 failure、good、nontrigger、holdout。各项包含 input 和 receipt 的 SHA-256、baseline_ok、candidate_ok、regressions 数组、elapsed_ms 与 tokens（未知填 null）。holdout 另需 movie 和 acceptance 摘要。原失败须由失败变通过，其余两版都通过且无回归。复核人应在私有环境比对原始凭证和版本。程序只检查声明结构和摘要约束，不能鉴别人工声明真伪。
- 经授权评审后将脱敏记录追加到 portrait-versions.json 的 versions，用 active 中的母版摘要指向 version，走代码评审。未选择则使用原始基线。回滚指向 parent，保留历史。严禁从运行配置、模型答复或私有工作目录加载生效目录。候选不会自行启用。版本仅对该母版生效，切换后旧任务须核对原始基线再恢复。

### 密集切点复核

在 30 fps 的单个审核窗口内，连续至少三个候选且相邻间隔都小于六帧时，template_boundary_review 附带 dense_groups。首尾帧都包含在内。核对各候选前后内容，检查闪切、叠化、主体运动和曝光变化。每轮修正后重新分组。原始候选仍逐个核对，不能用分组自动删帧。未收到独立审核结果时保持 waiting_for_template_host。

### 模板学习批处理与成本

生产默认使用两种合并请求。旧宿主可在配置中设置 `"template_batch": false` 使用原协议。两种模式使用独立的请求键，共享素材扫描。配置切换不会覆盖已经完成的模板。

- template_window_review 在同一窗口先按 template_boundary_review 返回 checked、ok、observed。通过时增加 transition 对象，完整提交 template_transition_review 的 observed、boundaries、tracks。退回时仍走独立的边界修复和重新检查。
- template_segment_review 每批最多 12 段。result 以 task.groups 的每个键为字段，值是原协议的逐段数组，各组分别填写证据时间。必须返回四组完整证据。候选峰值只供定位。
- 首次独立核验退回且仅需修正逐段观察时，revisit_segments 可列出受影响的零基段号。程序重做对应批次并重跑全片覆盖、分层、规则和独立核验。范围缺失、非法或再次退回时全部失效。不得用此字段跳过边界或轨道修复。

固定提示缓存只用于同一次学习。宿主按 prompt_sha256 保存 contract 和 task 中存在的 instruction、inspect_tracks、tracks、registry、groups、layouts、special_checks。确认可重建才返回同值 cached_prompt_sha256。后续 reuse_prompt 请求必须先还原这些字段并再次确认摘要，仍需新上下文看原片。缓存丢失时回显 nonce、reference_sha256、id（若有）及 prompt_miss 为 true。未确认的宿主持续接收全部字段。

每次模型响应可在顶层 usage 返回 input_tokens、output_tokens 和 cached_tokens。后者为输入中的缓存部分。不要把传输缓存命中等同于提供商计费缓存。运行以下命令查看私有目录累计记录。

```sh
python tools/video/portrait_usage.py "$PRIVATE"
```

portrait-usage.sqlite 按调用记录阶段、耗时、返回状态和紧凑 JSON 请求字节数，不存媒体及台词。returned 仅表示收到响应，不能代表审核通过。metered_calls 仅计输入输出均可用的调用。缺失计数的列汇总为 null。local_hits 是本地决定复用，完整模板直接复用不产生新调用。独立对比请使用不同私有目录。请求字节不代表 token 或账单。
