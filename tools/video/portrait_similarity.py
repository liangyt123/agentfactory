"""Descriptive template comparison. Independent of publication approval."""
from collections import defaultdict
from statistics import median
import json
from pathlib import Path

LABELS=dict(host="真人全屏",full_scene="场景全屏",circle="圆窗",paper="浅色卡",
            dark="深色卡",split="实拍分屏",diagram_host="图解配真人",photo_frame="相框")
AXES=dict(whole_film_rhythm="全片节奏",layout_balance="布局平衡",composition="构图",motion="主体运动",story="叙事",assets="素材",
          transitions="转场",speech="口播",mix="混音",numbers="数字层级",
          sfx_density="音效密度",subtitle_sync="字幕重音",effect_sync="声画同步",
          motion_style="动效风格",pace="节奏",music_mood="音乐情绪",
          music_curve="音乐推进",music_ducking="人声避让",visual_diversity="镜头多样性")


def compare(profile,plan,screen):
    from template_direction import digest
    if plan["profile"]!=digest(profile) or profile["pin"]!=plan["pin"]:
        raise ValueError("wrong comparison reference")
    spans=defaultdict(list)
    for s in plan["shots"]:
        stop=s.get("return_to_host",s["end"])
        spans[s["layout"]].append(stop-s["start"])
        if stop<s["end"]:
            spans["host"].append(s["end"]-stop)
    total=plan["shots"][-1]["end"]
    ref={k:v for k,v in profile["layouts"].items() if k!="platform_end"}
    unit="seconds" if all("seconds" in v for v in ref.values()) else "pct"
    weight=sum(v[unit] for v in ref.values())
    seconds=weight if unit=="seconds" else None
    layouts=[]
    for k in sorted(set(ref)|set(spans)):
        baseline=ref.get(k,{})
        a=100*baseline.get(unit,0)/weight
        b=100*sum(spans[k])/total
        layouts.append(dict(layout=k,reference=a,candidate=b,delta_pp=b-a,
                            reference_ms=baseline.get("median_ms"),
                            candidate_ms=median(spans[k]) if spans[k] else None))
    axes={}
    for key in ("comparisons","av_review","director_axes","layer_review"):
        axes.update(screen.get(key) or {})
    audio={}
    for key in ("reference","candidate"):
        curve=plan.get("director",{}).get(key,{}).get("curve",[])
        if curve:
            audio[key]={k:median(row[k] for row in curve) for k in ("rms_db","bass_share")}
    return dict(layouts=layouts,overlap_pct=sum(min(v["reference"],v["candidate"]) for v in layouts),
                audio=audio,axes=axes,findings=screen.get("findings",[]),
                reference_seconds=seconds,seconds=total/1000)


def report(root,state,plan,screen,cfg):
    from final_pull import private_write
    path=root/"template-similarity.json"
    data=compare(json.loads(Path(cfg["profile"]).read_bytes()),plan,screen)
    data.update(sha256=state["sha256"],reference_sha256=plan["pin"],scope_sha256=state["scope_sha256"],
                status=screen["status"],evidence=screen["evidence"],release=False)
    try:
        private_write(path,data)
    except FileExistsError:
        if json.loads(path.read_bytes())!=data:
            raise ValueError("stale template comparison")
    return data


def markdown(d):
    duration=f"{d['reference_seconds']:.2f} 秒" if d["reference_seconds"] else "时长未知"
    out=["# 竖屏审片版与母版对照",
         "",f"审片版 {d['seconds']:.3f} 秒，母版有效画面 {duration}。母版剔除平台尾页，按有效时长重新归一化。",
         "",f"**布局时长分布重合度 {d['overlap_pct']:.1f}%**。逐类取两版时长占比的较小值再求和。此数只描述构图时间分配，不能代表整片审美或验收通过率。",
         "", "## 仍需人工判断",""]
    for f in d["findings"]:
        out.append(f"- {f['ms']/1000:.2f} 秒，{f['observed']}。建议{f['fix']}。")
    if not d["findings"]:
        out.append("当前记录没有退回项，仍需人工审片。")
    out+=["","## 画面结构与停留时长","","|布局|母版占比|审片版占比|差值（百分点）|母版中位秒数|审片版中位秒数|",
          "|---|---:|---:|---:|---:|---:|"]
    def sec(n):
        return f"{n/1000:.2f}" if n else "—"
    for x in sorted(d["layouts"],key=lambda x:-abs(x["delta_pp"])):
        out.append(f'|{LABELS.get(x["layout"],x["layout"])}|{x["reference"]:.1f}%|{x["candidate"]:.1f}%|{x["delta_pp"]:+.1f}|{sec(x["reference_ms"])}|{sec(x["candidate_ms"])}|')
    out+=["","母版为降采样分段估计，审片版为编排时间线，已拆分卡片转回真人部分。镜头内部动作不计为新镜头。","",
          "## 音频实测",""]
    for key,name in [("reference","母版"),("candidate","审片版")]:
        a=d["audio"].get(key)
        if a:
            out.append(f'- {name}混音 RMS 中位值 {a["rms_db"]:.1f} dBFS，低频能量占比中位值 {a["bass_share"]:.1%}。')
    out+=["","按六秒窗口统计，包含人声和音效。未独立测得母版 BGM 响度、节拍或压低量。","",
          "## 抽样对照记录","","时间单位为秒。观察来自所列片段，不能代替连续视听终审。未提供证据的项目保留为空缺。","",
          "|维度|母版|审片版|局部观察|","|---|---:|---:|---|"]
    labels=dict(shot="主镜头",transition="转场",camera="运镜",layout="布局",subtitle="字幕",
                effect="特效",animation="动画",sfx="音效",bgm="配乐",voice="口播重音",narrative="叙事")
    extra={k:"·".join(labels.get(x,x) for x in k.split("_")[1:]) for k in d["axes"]
           if k.startswith(("layer_","sync_"))}
    for k,name in {**AXES,**extra}.items():
        r=d["axes"].get(k)
        if r and isinstance(r.get("reference_ms"),int) and isinstance(r.get("ms"),int):
            out.append(f'|{name}|{r["reference_ms"]/1000:.2f}|{r["ms"]/1000:.2f}|{str(r.get("observed","")).replace("|","／")}|')
        else:
            out.append(f"|{name}|—|—|未核验|")
    return "\n".join(out)+"\n"
