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
