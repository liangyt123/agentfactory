from contextlib import closing
from unittest import TestCase
from portrait_layers import measure,validate,compile_rules,axes
from template_direction import validate_notes


class LayerTest(TestCase):
    def setUp(self):
        events=[[k,i,i+2,"event",k] for k,i in [
            ("voice",10),("subtitle",8),("sfx",12),("voice",70),("subtitle",72),("sfx",97)]]
        self.m=measure(events,[dict(start_ms=0,end_ms=2000),dict(start_ms=2000,end_ms=4000)],["host","dark"])
        self.t=dict(digest="pin",stats=self.m["stats"],pairs={k:v["offset_frames"] for k,v in self.m["pairs"].items()})
        self.d=dict(digest="pin",narrative="test narrative",
                    layers={k:dict(state="observed" if v else "absent",rule="test rule") for k,v in self.m["tracks"].items()},
                    relations={k:dict(state="linked" if k=="voice_subtitle" else "coincidence",
                                      rule="test relation",matches=[0]) for k in self.t["pairs"]})

    def test_signed_offsets_and_review(self):
        validate(self.d,self.t)
        self.assertEqual(self.t["pairs"]["voice_sfx"]["count"],1)
        self.assertEqual(self.t["pairs"]["voice_subtitle"]["median"],0)
        model=compile_rules(self.m,self.d)
        self.assertEqual(list(model["relations"]),["voice_subtitle"])
        self.assertEqual(model["relations"]["voice_subtitle"]["offset_frames"]["median"],-2)
        plan=dict(layer_model=model,shots=[dict(start=0,end=2000,example=dict(start=0,end=2000))])
        keys=axes(plan)
        notes={k:dict(shot=0,ms=50,reference_ms=50,observed="test evidence "+k,ok=True) for k in keys}
        notes["sync_voice_subtitle"].update(ok=False,fix="retime")
        self.assertEqual(validate_notes(plan,notes,keys)[0]["axis"],"sync_voice_subtitle")
        del notes["layer_shot"]
        with self.assertRaises(ValueError):
            validate_notes(plan,notes,keys)

    def test_bad_binding(self):
        self.d["relations"]["voice_subtitle"]["matches"]=[99]
        with self.assertRaises(ValueError):
            validate(self.d,self.t)
        with self.assertRaises(ValueError):
            validate(dict(self.d,layers={}),self.t)

    def test_retime_only_stable_anchored_effect(self):
        from portrait_layers import align_effects
        event=dict(ms=0,end=1200,at=380,anchor=400,effect="tap")
        summary=dict(count=2,min=1,max=3,median=2)
        model=dict(relations=dict(voice_sfx=dict(offset_frames=summary)))
        align_effects([event],model)
        self.assertEqual(event["at"],380)
        summary["count"]=3
        align_effects([event],model)
        self.assertEqual(event["at"],467)
        self.assertTrue(event["onset_sync"])

    def test_screen_requires_layers_and_rejects_mismatch(self):
        from test_portrait import Portrait
        from portrait_recut import plan
        from trial_review import review_payload
        import json
        case=Portrait()
        case.setUp()
        self.addCleanup(case.doCleanups)
        file=case.path/"p.json"
        model=compile_rules(self.m,self.d)
        file.write_text(json.dumps(dict(json.loads(file.read_bytes()),layer_model=model)))
        case.scope["portrait"]=plan(case.cfg,2000)
        case.movie.write_bytes(b"new layer case")
        from release_verified import checksum
        case.scope["sha256"]=checksum(case.movie)
        case.save()
        task=review_payload(case.screen.call("video_precheck_next",{}))
        self.assertEqual(task["direction"]["layer_model"],model)
        answer=case.args()
        with self.assertRaisesRegex(ValueError,"dimensions"):
            case.submit(answer)
        sample=next(iter(answer["comparisons"].values()))
        notes={k:dict(sample,observed="paired fixture "+k) for k in task["layer_axes"]}
        notes["layer_subtitle"].update(ok=False,fix="change contrast")
        answer["layer_review"]=notes
        self.assertEqual(case.submit(answer),"needs_revision")

    def test_live_and_cached_contradiction(self):
        from test_portrait import Portrait
        import json
        for cached in (False,True):
            case=Portrait()
            case.setUp()
            self.addCleanup(case.doCleanups)
            answer=case.args()
            issue=dict(layer_camera=dict(ms=440,ok=True,observed="当前镜头只有静图推拉，没有主体动作"))
            if cached:
                self.assertEqual(case.submit(answer),"pending_full_review")
                report=case.screen.root/"precheck-result.json"
                report.write_text(json.dumps(dict(json.loads(report.read_bytes()),layer_review=issue)))
            else:
                self.assertEqual(case.submit(dict(answer,layer_review=issue)),"needs_revision")
            verdict=case.screen.call("video_precheck_next",{})
            self.assertEqual(verdict["status"],"needs_revision")
            self.assertEqual(verdict["findings"][0]["ms"],440)

    def test_coverage_and_joins(self):
        from precheck import coverage_checks, join_times
        plan=dict(inputs=dict(cuts=[[0,20],[20,30],[45,75]]),
                  shots=[dict(start=i,end=i+1000,example=dict(start=0,end=1000)) for i in (0,1000)])
        self.assertEqual(join_times(plan),[1000])
        row=dict(shot=0,ms=300,reference_ms=200,observed="first fixture observation",ok=True)
        answer=dict(layer_review=dict(layer_camera=row))
        with self.assertRaisesRegex(ValueError,"coverage"):
            coverage_checks(plan,["layer_camera"],answer)
        answer["layer_passes"]=[dict(row,axis="layer_camera",shot=1,ms=1200,observed="second fixture observation")]
        with self.assertRaisesRegex(ValueError,"join"):
            coverage_checks(plan,["layer_camera"],answer)
        answer["join_review"]=[dict(ms=1000,ok=False,observed="fixture clipped word")]
        self.assertEqual(coverage_checks(plan,["layer_camera"],answer)[0]["axis"],"speech_join")

    def test_learned_entrance_reaches_html(self):
        from portrait_hf import compile_html
        from portrait_layers import entrance_sources
        model=self.m
        source=model["tracks"]["subtitle"][0]
        rule=dict(target="caption",layout="host",frames=2,event=source["id"],rise_px=-11,ease="sine.out")
        self.d["entrances"]=[rule]
        self.t["sources"]=entrance_sources(model)
        validate(self.d,self.t)
        shot=dict(layout="host",start=0,end=1000,cues=[[0,1000,"测试文字"]],word_anchors={"0":["文字",400]})
        plan=dict(shots=[shot],layer_model=compile_rules(model,self.d))
        html,tracks=compile_html(plan,(720,1280),30)
        self.assertEqual([r["entrance"]["y"] for r in tracks if "entrance" in r],[-11])
        self.assertIn("sine.out",html)
        shot["render_style"]=dict(rise_px=0)
        self.assertNotIn("sine.out",compile_html(plan,(720,1280),30)[0])
        rule["ease"]="invalid"
        with self.assertRaises(ValueError):
            validate(self.d,self.t)

    def test_source_join_repair_and_relisten(self):
        from portrait_input import check_joins
        from release_verified import checksum
        from unittest.mock import patch
        from pathlib import Path
        from tempfile import TemporaryDirectory
        calls=[]
        def host(q):
            calls.append(q["purpose"])
            if q["purpose"]=="narration_join_review":
                result=[dict(ms=q["task"]["join_times"][0],ok=len(calls)>1,observed="fixture speech join")]
            else:
                result=dict(cuts=[[0,16],[21,35]],captions=[[0,1000,"测试"]])
            return dict(nonce=q["nonce"],result=result)
        with TemporaryDirectory() as tmp,patch("portrait_input.cut_audio",side_effect=lambda src,cuts,out:out.write_bytes(b"fixture")):
            src=Path(tmp)/"input"
            src.write_bytes(b"fixture")
            cfg=dict(private=tmp,_portrait_host=host)
            cuts,_,_=check_joins(cfg,src,dict(sha256=checksum(src),frames=35,manuscript="",instruction="test"),
                                [[0,15],[20,35]],[[0,1000,"测试"]])
            self.assertEqual(cuts[0][1],16)
            self.assertEqual(calls,["narration_join_review","narration_join_repair","narration_join_review"])

    def test_native_entrance(self):
        from unittest.mock import patch
        from test_portrait import Portrait
        from portrait_trial import produce
        import json,sqlite3
        from pathlib import Path
        def render(cfg,**kwargs):
            profile=Path(cfg["profile"])
            content=json.loads(profile.read_bytes())
            with closing(sqlite3.connect(profile.with_suffix(".sqlite"))) as db,db:
                db.execute("delete from segments where layout!='host'")
            content["layouts"]={"host":content["layouts"]["host"]}
            content["layer_model"]=dict(stats={"subtitle":{}},relations={},entrances=[
                dict(layout="host",event=0,target="caption",frames=5,rise_px=12,ease="sine.out")])
            profile.write_text(json.dumps(content))
            task=produce(cfg,**kwargs)
            if cfg.get("require_music"):
                return task
            tracks=task["direction"]["composition"]["tracks"]
            self.assertTrue(any(t.get("entrance",{}).get("ease")=="sine.out" for t in tracks))
            return task
        case=Portrait()
        case.setUp()
        self.addCleanup(case.doCleanups)
        with patch("portrait_trial.produce",side_effect=render):
            case.test_real_native_render()
