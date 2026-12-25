# 竖屏生产与审片设计

先读 PRODUCT.md。决策由宿主控制，模型返回观察和建议。沿用现有试剪入口和私有目录，避免增加独立调度服务。

1. portrait_trial.produce 使用 direct_precheck。宿主以 submit_screen 提交带 nonce 的初审结果。初审退回时绑定原片、范围、模板和问题时间点，默认只修一次。素材不足先选已审替代项，再尝试主题动画或原口播。不得降低真实实拍占比。
2. 返修记录绑定本次原任务与新文件摘要。恢复时复用已暂存的新片。新版本必须重新获取初审请求，按 repair_checks 的顺序提交 rechecks，每项含 ms、ok、observed。未解决项需写入 findings。声字修改须绑定退回区间并核对原音。
3. 完成复核后，私有 human-review.json 记录 pending_human_review、文件摘要、版本、AI 状态和遗留意见。宿主只向该用户提供对应 candidate。release 固定为 false。正式验收使用独立入口，禁止用初审或抽样证据替代连续视听。
4. 误判复盘要区分输入缺失、规则缺失与实现错误。保留时间点、期望、实际和回归用例。若缺用户偏好，明确标为待确认，避免固化为全局约束。

回归命令在 tools/video 下运行 python -m unittest test_portrait test_trial_review test_template_emphasis_trial。

## 母版音画事件

使用 portrait_av.learn(cfg) 将母版中每个分段起点、字幕区域变化候选、混音频谱突变候选按母版摘要写入同一 SQLite 的 av_events 表。字幕区域变化受人脸和背景干扰。近邻时间差只能作为初始对齐参数，不能用作音效分类、响度或因果证据。

为模板配置 av_effects.tap 和 av_effects.swish，每项指定已授权的本地 WAV 路径 path 和 sha256。口播预混为 48 kHz 单声道 PCM16。按字幕时间和切镜生成 av_events，声音峰值对齐受限在前后 40 毫秒，重点事件间隔不足 1100 毫秒时只保留视觉强调。生成后核对字幕重音、特效同步、音效密度、动态表现和节奏。各项均须提供对应母版时间点和具体观察，拒绝仅以事件计数判定通过。

## 导演证据与音乐选择

竖屏原生生产先以 portrait_director.json 的动作词表和经核对的素材描述筛选，再用源标识、相邻题材和每秒两帧的差异哈希排重。当前阈值为同类实拍最多连续两段，近似帧的中位汉明距离低于 7 触发拦截。镜头抽样只用于去重，不能替代审片。主题库可扩展，文件名只作检索线索。未覆盖的语义在逐镜导演初审中核对。

music_curve_v1 按母版摘要缓存六秒窗口的总电平、低频能量占比、低频瞬态数和周期性。仅在相关峰值大于 0.25 时输出候选脉冲速率。口播和音效可能干扰上述值。以听辨判断情绪、高潮和音乐避让。仅对同一原口播、相同音频格式与时长、授权已核对且情绪标签匹配的预混版本按相对响度、低频与周期性曲线排序。音频时长和摘要不能证明逐字一致，仍需审核。仅音乐退回时保留原分镜，无替代音轨则申请 aligned_music_mix。

人工审片入口生成 template-similarity.json 并返回 similarity_report 路径。portrait_similarity.markdown 将同一证据转成可读报告。布局重合度为归一化后各类占比较小值之和，去掉平台尾页，优先用时长，旧数据以占比计算。参照时间和本片时间分别记录，拒绝跨母版摘要复用。

## 竖屏镜头预算

含实拍布局且时长至少 15 秒的竖屏任务进入 portrait_budget.schedule。保留语义组和图解时钟，按母版中位时长生成三个速度档与五种图解替代组合。只在有主题的段落规划实拍。先比较偏差项，再比较布局重合、节奏偏差及素材数量。SQLite visual_budget 保存候选指标、选中时间线与模板指纹。片中字幕使用与每镜相交的原始区间，音效按原字幕起点去重。
暂定布局重合下限 85%，实拍类中位时长上限为对应母版的 1.6 倍，原动态覆盖率门槛继续生效。计划、素材落位与复核均检查预算。source_motion 逐条列出缺口，budget_summary 汇总。director_axes 增加 whole_film_rhythm 和 layout_balance。候选生成是有界启发式搜索，不保证最优解。

## 竖屏试剪的 HyperFrames 合成

入口为 `tools/video/portrait_trial.py` 的 produce 和 submit_screen。原片、素材和审核凭据继续保存在私有目录。该入口使用 HyperFrames 0.10.30，保留既有试剪和一次修订机制。Go 主流程及横屏入口单独验证。

- 将项目所用的 hyperframes 0.10.30 可执行文件放在 PATH，使用其内置 GSAP 3.14.2。指定 HYPERFRAMES_BROWSER_PATH 指向本机可执行 Chromium。需要 Node、FFmpeg、ffprobe、pyftsubset 和 /usr/share/fonts/opentype/noto/NotoSansCJK-Bold.ttc。动画依赖沿用 tools/video/animation/portrait.cjs。依赖缺失时直接报错，不回退逐帧合成。
- 使用 30 fps 的半开帧区间，先确定镜头边界和主持人回场帧，再放置媒体、标题和口播字幕。素材署名只保存在项目记录与发布文案中，标记 requires_on_screen_credit 的素材须替换。保留 project/index.html 和本地媒体供复现。HTML 仅由受信模板生成，外部文本按数据转义。剪辑点、内容和特效锚点来自本轮方案。场景动画作为静音视频图层进入 HyperFrames。
- 音效事件与字幕共享时间基准。既有 aligned_mixes 是预混音源。若需独立音乐轨，传入干声 audio 和 bgm_track，后者含 path、sha256、source、rights、start_frame、end_frame、gain_db 和可选 source_frame。两种模式互斥。独立轨使用已有授权的 48 kHz 单声道 PCM16 WAV，每视频帧对应 1600 个采样，不自动补齐缺失音乐。
- lint、真实浏览器 check 和严格渲染成功后，FFmpeg 合并声音并保留视频流。逐帧解码核对帧数，按缩小亮度图检测黑帧、非计划大幅跳变和六帧内的短暂插入。亮度差异是启发式信号，运动较快或有闪光的镜头可能误报，低对比变化也可能漏报。技术结果和项目摘要随 scope 绑定，不具备人工放行权限。
- 在 tools/video 执行 `python -m unittest test_portrait test_portrait_av test_portrait_budget test_portrait_director test_portrait_similarity test_portrait_hf`。包含真实浏览器渲染测试。重点回归数字卡尾部四帧、提前回场、素材缺帧、脚本转义以及黑帧和插帧拦截。

### 竖屏增量返修和初审接管

- 渲染并发按可用核心、内存和配额限制。render_workers 默认上限 2，可选 1 至 8。选择 1 时使用低内存模式。并行加速与机器负载有关。
- 私有工作目录的 .portrait-layers 只存静音派生图层。来源、裁切参数、帧数、画布、组件依赖或编译器发生变化时重新准备。命中仍检查文件摘要和帧数。清理私有任务时一并清理缓存。
- 首次生成记录 composition.runtime_key。一次返修只从已验证的本任务 review.mp4 复用画面。比较分镜、文字、素材和重音，向前后扩到关键帧，多处修改使用包围所有改动的连续范围。纯声音调整可直接复用画面。旧版缺少运行签名、签名变化或不兼容时钟需要全片生成。拼接后再次验证时间戳和完整解码。检查失败不交付。composition.performance 保留重算区间、复用帧数、并发数、各阶段用时和命中图层。
- 宿主可直接调用 produce(cfg, resume=已暂存的审片路径, screen_host=审核函数)。也可走 --stdio JSON 行协议或显式配置 screen_command。每个请求包括 purpose、candidate、reference、task、fresh_context，标准输入输出或命令模式另需回传 id。答复复用 video_precheck_submit 契约并回传 task.request.nonce。宿主需实际读取本轮媒体。默认精简直接调用与标准输入输出的渲染元数据，compact_screen=false 可恢复完整载荷。原始审核证据保留在本次私有 scope。
- 同一审核票据由进程锁保护，重复调用返回 precheck_running，异常退出释放锁。缺席的宿主保留 precheck。若退回，原生产生命周期最多修订一次并自动送回复核。任何技术检查和审核传输都不能授权发布。

#### 竖屏性能回归记录

波司登 62.467 秒私有试剪的局部回放使用 720×1280、30 fps 和 HyperFrames 0.10.30。同版冷准备 120.44 秒，24 层热准备 5.46 秒，逐文件摘要一致。以数字卡为例，按编码关键帧扩展到 [437,687)，双进程区间渲染命令 76.90 秒，视频流拼接 2.84 秒。通过帧摘要比对确认 1624 帧与输入一致，250 帧与区间输出一致，1874 帧全部通过技术检测。本次回放未修改原任务，未测完整冷启动提速，未评定人工或 AI 审美。相同审核请求的紧凑 UTF-8 JSON 从 71457 字节降至 31789 字节，未测模型计费。

回归测试另含 test_portrait_incremental 和 test_trial_review。审核接管测试使用隔离夹具，不能替代真实宿主的审片结论。

### 默认 Function Call

竖屏入口执行 `python tools/video/portrait_trial.py CONFIG` 时默认使用宿主 JSON Lines 通道。显式 screen_command 继续生效，--stdio 强制使用标准输入输出，--pull 仅取票。调用端逐行读取 purpose=video_precheck 的请求，将实际视听证据、原 id、task.request.nonce 以单行 JSON 写回。返修后使用新请求的 id、nonce 和 repair_checks，禁止复用首轮答复。断开时保留候选和票据，返回 waiting_for=review_host、running=false、release=false。重新连接时使用同一配置和 --resume 指向原 review.mp4。收到 pending_human_review 表示要交给人看，不能发布。

嵌入式宿主在任务上下文注册一次。处理函数必须由可信宿主提供，按请求读取绑定媒体并返回审核证据。新线程和新进程须建立自己的授权上下文。未注册时返回可恢复票据，不自行启动第三方模型。

```python
from portrait_trial import produce, review_session

with review_session(function_call):
    result = produce(cfg)
```

回归覆盖默认 CLI、断线恢复、宿主隔离、并发去重和一次返修后再次派发，见 test_portrait_incremental.Dispatch。
