# Android P0：模拟器媒体往返

范围：用户通过系统文件选择器导入视频，在 App 看到实际解码的第一帧，导出 MP4 到系统相册 Movies/AgentFactory，再点「重新打开导出文件」播放。导出逐样本重新封装，不是把原文件改名，不宣称实现剪辑、Whisper、WorkBuddy 或模板生产。支持 Android 10+，本轮受测范围仅限一个 AVC/AAC 样本和 API 30 的 x86_64 模拟器。没有网络或全盘存储权限。

自动用例从桌面入口启动 App，操作真实系统选片器和按钮；预览等待播放器发出首次出画事件，而非仅等待打开或显示文件名。测试用 FFmpeg 生成 3 秒动态图和 440 Hz 音轨，装入测试 APK（不在正式 APK）。再次播放后独立读取成品的轨道和时长，主机再解码全部 45 帧比对源图像，并验证音调、音量和两条轨道的时长。

入口：`.github/workflows/android-p0.yml`。使用 JDK 17、Gradle 8.9、Android Gradle Plugin 8.7.3、Android SDK 35。GitHub Actions 制作测试样本与 APK 后在模拟器执行 `bash android/ci/emulator-p0.sh`。分支推送自动触发，使用只读仓库权限。仅以对应 SHA 的真实模拟器运行作为结果；本文档不是验收证据。

下载该 run 的 `android-p0-<run_id>-<attempt>`：成功时有 instrumentation.txt、device-receipt.json、host-verification.json 和导出 MP4；失败时已进行的步骤保留 build.log、设备日志和可获取的现场截图。缺少设备回执、输出文件、有效测试数或主机校验，均不能算 P0 通过。
