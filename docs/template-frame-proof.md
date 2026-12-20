# 模板生产中的独立成片验收

规则“存在”与观众“看见”不是同一件事。模板学习库冻结描述；制作方据此生成新片；独立验收只看预锁定规范、独立见证图和**实际解码的影片**。本规范是可判定技术条件的下界，不是审美或留存率证明。

## 先定预期

参见 `testdata/frame-behavior/contract.yaml` 以及同目录的事先写好的 PNG。夹具里的色块是**机器技术测试**，不是示范成片，也不是兔子模板应使用的构图。

| 外部行为 | 正例与单一反例 |
|---|---|
| 标题 0..9 帧存在，10 帧起退出 | 只让标题常驻：仅 `title_clears` 失败 |
| 信息窗口中至少连续 24 帧可读 | 只保留 2 帧：仅 `data_readable` 失败 |
| 两终态及中间连续 10 次画面变化 | 冻结，或用硬切假扮动画：仅 `state_animates` 失败 |
| 正常输入 | 四项全过；缺规范、替换规则来源或替换影片散列不能获得发布许可 |

此处“可读”严格限于标记像素保持可见，不等于理解了文字；运动不等于艺术质量。片段长度、坐标、语义阈值应来自独立规范/素材，不允许事后抠候选帧做对照。没有可信见证的条目应标未测，不能编造坐标或据此宣称学全。生产 EDL 和测试标准不是同一个程序生成的答案。

## 格式和边界

- YAML 固定原口播与规则 SHA、总帧数、30 fps、每项的 ID、半开区间及 180×320 手机栅格上的 `[x,y,w,h]`。输入为 9:16 恒定 30fps；其他规格不静默重采样。
- `witness` 是独立设计/受信标注给出的裁剪 PNG 的 SHA-256，文件名为 `<sha>.png`。支持二值透明蒙版。硬编码的格式版本差异容忍量仅用于编码噪声，不决定任何节目该怎么剪。
- `visible` 要求连续匹配的帧数，不是首尾时间相减。`absent` 要求整窗无匹配。`motion` 要求锁定两个明显不同的终态以及中间足量**相邻帧连续变化**。
- 控制方在生产前固定 `contract.sha256`，对实际新口播、实际选中 SQLite 规则的 digest 做绑定；所有见证加载后在内存保持不变。不要向生成者挂载评测目录。修复只得到失败类型与时间范围，不能改契约。这个改动沿用原 StepHarbor 路线、HyperFrames 渲染和 0..3 次候选修复上限。开发反馈过的片段不可再算未见留出样本。
- CLI 已知候选可独立重验：
  `agentfactory video-frame-proof -spec contract.yaml -spec-sha256 <pin> -source-sha256 <source> -rule-sha256 <rule> -video candidate.mp4`。输出 YAML，逐项证据与片内可验证数值；失败非零退出。
- 正常固定模板生产传入 `video-produce -frame-acceptance <file> -frame-acceptance-sha256 <pin> ...`。这是显式基准验收，不是每位新用户的人工准备步骤。普通生产仍执行现有字幕、素材、画面及编辑验收，但不会签发此项基准通过声明。Studio 从操作方只读目录 `AF_STUDIO_FRAME_CONTRACTS/<source-sha>/<rule-sha>/` 读取 `contract.yaml`、`contract.sha256` 和见证；只对已配置源生效，条目缺省不冒充已测，条目已建却损坏则阻止发布；不能由租户上载覆盖。把私有评测和模板分析库挂在不同于制作端的环境中；散列不能代替操作系统权限。
- 新发布时要求实际视频 SHA 与再次解码所验 SHA 相同，既有口播、来源、编辑及真实播放验收都保留。这里的程序不签发人工或审美通过收据。
- 回归：`go test -count=1 -run '^TestPrelockedFilmDelivery$' -v .`。需要可执行的 FFmpeg/ffprobe 和 libx264，缺失即测试失败，不跳过。可替换预生成实体的区域、字体或画面布局时，应采用相应可信输入规范；用技术测试外推整个剪辑水准是不成立的。


## 服务端存储
学习读取原模板并将原始帧证据存入学习 CAS；注册后自动冻结到只含受支持规则及统计量的独立 SQLite，原子发布其 pin。生产加载冻结行、对应投影摘要和独立的生产 CAS，不从学习 CAS 拉取图片。部署时应将学习目录和评测目录排除在有任意文件工具的生成者所在挂载范围之外；代码依赖隔离不等于进程沙箱。旧规则如果从未冻结，应显式重新学习或发布，不能回落读取学习库。

同一进程仅可复用自己在同一契约下已验证、且完整字节 SHA 未变的 MP4 收据。启用基准的 Studio 发布进程会独立再验目标文件；这一步不为节省开销而取消。格式审核还检查视频包的展示时间戳逐帧等距，不把流头声明的 30fps 当实际证据。

## 整片风格连续性（仅供独立复验）

在既有 `video-frame-proof` 增加显式 `-whole-film-review`，并在锁定 YAML 内提供 `whole_film_style`。它**不会进入既有发布验收**，也不新增生产节点。保持原有像素见证及独立冻结流程；新字段是叙事与见证的索引，不会由像素反推句意/质感。

- `scope: whole_film`：`beats` 从帧 0 无缝覆盖到总帧数，`chapter` 依次包含 `early`、`middle`、`late`。`case_replay` 可选择若干区间，但不是整片验收。既有依赖于零起点的普通合同不变；仅在本模式可明确登记 `start_pts` 与 `time_base`（如 `1/15360`）。仍要求恒定 30fps 和逐帧解码，不补帧。
- 每一拍提供 `id`、`chapter`、`role`、`purpose`、`shared_family`、`enter_frame`、`release_frame`、`reference_witness`，以及 `visual_obligation` 或 `presenter_only_reason` 二选一。用相同 role 对照全片出现的对应构成手法，不要求每章拥有同样多的镜头或所有句式。
- `reference_witness: {start_frame, end_exclusive, evidence_sha256}` 严格对应同目录 `<sha>.yaml`。见证格式 `agentfactory.film-witness/v1` 记录 `reference_sha256`、`role`、`shared_family`、`start_frame`、`end_exclusive`、`evidence_kind`、`observation`，紧扣已经观察的原模板。独立观察取 `original_template_observation`，两片历史配对取 `paired_regression`；后者不能替代前者。见证带策略与时间区间，不代表程序从文件自动读懂了意义。
- 每项 `checks: [{kind, case}]` 绑定既有 `cases` 的唯一断言。并列、因果、排除再揭示：`shared_scene` 是整拍连续的空间证据，`reveal` 是与语义对应的、顺序且不重叠的可见窗。反例是话说到第二件事、画面只有同一块标题，或者中途换掉同一个场景。此检查不宣称检测了未指定的提前出场、主题错误或所有可能的审美失误。
- 回到讲者：`crown_visible` 固定主区域存在、`crown_clear` 拒绝约定的贴边/裁切反例、`gesture_absent` 拒绝已定义的干扰动作。锁定的技术见证针对所描述的具体 ROI、源人物和动作，并不是通用发型或手势识别器。不测猜测；没有可信见证就不交该项通过报告。
- 报告中的 `dirty_intervals` 只有实际失败的规则、检查和半开帧区间，以及按 PTS 原点向外取整的时间范围；通过的段落不列入返修。修复后重验两侧接缝，不动其余段落。最终报告始终标记 `publish: false`。
- 回归：`go test -count=1 ./internal/frameproof`。版本库只含合成/约束夹具，真实素材、真实接收的见证和对照片留在私有机器。
