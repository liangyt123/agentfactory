# 兔子念经 · 芯片示例

在仓库根目录用 Bash 执行。先配置 AF_ASR_MODEL 和 AF_SEMANTIC_MODEL，并按 tools/video/FUNCTION-CALLING.md 接入宿主。

    source examples/video/rabbit-chip/env.sh
    ./agent video-produce auto -source input.mp4 -output output-001

有稿件时在命令后追加 -script input.txt。每次使用新输出目录。脚本在当前终端选择示例账户、素材库和冻结模板。该示例使用红色、pulse、280 ms，整片混音目标为 -18.6 LUFS。图片授权和处理方式见 CREDITS.md。

defaults.sqlite 仅用作只读示例。个人设置请复制到仓库外，另设 AF_VIDEO_PREFERENCES 和 AF_VIDEO_USER。请勿提交个人数据库。芯片词库仅用于对应领域，切换题材时更换 AF_VIDEO_CATALOG 或取消该变量。
