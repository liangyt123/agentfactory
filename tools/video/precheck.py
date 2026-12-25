"""Direct host functions for AI screening. No approval or playback credentials."""
import json
import secrets
from pathlib import Path
from final_pull import private_write
from release_verified import checksum
from review_scope import scope


class Precheck:
    def __init__(self, root, cfg):
        self.root = Path(root).resolve(strict=True)
        if self.root.name != "run" or self.root.parent.parent != Path(cfg["private"]).resolve():
            raise ValueError("unknown trial")
        self.cfg = cfg

    def call(self, name, args):
        root = self.root
        state = json.loads((root/"trial.json").read_bytes())
        if state["status"] != "pending_review":
            raise ValueError("not pending")
        pin = checksum(root/"review.mp4")
        if self.cfg["reference_sha256"] != state["reference_sha256"]:
            raise ValueError("wrong template")
        data = json.loads((root/"scope.json").read_bytes())
        rows = scope(root, dict(sha=pin, ms=data["shots"][-1][1]))
        ticket = root/"precheck-request.json"
        report = root/"precheck-result.json"
        from template_direction import review_plan, validate_notes, AXES
        from portrait_recut import review, check_motion, still_reported
        portrait = "portrait" in data or bool(self.cfg.get("profile"))
        legacy = portrait and "portrait" not in data
        plan = (review(data, self.cfg) if portrait and not legacy
                else None if legacy else review_plan(data, self.cfg))
        bound = dict(sha256=pin, scope_sha256=state["scope_sha256"],
                     reference_sha256=state["reference_sha256"])
        if name == "video_precheck_next" and not ticket.exists():
            try:
                private_write(ticket, dict(**bound, nonce=secrets.token_hex(24)))
            except FileExistsError:
                pass
        req = json.loads(ticket.read_bytes())
        if any(req[k]!=v for k,v in bound.items()):
            raise ValueError("stale request")
        if legacy:
            if name != "video_precheck_next":
                raise ValueError("legacy portrait requires new render")
            return dict(status="needs_revision", request=req, findings=[
                dict(ms=0, observed="旧版未绑定逐镜素材、运动证据及母版对照",
                     fix="按新模板规则重新规划，不得复用旧初审结论")])
        if portrait and not plan["coverage"]["ok"]:
            # A template shortfall needs more vetted source material, not a blind retry.
            if name!="video_precheck_next":
                raise ValueError("footage required")
            return dict(status="needs_revision",request=req,requires_assets=True,
                        coverage=plan["coverage"],findings=[dict(ms=0,
                        observed="真实分屏与圆窗素材时长未达到模板下限",
                        fix="按口播补充已审核动态素材，不能用图解或静图凑比例")])
        from portrait_director import AXES as DIRECTOR_AXES,verify_director
        director=plan.get("director") if portrait else None
        if portrait and plan.get("inputs") and not director:
            if name!="video_precheck_next":
                raise ValueError("missing director report")
            return dict(status="needs_revision",requires_assets=True,request=req,
                        findings=[dict(ms=0,observed="旧版缺少导演证据",fix="重新检查素材、配乐及分镜")])
        av_axes = []
        if portrait and plan.get("av_events"):
            from portrait_av import timeline
            if not plan.get("mix_sha256") or timeline(self.cfg,plan["shots"])!=plan["av_events"]:
                raise ValueError("stale audio timeline")
            av_axes = ["sfx_density","subtitle_sync","effect_sync","motion_style","pace"]
        director_axes=list(DIRECTOR_AXES)
        if director and plan.get("visual_budget"):
            director_axes.extend(["whole_film_rhythm","layout_balance"])
        checks = []
        if portrait and plan.get("revision",0):
            checks = [f for shot in plan["shots"] for f in shot.get("repairs",[])]
            if not checks:
                raise ValueError("missing original repair findings")
        if name == "video_precheck_next":
            if report.exists():
                result = json.loads(report.read_bytes())
                if result["request"] != req:
                    raise ValueError("stale report")
                if result["status"] == "pending_full_review":
                    if portrait:
                        if director and verify_director(plan,result):
                            raise ValueError("stale director evidence")
                        if av_axes and validate_notes(plan,result.get("av_review"),av_axes):
                            raise ValueError("stale AV evidence")
                        if check_motion(plan,result.get("motion")) or validate_notes(plan,result["comparisons"]):
                            raise ValueError("stale review evidence")
                    if still_reported(result["observations"]):
                        return dict(result,status="needs_revision",findings=[
                            dict(ms=0,observed="旧初审含静图推拉",fix="更换动态素材并重新送审")])
                return result
            if plan:
                return dict(status="precheck",request=req,shots=rows["shots"],captions=rows["semantics"],
                            direction=plan, axes=AXES, director_axes=director_axes if director else [],
                            director_policy="逐镜检查素材自带水印、来源、署名、草稿和调试字样，发现则记录时间码并退回换素材或删除叠字。逐镜 director_shots 提交 shot、ms、claim 口播主张、visible 实际动作、reason 画面依据、ok 和退回 fix。图解需展示动作过程。director_axes 按 comparisons 双时间码提交，核对音乐情绪、推进曲线、口播避让和视觉重复。混音指标不能代替听辨。全片规划需核对开场、中段和结尾的节奏及布局分布，禁止用预算分代替审美判断。", av_axes=av_axes,
                            av_policy="逐项提交 av_review，使用与 comparisons 相同的镜头和双时间码，核对音效密度、字幕与语义重音、声画落点、动态质感和节奏。", repair_checks=checks,
                            repair_policy="逐项复核原意见，按顺序返回 rechecks 数组，每项含原 ms、ok 布尔值、observed 具体观察。未解决项须列入 findings。",
                            motion_policy=("逐镜提交 motion 数组，每项含 shot、ms、observed、motion。"
                                "主体真实运动 subject，真人 speaker，信息动画 animation。"
                                "静图推拉、只有镜头移动或无法确定时填 reject，必须返工。"
                                if portrait else None))
            return dict(status="precheck", request=req, shots=rows["shots"], captions=rows["semantics"])
        if name != "video_precheck_submit" or args["nonce"] != req["nonce"]:
            raise ValueError("unknown or stale call")
        findings = args["findings"]
        if not isinstance(findings,list):
            raise ValueError("invalid findings")
        notes = args.get("observations", {})
        comparisons = args.get("comparisons", {})
        motion = args.get("motion")
        if not findings and still_reported([notes, comparisons, motion]):
            hits = [r["start"] for r in rows["shots"] if isinstance(notes,dict)
                    and still_reported(notes.get(r["id"]))]
            for records in (motion, list(comparisons.values()) if isinstance(comparisons,dict) else []):
                if isinstance(records,list):
                    hits.extend(r["ms"] for r in records if isinstance(r,dict)
                                and type(r.get("ms")) is int and still_reported(r))
            if not hits and portrait:
                hits = [s["start"] for s in plan["shots"] if s.get("asset")]
            findings = [dict(ms=t, observed="审核记录报告静图推拉",
                             fix="替换静图推拉并重新提交逐镜证据") for t in sorted(set(hits or [0]))]
        if plan and not findings:
            if portrait:
                findings = check_motion(plan,motion)
            if not findings:
                findings = validate_notes(plan, comparisons)
        av_review=args.get("av_review",{})
        if av_axes and not findings:
            findings=validate_notes(plan,av_review,av_axes)
        if director and not findings:
            findings=verify_director(plan,args)
        if not findings:
            required = {r["id"] for r in rows["shots"]+rows["semantics"]} | {"template","audio","transitions"}
            if (not isinstance(notes,dict) or set(notes)!=required or
                    not all(isinstance(v,str) and v.strip() for v in notes.values())):
                raise ValueError("incomplete observations")
        for f in findings:
            if (type(f["ms"]) is not int or not 0 <= f["ms"] < rows["shots"][-1]["end"]
                    or not all(isinstance(f[k],str) and f[k].strip() for k in ("observed","fix"))):
                raise ValueError("invalid finding")
        rechecks = args.get("rechecks", [])
        if not isinstance(rechecks,list) or len(rechecks)!=len(checks):
            raise ValueError("repair verification required")
        for old, item in zip(checks,rechecks):
            if (not isinstance(item,dict) or item.get("ms")!=old["ms"]
                    or type(item.get("ok")) is not bool
                    or not isinstance(item.get("observed"),str) or len(item["observed"].strip())<6
                    or (not item["ok"] and not any(f["ms"]==old["ms"] for f in findings))):
                raise ValueError("invalid repair verification")
        result = dict(request=req,director_shots=args.get("director_shots"),
                      director_axes=args.get("director_axes"),av_review=av_review,rechecks=rechecks,motion=motion,comparisons=comparisons,status="needs_revision" if findings else "pending_full_review",observations=notes,evidence="sampled_av",findings=findings)
        private_write(report,result)
        return result
