# 新模板试剪交付

HTML、Canvas、FFmpeg 等外部渲染器只写私有临时目录。首次试剪也执行双审。生产母版仍必须走原有 video_result 和 export_verified 流程。

在受信宿主运行 python tools/video/trial_review.py 私有候选.mp4 宿主配置.json。配置字段为 reference（母版绝对路径）、reference_sha256（宿主固定摘要）、private（私有任务目录）、destination（未占用的 .preview.mp4 文件名）和 model_review（与 produce_auto 同一 CommandReviewer 配置）。配置和审核程序由宿主持有，禁止从模板或模型接收命令、放行凭证或导出路径。

缺审核器时只暂存，状态 pending_review，退出码 2。可直接对私有候选重新运行审核入口，无需重渲。审核器不可用、凭证不符、时间线不连续时中止。两项审核都通过才允许复制预览。双审检查依赖可信播放端，不能从回答文本独立证明已观看。CLI 退回时返回 fixes，受信宿主可给 review_trial 注入 revise(fixes) 返回新候选路径，显式指定 retries（最多五次）。无修订器、重复原片或耗尽次数时不交付。每次新片重新双审。

测试在 tools/video 下执行 python -m unittest test_trial_review test_audience test_video_functions。测试桩只验证流程，不能作为成片审核证据。
