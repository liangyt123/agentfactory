# 原生口播配乐
先锁定干净成片、配乐文件及许可证审批。配乐不是导演稿可自由改变的参数。执行时，原生 StepHarbor `video_bgm_mix` 节点验证这三个输入，混合默认音轨并保留第二条原始 AAC 音轨。MP4 的视频包（内容、PTS、DTS、时长）和解码后画面摘要必须都不变。音乐轨用原声的测量活动自动降音量，不重新识别字幕、不重新剪辑，不重新编码画面。

受支持范围：4–120 秒、30fps、干净 AAC 原口播；批准的原创纯音乐须为同长 48kHz 双声道 PCM16 WAV。96% 理论混音峰值上限，输出实际峰值和真峰值都另测。音乐开头约 1 秒淡入，结尾约 2 秒淡出，保留无配乐的人声原轨。不能通过未经授权的文件、静音“配乐”或无配乐输出。

## 配乐批准
由授权方单独准备并固定下列 YAML，而不是由编辑器从模型建议推测版权。审核者还应确认是纯音乐、不妨碍口播；技术程序不会以原始审批标签证明审美。

```yaml
schema: agentfactory.music-approval/v1
sha256: "<exact 64 character WAV SHA256>"
source: original-generated-local
creator: "<true credit>"
rights: authorized-original-background
usage: video-background
kind: instrumental
recipe_sha256: "<64 character SHA256 of the actual composition record>"
```

- 复用已锁定干片审查：`agentfactory video-bgm-review -video source.mp4 -video-sha256 <pin> -bgm-music bed.wav -bgm-approval approval.yaml -bgm-approval-sha256 <pin> -output new-private-dir`。输出 `review.mp4` 只作有配乐审片；以前的无配乐审片收据不适用。
- 生产：既有原生带导演节点的 `video-produce -execute` 加上述三个 `-bgm-*` 参数。混音出现在节奏、逐帧、编辑和整段有声审查之前；发布校验仍绑定实际混音 MP4 的完整 SHA、原始人声轨和成片审查，失败只保留私有候选。不指定音乐的旧任务仍走原来的流程。
- 当前不从网络自动挑选音乐、不开放来自租户的未经审核音乐许可，也不将机械检测称为整段观感批准。
