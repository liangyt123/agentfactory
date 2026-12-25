"""Descriptive template comparison. Independent of publication approval."""
from collections import defaultdict
from statistics import median
import json
from pathlib import Path
from portrait_dimensions import AXES as REGISTERED, active, CHECKS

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
    result=dict(layouts=layouts,overlap_pct=sum(min(v["reference"],v["candidate"]) for v in layouts),
                audio=audio,axes=axes,findings=screen.get("findings",[]),
                reference_seconds=seconds,seconds=total/1000)


    model=profile.get("layer_model") or {}
    if "registry" in model:
        if model!=plan.get("layer_model"):
            raise ValueError("wrong comparison layer model")
        result.update(dimension_registry=model["registry"],dimensions=coverage(model,plan,screen))
        if profile.get("special_checks"):
            result["special_checks"]=special_coverage(plan,screen)
    return result


def special_coverage(plan,screen):
    from precheck import join_times,coverage_checks
    from portrait_recut import check_motion
    from portrait_director import verify_director
    from template_direction import validate_notes
    shots=len(plan["shots"])
    director=bool(plan.get("director") or plan.get("inputs"))
    checks={
        "motion":(shots,lambda:check_motion(plan,screen.get("motion"))),
        "speech_join":(len(join_times(plan)),lambda:coverage_checks(plan,[],screen)),
        "visual_semantics":(shots if director else 0,lambda:verify_director(plan,screen)),
        "music_ducking":(int(director),lambda:validate_notes(plan,
            {"music_ducking":screen["director_axes"]["music_ducking"]},["music_ducking"])),
    }
    result={}
    for k,(count,validate) in checks.items():
        status="incomplete" if count else "not_applicable"
        if count:
            try:
                issues=validate()
                status="rejected" if any(f.get("axis",k)==k for f in issues) else "passed"
            except (ValueError,TypeError,KeyError,AttributeError):
                pass
        if any(f.get("axis")==k for f in screen.get("findings",[])):
            status="rejected"
        result[k]=dict(label=CHECKS[k]["label"],unit=CHECKS[k]["unit"],required=count,status=status)
    return result


def coverage(model,plan,screen):
    from template_direction import validate_notes
    required=set(active(model))
    records=defaultdict(dict)
    rejected={f.get("axis") for f in screen.get("findings",[])}
    seen=set()
    rows=list((screen.get("layer_review") or {}).items())
    rows.extend((r.get("axis"),r) for r in screen.get("layer_passes") or [] if isinstance(r,dict))
    for axis,row in rows:
        if not isinstance(axis,str) or axis not in required:
            continue
        try:
            failed=validate_notes(plan,{axis:row},[axis])
        except (ValueError,TypeError,KeyError):
            rejected.add(axis)
            continue
        text=row["observed"].strip()
        if row["shot"] in records[axis] or text in seen:
            rejected.add(axis)
            continue
        seen.add(text)
        records[axis][row["shot"]]=bool(failed)
    result={}
    for axis,d in REGISTERED.items():
        k=d["id"]
        state=model["relation_states"].get(k,"observed")
        if k in model["stats"] and k not in model["rules"]:
            state="absent"
        count=len(plan["shots"]) if axis in required else 0
        reviewed=len(records[axis])
        failed=sum(records[axis].values())
        status=("rejected" if failed or axis in rejected else "not_applicable" if not count
                else "incomplete" if reviewed<count else "passed")
        result[axis]=dict(label=d["label"],state=state,required=count,reviewed=reviewed,
                          failed=failed,status=status)
    return result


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
    extra={k:REGISTERED[k]["label"] for k in d["axes"] if k in REGISTERED}
    for k,name in {**AXES,**extra}.items():
        r=d["axes"].get(k)
        if r and isinstance(r.get("reference_ms"),int) and isinstance(r.get("ms"),int):
            out.append(f'|{name}|{r["reference_ms"]/1000:.2f}|{r["ms"]/1000:.2f}|{str(r.get("observed","")).replace("|","／")}|')
        else:
            out.append(f"|{name}|—|—|未核验|")
    if d.get("dimensions"):
        names=dict(observed="已观察",absent="母版未出现",linked="已确认关联",no_match="无匹配",
                   coincidence="巧合",insufficient="证据不足",not_applicable="不适用",
                   incomplete="漏审",rejected="退回",passed="通过")
        out+=["","## 逐镜审核覆盖","","逐项结果不代表整片获准发布。","","|维度|母版状态|已审 / 应审镜头|结果|","|---|---|---:|---|"]
        for r in d["dimensions"].values():
            out.append(f'|{r["label"]}|{names[r["state"]]}|{r["reviewed"]} / {r["required"]}|{names[r["status"]]}|')
        if d.get("special_checks"):
            out+=["","## 专项审核","","|专项|应审范围|结果|","|---|---|---|"]
            for r in d["special_checks"].values():
                out.append(f'|{r["label"]}|{r["required"]} 个{r["unit"]}|{names[r["status"]]}|')
    return "\n".join(out)+"\n"
