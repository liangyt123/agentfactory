# PaddleOCR 母片接入

本组件提供本地 PP-OCRv4 中文检测与识别。它只为母片研究补充候选文本、置信度、坐标和帧摘要。生产使用已冻结的规则，禁止把母片字幕、人物或观点带进新稿。已有模板要重新分析才能添加 OCR 观察。首次研究仍须由模板所有者确认。

## 安装与启用

从仓库根目录运行，建议使用 Python 3.12 虚拟环境。首次安装需要网络。推理使用本地权重，安装和批量运行均不需要 ONNX Runtime。

```bash
export AF_PADDLE_PYTHON="$(command -v python3)"
export AF_PADDLE_SCRIPT="$PWD/tools/video/paddle/provider.py"
(cd tools/video/paddle && "$AF_PADDLE_PYTHON" -m pip install -r requirements.txt && "$AF_PADDLE_PYTHON" setup_models.py)
go build -o /tmp/agentfactory .
```

两个环境变量必须一起设置，均为受信任的绝对路径。保持原有 template-rule-analyze 和 video-produce 启动参数。仅在新母片的视觉研究节点调用一次批处理。已完成的检查点、冻结版本和独立评审不重跑 OCR。缓存键包含适配器与模型清单摘要。配置不完整、权重损坏、返回结果与附件摘要不符时中止。两个变量均未设置时，保留原视觉研究路径。

已有 video-analyze 作业将原 Tesseract 参数替换为以下两个参数，保留原始时间线、报告、帧预算和私有制品目录。此入口按抽样帧启动进程，大批量分析建议使用下方离线命令。

```bash
-ocr "$AF_PADDLE_PYTHON" -paddle-script "$AF_PADDLE_SCRIPT"
```

## 离线复核

在仓库根目录先设置 VIDEO、OCR_DB、DISCOVERY_DB、REPORT 为母片及三个全新私有输出的绝对路径。

```bash
(cd tools/video/paddle && "$AF_PADDLE_PYTHON" run_subs.py "$VIDEO" "$OCR_DB" 8)
"$AF_PADDLE_PYTHON" tools/video/discover_template_patterns.py --video "$VIDEO" --ocr-db "$OCR_DB" --db "$DISCOVERY_DB" --out "$REPORT"
```

离线提取限定 576×1024、30 fps 的母片版式。步长 8 表示约 267 毫秒，允许传 1 逐帧运行。Go 路径按图像比例截取同一位置，适用于同版式缩放图。字幕带为原图纵向 710 到 859，视觉变化统计只用 192 行中前 133 行，减少字幕干扰。该裁剪也会漏掉只发生在底部的视觉变化。图表标签、字形相近或多行字幕可能误读。不同版式须重新校准后再启用。

研究库核验视频 SHA-256、时间轴和采样完整度。对每个变化点保留前后最近的 OCR 样本，未识别保留 unknown。同字、异字均不证明切点或旁白。只把候选交给已有视觉复核，不能据此签发版本。

运行测试使用 go test ./videoingest . -run TestPaddle。另设 AF_PADDLE_TEST_MP4 为原母片绝对路径可检查真实附件。Python 回归在 tools/video 目录运行 python3 -m unittest test_paddle_discovery test_discover_template_patterns test_measure_template_style。

## 证据的使用范围

模板视觉研究还会独立读取字幕带上方的文字。每张图保留面积最大的至多四个候选框，供原图复核。overlay_candidates 可能包含引文、标题、署名、图表标签或误识的纹理。该字段不写入口播字幕。video-analyze 的现有接口仅返回普通字幕字符串。离线 run_subs.py 只扫描字幕带，图中文字由母片视觉研究时另取。

验收时应检查相邻帧、图层归属和数字单位。错字即使连续出现也不代表正确。相同画面区域在多个时间块有变化仅说明结构重复，不能自动把候选注册成生产规则。
