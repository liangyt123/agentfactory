# 本地中文补音

适用于 video-produce auto 的单个短语组。没有设置 AF_VOICE_PLAN 时沿用原声。安装 sherpa-onnx==2.0.4、scipy、opencc-python-reimplemented 和已有的 faster-whisper 运行环境。AF_ZIPVOICE 指向本机模型目录。解压 [ZipVoice distill int8](https://github.com/k2-fsa/sherpa-onnx/releases/download/tts-models/sherpa-onnx-zipvoice-distill-int8-zh-en-emilia.tar.bz2) 到该目录，保留顶层目录名，并将 [vocos_24khz.onnx](https://github.com/k2-fsa/sherpa-onnx/releases/download/vocoder-models/vocos_24khz.onnx) 放在同一模型根目录。程序校验五个文件哈希。使用前核查模型使用许可和说话人授权。

在私有目录设置 AF_VOICE_PLAN 为 JSON 路径，AF_VOICE_PIN 为其 SHA-256。下面的时码和文本仅示范字段，必须换成实测值。authorized 初始为 false，需有真实授权。
```json
{"source":"normalized.mp4 的 SHA-256","authorized":false,"reference_ms":[0,5200],"reference_text":"本人的参考录音原话","target_ms":[31000,33000],"context":"上一句。生产效率提升了百分之五。下一句。","spoken":"生产效率提升了百分之五","expected":"生产效率提升了5%","crop_ms":1450}
```
参考段与目标段不重叠。时间以未剪的规范化原片毫秒计。可选 reference_frames 以 30 fps 精确定位参考段。crop_ms 是从生成的上下文开始截取的位置，长度与目标相同。仅使用已校对的口播内容。一次支持 0.5 到 10 秒。目标两端要有安静余量。

第一次运行停在 prepare。检查 generated-context.wav。裁切不合适时，用 AF_VOICE_TAKE 指向同一轮 generated.f32，并在计划中写入 context_sha256 绑定文件，调整 crop_ms 后更新计划哈希并使用新输出目录。每次都重新检查时长、接点、发音和数字。词典采用普通话读音，同音字和多音字必须人工核对。

先听 compare.wav 的原声和候选，确认后由可信操作员设置 AF_VOICE_REVIEW 指向该轮目录，AF_VOICE_ACCEPT 为该目录 voice-review.json 的 SHA-256。不得用脚本自动批准。以同一原片和计划在新目录重跑。应用时校验候选、对比音频和审核记录，逐样本检查合并结果。重新执行 ASR，旧音轨对应的剪点计划必须重新绑定，切点不得穿过合成区。检查最终口型和字幕。保留源媒体，私有目录不得提交仓库。
