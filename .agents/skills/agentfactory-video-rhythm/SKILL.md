---
name: agentfactory-video-rhythm
description: Plan or diagnose picture rhythm in narrated AgentFactory videos. Use after source wording and timing are available and before choosing shots, or when a rendered passage feels flat, rushed or broken. This skill does not authorize assets, edit subtitles, or replace delivery review.
---

Read [rhythm planning](references/rhythm-plan.v1.md). For planning, use the approved target cues and available visuals, keep the subject stable but extend an actual image across cues only with an approved same-family hold. Measure dwell after the last necessary word and before permitted expiry. Check that every required progression can be read and request sourcing or a supported revised plan when it cannot.

For a rhythm review, inspect continuous playback at the original speed if available. Name the exact span, what the audience should grasp, whether the current picture helps, and the smallest useful edit. Long periods of low change are leads to inspect, not editing instructions or grounds to override a release gate. If playback, timing, or evidence is missing, report the limitation.

For the opt-in AgentFactory director, the runtime loads the referenced contract before scene selection in the existing request; return only the existing typed scene designs. Do not add a separate model call, invent clock data, or emit an extra response object.

Use the [narrative enhancement Skill](../agentfactory-video-story/SKILL.md) to judge why each visual choice matters to the intended viewer.

Same question: preserve an identifiable subject and composition, then add or
change the one element that expresses the next spoken idea. Specify the
approved cue/word that triggers the change and the end-exclusive frame when
the old layer clears. Change of subject: a deliberate hard cut or clear
presenter beat is often better than an unrelated carry. Change of caption
alone does not justify a new frame or a claimed hard cut. Check real
normal-speed phone playback around both sides; stills establish selected
states, not the quality or continuity of the handoff.

## 音效跟随动作

分镜交接时一并输出可执行的音效时间线。切入、划线、数字揭示、对比放大和收束按叙事作用选择短扫声、轻点、落点或尾音，避免逐字打点。口播保持前景，音乐和音效分轨处理。检查有动作的四秒样片和完整成片，核对落点、混音波形、峰值、时长与人声。仅有音轨或通过原声哈希检查不能证明有音效。缺少约定音效应退回重跑，不得静默退回纯原声。明确需要纯原声时单独记录。

重放已定稿项目时，保留已指定的音效表。需要从动画自动排音效时，使用 approved-project 的 audio_mode=auto，省略 effects。核对 effects.json 与最终混音，字幕不触发音效。自动推导没有落点时退回分镜检查，不能改成纯原声放行。

## 用户偏好与对比句停顿

- 定稿前按已验证的用户标识读取 [video_preferences](../../../tools/video/approved/README.md)，冻结颜色、配乐、对比停顿和版本。禁止把个人选色写成母版默认值。检查图卡底、网格、标题条、圆窗边框与标签底色。保留人物、实拍和产品原色。
- 对“不是 A，而是 B”先测原声静段，再看 A 退场到 B 入场的间隔。仅压缩有证据的长静段，保留两端发音余量。同步重排画面、字幕和音效。回看切点的人物动作，禁止只将 B 的特效提前。
- BGM 与短音效分别验收。用户启用配乐时检查独立音乐轨、口播时的音量下压与最终混音，缺失则退回。留存每次的偏好快照、裁切范围、原声与音乐证据。
