# 竖屏试剪与返工

## 接入

在现有 AgentFactory 工作树内使用 tools/video/portrait_trial.py。当前入口接在口播对齐之后。宿主提供已对齐的字幕与独立混音，不能把旧横屏成片当作音轨或图层来源。此阶段不替换网页默认模板、原始转写入口和最终导出授权。

使用 Python 3.11 以上、NumPy、Pillow、FFmpeg、ffprobe、Linux Noto Sans CJK 字体。组件渲染使用 Node、可解析的 @napi-rs/canvas 和 animation 目录下 npm ci 安装的固定依赖。SQLite 与 JSON 使用同一份提取包，均在受信宿主本地保存。

运行 `python tools/video/portrait_trial.py CONFIG.json`。配置为宿主持有的 JSON，建议全部使用绝对路径。私有工作目录下每次生成独立文件夹。只有 reviewed_trial 返回零，其他结果由宿主读取 JSON 或捕获异常，禁止视为通过。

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
