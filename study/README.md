# 兔子念经候选检索实验

在仓库根目录执行，使用 Python 3.10+，输出路径需尚不存在。

```sh
python3 -m pip install PyYAML sqlite-vec==0.1.9
python3 study/index.py build . rabbit-template.sqlite
python3 study/index.py search rabbit-template.sqlite '小窗不动换图表'
python3 study/review.py rabbit-template.sqlite . > review.md
```

这次导入固定对应仓库根目录的三份 YAML。sources 保留原文与哈希。rules 保存候选和反例，evidence 连接帧号，edges 连接轨道和检索标签。visual 和 strategies 保存视觉观察与研究策略。没有嵌入图片。重新提取后需要重新核对编号和标签。

向量使用中文双字片段、人工整理的检索词与同义词组，2048 维归一化后用 sqlite-vec 余弦距离取前五。距离越小越接近。六条内置查询用于手工检查排序，未测未知题材。即使无关查询也可能返回五项。禁止据排名自动套模板。仅供首审，未接入生产。
