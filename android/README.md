# Android P0：模拟器媒体往返

范围：用户通过系统文件选择器导入视频，在 App 看到实际解码的第一帧，导出 MP4 到系统相册 Movies/AgentFactory，再点「重新打开导出文件」播放。导出逐样本重新封装，不是把原文件改名，不宣称实现剪辑、Whisper、WorkBuddy 或模板生产。支持 Android 10+，本轮受测范围仅限一个 AVC/AAC 样本和 API 30 的 x86_64 模拟器。没有网络或全盘存储权限。

自动用例从桌面入口启动 App，操作真实系统选片器和按钮；预览等待播放器发出首次出画事件，而非仅等待打开或显示文件名。测试用 FFmpeg 生成 3 秒动态图和 440 Hz 音轨，装入测试 APK（不在正式 APK）。再次播放后独立读取成品的轨道和时长，主机再解码全部 45 帧比对源图像，并验证音调、音量和两条轨道的时长。

入口：`.github/workflows/android-p0.yml`。使用 JDK 17、Gradle 8.9、Android Gradle Plugin 8.7.3、Android SDK 35。GitHub Actions 制作测试样本与 APK 后在模拟器执行 `bash android/ci/emulator-p0.sh`。分支推送自动触发，使用只读仓库权限。仅以对应 SHA 的真实模拟器运行作为结果；本文档不是验收证据。

下载该 run 的 `android-p0-<run_id>-<attempt>`：成功时有 instrumentation.txt、device-receipt.json、host-verification.json 和导出 MP4；失败时已进行的步骤保留 build.log、设备日志和可获取的现场截图。缺少设备回执、输出文件、有效测试数或主机校验，均不能算 P0 通过。

## APK 内置 AgentFactory：离线字幕摄取

在 App 点「选择 SRT 字幕」，选中 UTF-8 SRT，再点「选择转录 JSON 并校验」选择配套 JSON（与根 CLI `-srt ... -json ...` 相同的输入约束，各限 1 MiB）。Android 把两份输入放入临时私有目录，调用 APK 安装目录中的原生 AgentFactory 进程，采用 Go 工作流已有的字幕摄取：校验条数、内容、起止时点和对齐，生成源哈希及时间轴清单。仅在成功时写入 App 私有清单；错误显示根 CLI 返回的原因，不改写上一次成功清单。无需服务、网络权限、FFmpeg 或模型；不生成字幕，也不执行后续剪辑。

CI 固定 NDK，将同一提交的完整 AgentFactory 根 CLI 交叉编译为 Android PIE（x86_64、arm64-v8a），按 APK 原生代码路径打包，未从可写目录加载或执行代码。仅 x86_64 在 API 30 模拟器实跑；arm64-v8a 本轮仅交叉构建及 APK 校验。用例关闭网络，真实 App 按钮运行两条字幕正例及一个时间不符反例；CI 校验 App 调用的原生文件 SHA-256 与 APK 条目一致。报告另含 APK、字幕清单、设备回执和校验结果。不要把本轮当作离线 Whisper 或 WorkBuddy 验收。

## 离线 Whisper 前置：在设备上解码音频

选片并出画后点「提取离线识别音频」。MediaExtractor 读取第一条音频轨，
MediaCodec 在设备内解码 PCM；按解码时间戳填补间隙、处理重叠，流式混合声道并
以有理数积分重采样为 Whisper 输入所需的 16 kHz 单声道 PCM16 WAV。
限制 30 分钟、专用私有文件、解码停滞/运行超时；拒绝缺音轨、加密、不完整以及
不支持的 PCM 格式。失败保留之前的 WAV，原素材不修改。该文件是最近一次成功
提取的中间物，不代表当前选择已转录；未来 ASR 必须对本次输入重新准备音频。
目前没有 Whisper 模型和推理，不能将音频准备成功视为字幕生成。

回归判例：`specs/offline-audio.yaml`。模拟器断网后真实点击按钮提取 AAC，
检查原素材 SHA-256；另测 48 kHz 双声道及缺失音轨时的原子写入回滚。
独立主机读取模拟器导出的两个 WAV，验证 PCM 格式、时长、频率、音量和双声道贡献，
输出 `asr-audio-verification.json`。仅对应提交的绿色 CI 可作为本阶段实测证据。

## 冻结模板（Go 验证入口）

从发布方取得独立的发布清单 SHA-256，再用本地冻结 SQLite 校验库内 YAML。
此入口仅读取发布库，不创建、迁移或改写库内记录。

- 查可选版本：`template-rule-inspect -template-rule-db <release.sqlite> -template-release-sha256 <sha256>`。
- 走现有 StepHarbor 模板验证节点：在前述命令加 `-template-rule <name@version> -artifacts <private-cas>`。
- 编译固定版本的工作流 Skill：保持参数，将命令改为 `template-workflow-skill`。

合成回归库不代表《兔子念经》。此入口不做音频转写、剪辑或成片。

在 APK 中先通过系统选择器选本地口播，再点「按模板制作」。首次导入发布库
时提供发布方独立交付的清单 SHA-256；App 先在私有目录保存并验证库，
然后列出精确版本。预检绑定原片哈希和真实音视频轨，复用 Go/StepHarbor
解析与 Skill 编译，保留可复查回执。当前确实没有本机转写和渲染闭环，
不会将预检或普通 MP4 封装标成成片。取消只终止当前本地准备。

## 本机模板任务恢复

模板和原片校验通过后，同一任务直接从已校验的私有原片生成 16 kHz 单声道 PCM16。
现有任务凭据记录原片与 WAV 的独立 SHA-256、格式和样本数，不使用编辑页的临时音频。
关闭后可由模板入口继续上次未完成的音频阶段；重新打开已完成任务不会重新解码。
坏音频不会沿用为通过，只保留独立验过的模板和原片。未执行 ASR、渲染或成片验收。

模拟器在真实选片、模板摘要校验、音频损坏与取消用例后，停止 App 并由新进程打开。
GitHub 产物包含该任务的 WAV、恢复用例日志、同源摘要校验及对 WAV 的独立解码报告。
