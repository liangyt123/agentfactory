---
name: agentfactory-video-storyboard
description: Turn approved AgentFactory narration, rhythm and visual assets into a typed storyboard. Use when shot slots are ready or a signed-off scene needs a bounded revision; do not source assets, change the clock or perform delivery review.
---

Use the current runtime request and its reviewed_paragraph_visual_plan when present. For YAML projects this is the generated, validated handoff from the stored YAML plus the locked assets; do not author or replace it here. Preserve each accepted viewer goal across slots, using actual staged assets and word evidence. A required progression must use the same approved exhibit throughout the required span; one unrelated insert or a presenter-only slot cannot replace it. [Rhythm](../agentfactory-video-rhythm/SKILL.md) supplies when to hold, advance or switch; [assets](../agentfactory-video-assets/SKILL.md) supplies what may be shown and when. Neither authorizes extra claims or changes host-owned spans.

Read only the selected director contract: [v2](references/audience-director.v2.md) for `-director-skill`, [v1](references/audience-director.v1.md) for the existing legacy fixed-rule route. Return one typed design per assigned slot. Describe the relationship visually without duplicating the full caption. Keep the speaker and caption safe areas clear. If a required exhibit lacks material, legal read time, carry or renderer support, stop before scene selection and route back to the responsible stage. Empty layers are valid only for intentionally presenter-led or optional slots.

Use `agentfactory decision-submit` for an issued file handoff, with its exact request hash. On a revision, do not reuse a response for a different rule, provider, asset set or prompt, adjust an approved word boundary, or re-plan unaffected scenes. A validated storyboard is not a rendered or editorially approved video.

For a coverage-bound project, preserve the director's anchored coverage IDs and the required channel. The program independently derives each receipt from the actual compiled subtitle or image and scene interval; a listed ID alone does not satisfy coverage.

For each YAML handoff, realize the named retained layer, trigger word or cue,
first visual change, and outgoing clear frame in the actual storyboard. In an
existing bound inset progression keep the same exhibit backdrop, subject and
presenter composition while changing only the approved foreground state.
Do not replace its composition and call it continuous. When the subject really
changes, show the new composition or deliberately return to clear presenter
without stale evidence. A slot boundary between identical compositions is not
a hard cut; neither are an entry fade or an exiting layer that remains active.

For an explicitly selected continuous foreground ledger, follow [this evidence-surface contract](references/continuous-foreground-ledger.yaml). On a factual insert, keep the same camera, visible presenter and room before, during and after the verified numeric window. Scope the scrim to the foreground copy; never cut the speaker into a top half or reserve an empty dark panel during a proof gap. Only decorative cues may animate at a word-bound reveal, not facts or their required reading time.

When an opening physical motif is required before the first native table, read
[opening-to-table acceptance](references/opening-motif-first-ledger.yaml).
Establish a sourced visible object in a coherent space, then bring in the first
table as evidence in that space. A floating image above the presenter or a
brief macro that cuts to an unrelated room does not satisfy that requirement.
Keep one presenter source clock; a visual inset cannot play its own timeline.

**Opt-in director experiment, never a production rule.** Identify the utterance's
job before borrowing a shot. A correction that first excludes an explanation
and then reveals another is not a causal question or a list with similar nouns.
In candidate director YAML only, add `narrative_candidate` with `decision`
(`match` or `reject`), `sentence_function`, source `template_sha256`,
`reference_frame_sheet_sha256`, `reference_frames` (setup, pivot, exclusive end
on the **reference** clock), and target `cue`. For a match name inclusive
`word_ids: [first,last]` from the independently approved **target** clock;
the presenter moment's `spoken_anchor` must match those words. Keep its material
proof `not_applicable`: the optional candidate-only `presenter_reveal` uses
the existing reading-window fields (word clock, same-scene exit); it is
typography, not a new photo or exhibit. If the turn is the first word in
a new cue, name the immediately preceding nonoverlapping `setup_cue` in both
the candidate and the pinned basis. For a nonmatch or insufficient timing, retain presenter and subtitles;
omit word IDs, don't invent emphasis. Missing required evidence is a blocker.

Review with the existing `video-frame-proof` command, adding
`-candidate-director-yaml PROJECT -candidate-target APPROVED_TARGET`.
Before generation the evaluator pins an independent frame contract with a
`director_candidate_basis`: the reference/target evidence fields above,
`study_sha256` and `target_sha256` (not the author's decision). Keep the
independently observed reference sheet beside the contract as its SHA-256
plus `.png`. The `candidate_without_reveal` absence case spans setup (or same cue) start to
word onset, including any silent gap (whole cue on rejection); `candidate_stable_reveal` must use the
same ROI/witness and cover all stable frames. Don't derive these witnesses
or the expected narrative function from the candidate. A pass measures this
one window, not general style quality. See the [synthetic positive and negative cases](references/sentence-function-candidates.yaml). No automatic admission or promotion.

### Opt-in whole-film beat handoff

When the caller supplies a validated planning projection of prelocked
[whole-film beats](../../../docs/template-frame-proof.md#整片风格连续性仅供独立复验),
read the early, middle and late beat sequence **before** designing the assigned
slots. Use its sentence purpose, reference role, shared composition family,
visual obligation (or explicit presenter-only reason), and enter/release
anchors. Do not read or change the independent verifier's masks, expected
results, measurements or thresholds. This opt-in handoff does not add fields
to the current typed slot response or change the default route.

- Check how the same rhetorical role was handled in other chapters before assigning its visual treatment. A required parallel list uses one stable stage and reveals each named item as it is spoken. A related cause and effect stay in one visual system, with the next state entering only at its supported cue. Do not turn either beat into generic text on the presenter or add an unsupported claim just to repeat a reference effect.
- Keep a presenter-only beat intentional. On a return, protect the whole crown and preserve visible hair and margin; if the approved source evidence marks a distracting hand action, use a supported clean return or continuous diegetic cover in that interval. Preserve speech, source-preserving performance and the approved boundaries.
- If the assigned beat cannot support its required action or continuity, report the unsupported role and its target interval to planning. On a bounded repair, change only the failed interval, preserving the accepted neighbors and checking both seams. Do not return success for a plan-only comparison.

## 成片文字与素材标注

- 从第一帧到片尾，只绘制对齐的口播字幕和有叙事作用的标题、关键词、数据、单位与关系。禁止把工作说明、默认页脚、审片状态、占位符、来源提示和插图类别绘入画面。按[成片文字规则](../../../videoingest/clean_overlay.yaml)检查近义表达和拆行变体。
- 分镜阶段区分原声字幕与后加文字。只允许对齐原声进入字幕轨或 caption 指令。讲者说出的同名词照录。后加文字命中时退回重写，禁止改成字幕逃避检查。保留金额条件、预测语气和必要限定。
- 合成属性、素材来源、作者、许可证和修改记录随项目保存。不要将通用配图当成现场证据。若必须在画面内披露，换用许可合适的素材或停止出片，不能隐去必需披露。
- 导出前核查分镜文字、素材内嵌文字和最终解码画面，覆盖片头、转场重叠、数据页、底栏与片尾。发现残留时修复来源并重跑。将误报与漏报加入回归用例。

## 音效跟随动作

分镜交接时一并输出可执行的音效时间线。切入、划线、数字揭示、对比放大和收束按叙事作用选择短扫声、轻点、落点或尾音，避免逐字打点。口播保持前景，音乐和音效分轨处理。检查有动作的四秒样片和完整成片，核对落点、混音波形、峰值、时长与人声。仅有音轨或通过原声哈希检查不能证明有音效。缺少约定音效应退回重跑，不得静默退回纯原声。明确需要纯原声时单独记录。

## 用户偏好与对比句停顿

- 定稿前按已验证的用户标识读取 [video_preferences](../../../tools/video/approved/README.md)，冻结颜色、配乐、对比停顿和版本。禁止把个人选色写成母版默认值。检查图卡底、网格、标题条、圆窗边框与标签底色。保留人物、实拍和产品原色。
- 对“不是 A，而是 B”先测原声静段，再看 A 退场到 B 入场的间隔。仅压缩有证据的长静段，保留两端发音余量。同步重排画面、字幕和音效。回看切点的人物动作，禁止只将 B 的特效提前。
- BGM 与短音效分别验收。用户启用配乐时检查独立音乐轨、口播时的音量下压与最终混音，缺失则退回。留存每次的偏好快照、裁切范围、原声与音乐证据。

## 一键审片的复用与验收

- 使用 [自动审片入口](../../../tools/video/approved/README.md) 时，模板版本与用户身份由受信配置提供。SQLite 按冻结版本和选择器保存测量值，分镜及本次检测记录留在项目库。禁止把某一条母片的响度或用户配色写成全局规则。
- 全片混音按 EBU R128 对照母片，复测编码结果及真峰。单独保存配乐、人声与音效的证据。没有母片分轨就标明独立音乐响度未知。
- 小窗按镜头多帧检测，用脸框中位数稳定裁框，脸中心目标约为窗高 47%。查看头发、眼睛、下巴与边缘余量。检测不稳应报错，不沿用其他人物的裁框。
- 对齐后比对有声区与字词时间，禁止放过整段漏转。繁简规范化放在转写后，不改写数字。低置信词、专名和半句标题单独核查。技术通过不自动获得发布资格。

## 术语与插镜回归

- 对齐后、切字幕前应用领域词库，保留原转写、替换依据和位置。仅在语境、低置信和等长条件同时满足时采用词库替换。金额、单位、数量与无依据的专名不改。字幕和强调条共用纠正结果。
- 普通强调优先完整术语，无法可靠断词时留在人物镜头。提问、否定、数字和插镜分别编排，避免把同一句话连续塞进横幅。否定词不得在缩写中丢失。
- 插镜按词义匹配已授权素材，验证文件摘要并保留出处。检查插镜渐变底板也继承用户主题，小窗使用当前镜头的稳定人脸框。记录未命中和不确定项。已参与调词的片段仅用于回归，另取新口播验证泛化。

### Semantic auto jobs

Use surrounding clauses to distinguish questions, contrasts, metrics and explanations. Avoid repeating a whole caption as a title. Recheck line widths after local reflow.
