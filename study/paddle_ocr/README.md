# 母片字幕研究工具

本目录使用 PaddlePaddle CPU 推理和 PP-OCRv4 中文检测、识别模型。适配 576×1024、30 fps 的兔子念经母片，取原图 y=710 至 859 的字幕带。其他版式需重新校准位置。未修改 AgentFactory 主生产流程。

在本目录用 Python 3.12 虚拟环境运行。仅依赖安装与首次准备模型需要联网。安装脚本下载 PaddleOCR 官方模型和字符表，校验 SHA-256。识别脚本读取本地视频和本地权重。

```bash
python3 -m pip install -r requirements.txt
python3 setup_models.py
OPENBLAS_NUM_THREADS=1 OMP_NUM_THREADS=1 python3 run_subs.py input.mp4 output.sqlite 8
```

最后一个参数是采样步长，设为 1 可逐帧运行。可再传起始帧和结束帧，左闭右开。每次使用新的输出文件。对已知母片另取 14 个验证点和末帧，未向识别模型传入参考文本。

- samples 保存采样帧号、秒数、候选字幕和平均识别置信度。
- boxes 保存字幕带检测框的原图坐标、文字、置信度和是否选中。选取接近底部中心、达到最小高度的最宽文本框，避免把图表边角的小字拼进字幕。
- metadata 保存视频 SHA-256、步长和引擎。空文字表示未选出字幕，不能证明没有字幕。
- 8 帧采样间隔约合 267 毫秒，可能漏掉短字。不得直接作为精确词钟或自动校稿依据。

模型按 PaddleOCR 官方发布物使用。此目录不分发模型、视频或私人证据。
