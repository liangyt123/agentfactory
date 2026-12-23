# 本地中文补音

适用于 video-produce auto 的单个或多个短语组。没有设置 AF_VOICE_PLAN 时沿用原声。安装 sherpa-onnx==2.0.4、scipy、opencc-python-reimplemented 和已有的 faster-whisper 运行环境。AF_ZIPVOICE 指向本机模型目录。解压 [ZipVoice distill int8](https://github.com/k2-fsa/sherpa-onnx/releases/download/tts-models/sherpa-onnx-zipvoice-distill-int8-zh-en-emilia.tar.bz2) 到该目录，保留顶层目录名，并将 [vocos_24khz.onnx](https://github.com/k2-fsa/sherpa-onnx/releases/download/vocoder-models/vocos_24khz.onnx) 放在同一模型根目录。程序校验五个文件哈希。使用前核查模型使用许可和说话人授权。

在私有目录设置 AF_VOICE_PLAN 为 JSON 路径，AF_VOICE_PIN 为其 SHA-256。下面的时码和文本仅示范字段，必须换成实测值。authorized 初始为 false，需有真实授权。
```json
{"source":"normalized.mp4 的 SHA-256","authorized":false,"reference_ms":[0,5200],"reference_text":"本人的参考录音原话","target_ms":[31000,33000],"context":"上一句。生产效率提升了百分之五。下一句。","spoken":"生产效率提升了百分之五","expected":"生产效率提升了5%","crop_ms":1450}
```
参考段与目标段不重叠。时间以未剪的规范化原片毫秒计。可选 reference_frames 以 30 fps 精确定位参考段。crop_ms 是从生成的上下文开始截取的位置，长度与目标相同。仅使用已校对的口播内容。一次支持 0.5 到 10 秒。目标两端要有安静余量。

单条试听模式第一次运行停在 prepare。检查 generated-context.wav。裁切不合适时，用 AF_VOICE_TAKE 指向同一轮 generated.f32，并在计划中写入 context_sha256 绑定文件，调整 crop_ms 后更新计划哈希并使用新输出目录。每次都重新检查时长、接点、发音和数字。词典采用普通话读音，同音字和多音字必须人工核对。

先听 compare.wav 的原声和候选，确认后由可信操作员设置 AF_VOICE_REVIEW 指向该轮目录，AF_VOICE_ACCEPT 为该目录 voice-review.json 的 SHA-256。不得用脚本自动批准。以同一原片和计划在新目录重跑。应用时校验候选、对比音频和审核记录，逐样本检查合并结果。重新执行 ASR，旧音轨对应的剪点计划必须重新绑定，切点不得穿过合成区。检查最终口型和字幕。保留源媒体，私有目录不得提交仓库。

## 私有 SQLite 复用

将 AF_VOICE_CASES 指向当前用户自己的 speech_cases 数据库。使用只读连接，按规范化源音视频的 SHA-256 精确查询。只配置案例库时，prepare 在私有工作目录写出 voice-matches.json，提供时间、反馈、经验和试听记录摘要，不改变音轨。列表中的文本仅供参考。若要复用，另行提供原计划和校验值，并由操作员通过 AF_VOICE_ACCEPT 指定已经听过且同意复用的记录。此时无需 AF_VOICE_REVIEW 或再次生成。仍需本地发音词典和 ASR。

校验记录、原片、计划、时间段、试听 WAV 和补音 PCM，重做局部转写及对比音频校验。查无记录或校验失败时停止，不自动换另一条声音。不得把另一段视频的音色迁移过来。授权仅限该片段，完整成片仍需验收。

表字段为 clip_sha、source_sha、start_ms、end_ms、engine、feedback、scope、review_json、plan_json、comparison_wav、pickup_f32、lesson。JSON 保留原始 UTF-8 字节，不重新格式化。最后两个音频字段分别为 WAV 和单声道 48 kHz 小端 float32。不要公开提交数据库。

若使用 AF_RENDER_CACHE 加速音频修订，可设置 AF_CACHE_ORIGINAL 指向缓存对应的原规范化视频。程序核对源文件和两条视频流的编码数据、时间、尺寸和帧数后才可复用画面，重新混音并复验。

## 自动应用

在上述同一计划文件中设置顶层 auto_apply 为 true，items 为按源时码升序排列的计划数组。每项使用上面的单句字段，逐项核实 authorized，spoken 与 expected 使用同一校订文本。勿同时设置 AF_VOICE_ACCEPT。计划及原片摘要必须匹配。默认本地生成。若使用已生成的候选，在计划目录按序放置 0.raw、1.raw 等单声道 24 kHz 小端 float32 音频，逐项设置 context_sha256。任何一项接缝、时长、峰值、读音或数字不符都会停止整批应用。全部通过后一次性替换暂存音轨，逐样本核对，voice-review.json 分项记录目标与识别结果，accepted_review 仍为空。语音识别依赖读音匹配，不判断同音字的语义或自然度。此模式不会自行决定改写原稿。
