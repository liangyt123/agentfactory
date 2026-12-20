# 模板学习与制作的交接

**学习机有原始证据；制作机没有。** 正常固定模板出片使用冻结发布包，而不是把学习机的 CAS 复制给导演。学习方先完成分析和规则注册，再运行：

```sh
agentfactory template-rule-freeze -db learning.sqlite -artifacts learning-cas \
  -rules 'example@measured,example@layout' -out production.sqlite
```

此命令会重放每个指定版本的学习证据，核验规则的类型和内容，仅导出指定的规则。新库不能覆盖已有文件。成功输出的 JSON 含 `release_sha256`，请通过可信配置单独交给制作端。未规范序列化的行、带目标素材的 observed-window 规则、实验性的连续性规则不能静默导出。

制作端只读使用发布库，输入新口播和本次批准的素材。调用原有 `video-produce` 时添加：

```text
-template-rule-db production.sqlite
-template-rule example@measured
-frozen-template-sha256 <可信配置中的 release_sha256>
```

其他参数按原生产流程选择。`-author-project` 默认只把新导演稿写入运行目录的 `video-projects.sqlite`，恢复运行沿用原工作流目录。也可显式指定 `-project-db`，恢复时沿用同一路径。读回已登记的 `-project` 或用 `hyperframes-inspect` / `hyperframes-render` 重放该项目时，额外传 `-project-db <目标项目库>`。不能把项目写回发布库或发布库的别名。

导出库不含参考片、视觉评审原文、时间窗口序列、图像或音频样本、历史项目或验收答案。规则内保留不可反查原文的证据散列、观测编号等出处信息；目标端没有取得这些证据的权限。规则版本、精确 YAML 字节、类型散列、节奏聚合和交给渲染器的配置都被同一个外部 SHA-256 固定。修改任一项会导致拒绝，而不是回读原片。

学习只负责规则的依据；制作仍必须验证新口播、字幕、材料来源与项目，评审仍需看候选画面。这项隔离证明的是「换口播时不用再看模板」，不是宣称模板的审美已经学全。

## 可复现的公开 SQLite 示例

此示例用于确认本机能初始化 Studio、从冻结规则库加载规则。两者是**不同的库**：`studio.sqlite` 保存 Studio 的媒体、任务和队列；`rules.sqlite` 保存制作端只读的模板规则。不要用后者覆盖前者，也不要把规则行手工插入 Studio 伪造“已就绪”的模板。

**1. 生成一份全合成的规则库。** 在仓库根目录执行（Go 1.25+，以下为 POSIX shell）。命令用了仓库自带的 `demo@1` 测试夹具，不读用户媒体，也不需要私有库、模型或账号：

```sh
DEMO=$(mktemp -d)
AF_SQLITE_EXAMPLE_OUT="$DEMO/frozen" go test -count=1 -v -run '^TestTemplateRuleRegistrationAndProductionResolve$/^frozen_library_separates_learning_and_production$' .
cat "$DEMO/frozen/release.sha256"
```

请使用**绝对路径且尚不存在**的输出目录；重复运行时新建目录，不覆盖旧库。成功后得到 `frozen/rules.sqlite` 和 `frozen/release.sha256`。示例走真实的 `template-rule-register`、`template-rule-freeze` 和制作侧解析入口；会在空目标 CAS 中加载 `demo@1`，并测试错误版本、错误发布摘要和篡改的规则会被拒绝。输出的 pin 是逻辑发布清单的 SHA-256，不是 SQLite 文件散列。测试中故意改坏的副本不会导出。

**2. 初始化空的 Studio。** 在同一终端运行：

```sh
go run ./cmd/video-studio -port 0 -data "$DEMO/studio"
```

打开日志里的回环地址，即可看到空工作台。用 Ctrl+C 正常停止后，查看 `$DEMO/studio/studio.sqlite`。它由 Studio 自己加载内嵌的 `catalog.sql` 并启动 StepHarbor 时生成，无需单独执行 SQL 迁移脚本。安装了 Python 3 时还可只读核对：

```sh
python3 - "$DEMO/studio/studio.sqlite" <<'PYSQL'
import sqlite3, sys
from pathlib import Path
with sqlite3.connect(Path(sys.argv[1]).as_uri() + "?mode=ro", uri=True) as db:
    print("schema:", db.execute("SELECT max(version) FROM studio_schema").fetchone()[0])
    print("projects:", db.execute("SELECT count(*) FROM studio_projects").fetchone()[0])
PYSQL
```

新数据目录预期为 `schema: 1`、`projects: 0`。这条路径不会上传素材、创建订单、向 Studio 目录导入模板或生成 MP4；真实学习及制作请按[工作台手册](../cmd/video-studio/README.md)操作。不要提交运行目录、数据库或 WAL/SHM 旁文件。
