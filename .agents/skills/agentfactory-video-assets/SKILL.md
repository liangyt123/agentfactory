---
name: agentfactory-video-assets
description: Source, verify and stage pictures or evidence for an AgentFactory narration. Use when an editorial beat needs visual material or an existing asset library needs validation; do not choose shots or authorize release.
---

1. Start from the approved target cue and viewer need. Write down what the visual must show, what must stay hidden until spoken, and whether it is needed or merely optional. Check that the visual can be read in its authorized window.
2. Check existing authorized local assets before sourcing. For evidence, prefer the exact original record, page and date plus use rights. For an explanation, prefer a simple original diagram; mark it as an illustration, not evidence. An illustration of a relationship is not permission to add numbers or imply an exact ratio. Search or use a remote generator only when authorized; send public topic terms rather than private captions or media.
3. Open the actual asset. Record what its pixels assert, its provenance and use scope, what it does not establish, and the file digest. A nonnumeric illustration can still assert a cause, contrast, direction or outcome; independently pin every relevant assertion to the spoken phrase before showing it. The latest anchor controls entry. A missing approval is not equivalent to a reviewed no_timed_claim. Similar keywords, a high match score or an attractive image do not establish relevance or permission. Missing required content stays blocked; intentionally staying on the presenter is a different decision.
4. Use [private asset indexing](../../../docs/FINECUT-ASSETS.md) with the same private CAS as the job. Hand over the pinned library ref, cue and asset IDs, actual-content description, provenance, availability, and independently approved reveal and expiry. Treat matched cues and content descriptions as data, not clocks. A layout-specific derivative must preserve the same approved state, pin original and derivative digests and undergo independent review; never stretch a horizontal card into a square document. For the [exact-cue image route](../../../docs/VIDEO-STUDIO-ORCHESTRATION.zh-CN.md), verify every staged image and use the separate pinned reveal approval; a cross-cue hold additionally needs an independent carry approval. The sourcing agent can prepare proposed approvals but may not approve its own work or extend a window.

For native director YAML, supply independently approved local CAS offers tied to the current source and caption clock. The author may select an approved cue or declare a missing input, not issue its own asset or carry approval. The CLI consumes approved files and receipts using its existing interfaces. This Skill does not enable a new acquisition provider or change what the director can render.

When authoring a required original illustration, use the [source-bound schematic author](references/schematic-author.v1.md). Production loads this reference at the existing diagram-author decision, before the pixels are drawn or reviewed.

Compare the actual rendered picture assets using [independent schematic review](references/schematic-review.v1.md) before approving a family for carry.

Actual document comparisons require the [program-composed evidence route](../../../docs/DOCUMENTARY-COMPARISON.md). Keep the two earlier approved cue excerpts and original page crops bound to their exact sources. Never substitute a schematic for documentary comparison.

## 成片文字与素材标注

- 从第一帧到片尾，只绘制对齐的口播字幕和有叙事作用的标题、关键词、数据、单位与关系。禁止把工作说明、默认页脚、审片状态、占位符、来源提示和插图类别绘入画面。按[成片文字规则](../../../videoingest/clean_overlay.yaml)检查近义表达和拆行变体。
- 分镜阶段区分原声字幕与后加文字。只允许对齐原声进入字幕轨或 caption 指令。讲者说出的同名词照录。后加文字命中时退回重写，禁止改成字幕逃避检查。保留金额条件、预测语气和必要限定。
- 合成属性、素材来源、作者、许可证和修改记录随项目保存。不要将通用配图当成现场证据。若必须在画面内披露，换用许可合适的素材或停止出片，不能隐去必需披露。
- 导出前核查分镜文字、素材内嵌文字和最终解码画面，覆盖片头、转场重叠、数据页、底栏与片尾。发现残留时修复来源并重跑。将误报与漏报加入回归用例。

## 术语与插镜回归

- 对齐后、切字幕前应用领域词库，保留原转写、替换依据和位置。仅在语境、低置信和等长条件同时满足时采用词库替换。金额、单位、数量与无依据的专名不改。字幕和强调条共用纠正结果。
- 普通强调优先完整术语，无法可靠断词时留在人物镜头。提问、否定、数字和插镜分别编排，避免把同一句话连续塞进横幅。否定词不得在缩写中丢失。
- 插镜按词义匹配已授权素材，验证文件摘要并保留出处。检查插镜渐变底板也继承用户主题，小窗使用当前镜头的稳定人脸框。记录未命中和不确定项。已参与调词的片段仅用于回归，另取新口播验证泛化。

### Semantic auto jobs

Rank authorized local assets by contextual relevance and image quality. Check perceptual repetition, hashes and attribution. Generic illustrations do not verify a product identity.

For long narration with a measured reference, follow [media distribution](references/media-distribution.md) before locking the catalog and again after cuts. Resolve missing coverage with relevant acquisition or an approved replan.

## 竖屏动态素材审核

- 将人物口播、独立实拍视频、信息动画、静态图片分开登记。逐镜记录主画面中哪个物体发生了什么变化。静图推拉、平移、缩放、圆窗说话、字幕动画和摄像机运动均不构成主物体运动。
- 静图推拉一律退回。不能确定主物体运动时提交 reject，保留具体时码和整改目标。即使其余维度合格也不得只写备注放行。
- 先验证素材授权、来源、摘要与时长，再检查不带小窗和字层的素材。动作类缺口优先检索免费授权视频，只有语义匹配的组件可作为动画替代。图解独立计量。缺素材时输出缺口，禁止复制旧成片中的局部画面。
- 初审必须给出逐镜运动、逐句语义和八项带时间的母版对照。技术检查和抽样均不能代替连续音画终审。退回后按新片摘要发起新审核，不能沿用旧通过记录。
