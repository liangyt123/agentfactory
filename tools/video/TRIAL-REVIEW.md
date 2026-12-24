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
