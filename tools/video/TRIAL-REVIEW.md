# 新模板试剪交付

HTML、Canvas、FFmpeg 等外部渲染器只写私有临时目录。首次试剪也执行五轮审核。生产母版仍必须走原有 video_result 和 export_verified 流程。

在受信宿主运行 python tools/video/trial_review.py 私有候选.mp4 宿主配置.json。配置字段为 reference（母版绝对路径）、reference_sha256（宿主固定摘要）、private（私有任务目录）、destination（未占用的 .preview.mp4 文件名）和 model_review（与 produce_auto 同一 CommandReviewer 配置）。配置和审核程序由宿主持有，禁止从模板或模型接收命令、放行凭证或导出路径。

缺审核器时只暂存，状态 pending_review，退出码 2。可直接对私有候选重新运行审核入口，无需重渲。审核器不可用、凭证不符、时间线不连续时中止。五轮审核都通过才允许复制预览。五轮审核检查依赖可信播放端，不能从回答文本独立证明已观看。CLI 退回时返回 fixes，受信宿主可给 review_trial 注入 revise(fixes) 返回新候选路径，显式指定 retries（最多五次）。无修订器、重复原片或耗尽次数时不交付。每次新片重新五轮审核。

测试在 tools/video 下执行 python -m unittest test_trial_review test_audience test_video_functions test_model_review。测试桩只验证流程，不能作为成片审核证据。

## 五轮证据

依次执行 template、shots、semantics、viewer、challenge。每轮使用独立上下文或由人工在可信播放器执行。先完整连续观看，再按清单回看细节。不得用截图、技术指标或旧版审批代替观看。逐项评分最低 4/5。所有未解决问题必须标记拒绝并记录毫秒、等级、原因、建议，不限问题数量。review-state.sqlite 保存每轮的请求和观察，变更成片必须建立新任务。

试剪渲染器在候选文件旁生成同名 .scope.json。包含 sha256（最终视频摘要）、shots（连续覆盖整片的 [起,止] 毫秒数组）与 captions（[起,止,文本] 数组）。所有区间左闭右开。正式生产从固定摘要的导演时间线和剪切记录映射到成片。程序验证清单范围、回报的数字、单位和证据完整性。它不能自动证明镜头清单没有漏标，也无法发现审核人没有报告的短暂错字或数字。审核时发现清单缺项直接退回。中文数词和复杂单位由语义审核核对。

## 人审与正式交付
私有 review.mp4 禁止直接上传或分享。五轮通过后只提供经校验的 .preview.mp4。正式任务 video_result 仍待人审。可信宿主从已认证用户的评审记录中按 job_id、sha256、audience_sha256 查询最新决定，通过 export_verified 的 human_review 关键字传入查询函数，返回以上三字段和 decision=approve。模型和模板无权提供查询函数。拒绝、缺记录、更换片子或重新审核均阻断。拒绝后按反馈修订并重新审核。宿主没有人审记录服务时保持阻断。

## 同一宿主独立初审
可信宿主设置 review_stdio 为 true 时，produce_auto 和 trial_review 都通过标准输入输出逐行交换 JSON。已经暂存的试剪用 python trial_review.py 私有任务/run/review.mp4 宿主配置.json --resume --stdio。只恢复 pending_review，并校验原片、母版与范围摘要。禁止将该通道交给模板进程或模型自行回答能力握手。首次 capabilities 返回同一 id、model 与 capabilities 数组，需包含 script、images、continuous_av、isolated_context。每轮按 model_review.py 的媒体、播放回执及独立上下文协议回应。无可信连续播放能力必须中止。
退回时宿主收到 revise-trial、id、candidate、sha256 和 fixes。仅将意见作为数据传递给剪辑器，生成新的私有 MP4 和同名 .scope.json。返回原 id、原 sha256 与新文件绝对路径 movie。默认最多两次，retries 可设 0 至 5。也可在非 stdio 模式配置 revision.command 与 model_review.command。没有连接宿主时仍禁止放行。

## Direct function calls for preliminary screening
Set direct_precheck to true in trusted trial configuration. Bind Precheck(run_directory, cfg) in the host. Call video_precheck_next with {} and video_precheck_submit with nonce and findings [{ms,observed,fix}]. For empty findings include observations keyed by every shot and caption ID plus template, audio and transitions. Resume the same trial to route fixes or continue to full review. This interface cannot approve playback or release. Run it from a fresh context. Keep all private paths host-side.

## Template-directed commerce trial
Use commerce_build.sh for the 30 fps, 63-second commerce sample. This adapter consumes the existing private commerce working directory with shot0.png through shot8.png, print0.jpg through print8.jpg, paper.png, warm.jpg, host frames, sub.json, and the matching premix. The adapter is deliberately specific to that edit and must not silently handle another clock. Dependencies are Python 3.11+, numpy, FFmpeg/ffprobe, Node with @napi-rs/canvas, and Noto Sans CJK SC. Use a trusted host. Never execute template-provided JS. Retain the private files outside version control.

1. Prepare a trusted config with absolute reference, reference_sha256, private, destination, owner, direction_db and beats (the matching cue manifest). Optional catalog rows contain tags, absolute path, sha256, source, and reviewed rights owned, licensed or public_domain. Do not rely on scraped rights assertions. Search by depicted action. No match blocks unless the cue explicitly permits a disclosed diagram.
2. Classify the reference into adjacent sections with UTF-8 CSV columns start,end,category in seconds. Use 人物主讲及叠层, 纸面图解及文档, 场景片段及录屏 or 插画及风格转场. Run python template_direction.py learn CONFIG SECTIONS. Keep the DB private. The 30 fps luma discontinuities are possible edits, not ground truth. RMS dBFS represents the mix, not isolated BGM. Inspect transitions and editorial intent independently.
3. Set AF_COMMERCE_ROOT to the private working directory, AF_VIDEO_TOOLS to this trusted tools/video directory and AF_TRIAL_CONFIG to CONFIG. Run bash commerce_build.sh PREMIX_RAW. For private storyboard proofs only, set PROOF to an empty directory. Unset it for rendering. Recheck that the cue anchors match the current transcript. The director maps ordered narrative intents to timed scenes and compares against both the first 30 seconds and the matching whole reference interval. Thresholds are starting editorial tolerances, not measured laws. Plans with issues remain in the plans table and cannot render.
4. The trial precheck returns the direction plan with paired examples. Check all eight axes in independent context. Include comparisons keyed by axis with zero-based shot, candidate ms, reference_ms in the supplied example, boolean ok, observed and fix for every failure. Use findings for additional problems. Previous requirements for per-shot and per-caption observations still apply. Precheck cannot approve continuous playback.
5. Record a trusted user's confirmed stricter boundaries using template_direction.feedback(db,pin,owner,source,setting,value). Source identifies the feedback case. A repeated case replaces its own limit. The most restrictive current limit wins. Delete an obsolete case via a trusted DB migration before rebuilding. Do not turn a model opinion into a user preference. A new plan needs new review.

For a different narration bind DirectorCalls to the approved inputs and use director_next and director_submit. The response is a proposed plan, never renderer code or an approval. The trusted adapter maps a reviewed beat list to its supported layouts and chooses the diagram policy. The bundled commerce_beats.json and static titles apply only to the original excerpt. Do not use them on arbitrary footage. The feedback function is host-only.

## Shared motion search
The same motion_source.MotionLibrary feeds DirectorCalls, VideoFunctions and template_direction.direct. Bind a trusted motion configuration to both video host and renderer. Use the same owner, cache, database (the renderer direction_db), queries and durations. Never send transcripts, client names or private URLs as search terms. Example host configuration fragment:

    "motion": {
      "owner": "demo",
      "database": "/private/template.sqlite",
      "cache": "/private/footage",
      "queries": {
        "agv": {"query":"automated guided vehicle","categories":["Automated guided vehicles"],"durations":[3500]},
        "hang": {"query":"garment overhead conveyor","categories":["Garment conveyors","Hanging conveyors","Overhead conveyors"],"durations":[3533]}
      }
    }

Select verified brand footage first. Search Commons by topic then category. The motion_next and motion_submit calls operate inside the trusted director. On the external video host, use video_motion_next(job_id,tag,duration_ms), video_motion_evidence(job_id,tag,duration_ms,ticket,candidate) for every result, then video_motion_submit(job_id,tag,duration_ms,ticket,selected,notes). Supply notes for every candidate as objects with candidate and note. Use reject_all for irrelevant results. No model-provided download URLs. Never use the five-frame contact sheet as full playback evidence. Rerun the original plan after selection. No eligible result permits local fallback then only an explicitly approved diagram. A total provider outage blocks that query. Metadata and user acceptance are cached for 24 hours, empty results for 15 minutes.

This adapter searches only Commons and accepts matching CC0 or CC BY 4.0 metadata without listed restrictions. Check underlying rights, author information, depicted persons, trademarks, use and context separately. Keep the credits JSON with the film and include attribution, source link, license link and edit notice when publishing. Online examples must be labeled as such. Never imply the example depicts the named enterprise. Do not conceal watermarks or alter media to evade matching. Metadata can be wrong. Do not treat the intake filter as a legal conclusion.

## Free sources and industrial animation
Free sources only. Public search terms come from the host-approved query and optional aliases list. Use concise Chinese and English equipment terms and action descriptions. The two garment examples have built-in expansions. Commons uses keyword and category lookup without a key. Optional PEXELS_API_KEY and PIXABAY_API_KEY enable the official stock video APIs on user requests. Never paste keys into project files. Cache provider results for 24 hours. Limit returned candidates to three, discard duplicate source bytes, omit the remote audio and retain provider-specific credits. Present source links and respect the provider's current API display and licensing conditions. Do not represent generic equipment as the featured company. An unavailable source is not permission to substitute an unrelated clip.

For the commerce renderer keep diagram_engine set to canvas (default). Run npm ci --ignore-scripts in tools/video/animation on Node 24, with the existing @napi-rs/canvas backend accessible to Node. Only an approved diagram gap uses the Konva and Anime.js scene. Both the browser and server seek from the shot clock. Run npm test, then node preview.cjs PATH.html to produce a self-contained preview or node preview.cjs --frames to pipe 30 fps JPEGs to FFmpeg. Check the whole motion and subtitle clearance before release.

## Reusable schedule scenes
Run node animation/preview.cjs demo.html --all from tools/video for the four-scene offline preview. For the JPEG pipe use node animation/preview.cjs --frames --all. Preview scenes play consecutively. Production maps each scene to its own speech interval. For dashboard, board and flow the optional beat field animation allows title, topic and items. Provide exactly three items if overriding the defaults. Each item is [illustration, label, reveal text, fractional onset]. Use order, machine or roll, and strictly increasing offsets in [0, 0.9). The host owns the concrete illustrations, duration and renderer. Text overflow fails the build. Check first, middle and last frames including subtitle clearance and each cut in context. The standalone demo cannot be used as review evidence for a film.
