import json
from pathlib import Path
from tempfile import TemporaryDirectory
from types import SimpleNamespace
import unittest

from check_scene_handoffs import COUNT_LABELS, SCHEMA, audit, count_frames, reconstruct, sha
from plan_scene_handoffs import freeze, geometry, select_transition

S="a"*64
N="b"*64
E="c"*64
T="d"*64
D="e"*64


def example():
    p={"schema":SCHEMA,"source_sha256":S,"narration_sha256":N,
       "segments":[{"id":"scope","frames":[0,107],"audience_goal":"Keep the established comparison basis",
                    "claim_ids":["basis"],"proposed_beat_boundaries":[0,98,107]},
                   {"id":"source","frames":[107,180],"audience_goal":"Show the next verified statistic",
                    "claim_ids":["basis"],"proposed_beat_boundaries":[107,110,180]}],
       "claims":[{"id":"basis","cue":0,"phrase":"同口径","asset_sha256":[E,T,D],
                  "claim_states":["containment_compare"]}],
       "boundaries":[{"from":"scope","to":"source","mode":"retain","reason":"Next clause still relies on the basis",
                      "frames":[105,110],"retain_claim_ids":["basis"],"enter_claim_ids":[],"exit_claim_ids":[],
                      "before_state":"containment_compare","after_state":"document"}]}
    h=dict(first=107,stop=110,from_state="compare",to_document_sha256=T,policy="retain_backing_until_first_verified_card")
    c=dict(applied=True,first=90,comparison_basis_frame=98,stop=105,
           provenance=dict(definition=dict(sha256=D),holder_scope=dict(sha256=T)))
    timeline=dict(plan=dict(enter=[1,1.1],leave=[3,3]),values=[1],sources=dict(evidence=E),
                  documents=dict(groups=[dict(changes=[[107/30,110/30]],leave=[169/30,170/30],
                                             members=[dict(document_sha256=T)])]))
    return p,c,h,timeline


def review(p,c,h,t,pinned):
    if h is not None: c=dict(c,document_handoff=h)
    r=dict(t,containment_research=c)
    lanes,clock,proof,counts=reconstruct(r,180,execution=False)
    w=dict(sample_rate=48000,utterances=[dict(text="同口径",voice_start_sample=144000,voice_end_sample=163200)])
    edges,issues=audit(p,w,[dict(start=3,end=3.4,text="同口径")],lanes,clock,proof,pinned)
    return edges,issues,counts


class DirectorGate(unittest.TestCase):
    def choose(self,p,plan,h):
        with TemporaryDirectory() as dir:
            d=Path(dir)
            proposal=d/"proposal.json"; proposal.write_text(json.dumps(p,ensure_ascii=False))
            checklist=d/"frozen.json"
            digest=freeze(proposal,checklist,dict(source=S,narration=N))
            self.assertEqual(digest,sha(checklist))
            actor=SimpleNamespace(plan=plan,handoff=h)
            result=select_transition(checklist,digest,actor)
            with self.assertRaisesRegex(ValueError,"checklist changed"):
                select_transition(checklist,"f"*64,actor)
            return actor,result

    def test_declared_retention_legacy_four_frame_shape(self):
        p,c,h,t=example()
        actor,choice=self.choose(p,c,None)
        self.assertEqual(choice["editorial_decision"],"required_bridge_unavailable")
        _,issues,_=review(p,actor.plan,actor.handoff,t,{E,T,D})
        self.assertEqual([(x["code"],x["frames"]) for x in issues],
            [("unplanned_host_fallback",[[105,107]]),("previous_fact_not_retained",[[105,110]])])

    def test_fixed_but_unpinned_evidence_blocks(self):
        p,c,h,t=example()
        actor,choice=self.choose(p,c,h)
        self.assertEqual(choice["editorial_decision"],"preserve_verified_bridge")
        _,issues,n=review(p,actor.plan,actor.handoff,t,{E,T,D})
        self.assertEqual(issues,[])
        self.assertEqual(sum(n.values()),180)
        _,issues,_=review(p,actor.plan,actor.handoff,t,{E,D})
        self.assertIn("unbound_claim",{x["code"] for x in issues})

    def test_permitted_cut_preserves_bridge_directed_cut_releases(self):
        p,c,h,t=example()
        b=p["boundaries"][0]; b.update(mode="hard_cut",retain_claim_ids=[])
        good,result=self.choose(p,c,h)
        self.assertEqual(good.handoff,h)
        self.assertEqual(result["editorial_decision"],"leave_preexisting_plan")
        b["direction"]="end_previous_layer_before_next"
        released,result=self.choose(p,c,h)
        self.assertIsNone(released.handoff)
        self.assertEqual(result["editorial_decision"],"end_previous_layer_by_explicit_direction")
        _,issues,_=review(p,released.plan,released.handoff,t,{E,T,D})
        self.assertEqual(issues,[])

    def test_directed_release_cannot_hide_an_explicit_retain(self):
        p,c,h,t=example()
        p["boundaries"][0]["direction"]="end_previous_layer_before_next"
        with self.assertRaisesRegex(ValueError,"directed release"):
            self.choose(p,c,h)

    def test_layout_band_and_output_scope(self):
        scene=SimpleNamespace(values=[],documents=SimpleNamespace(receipt={
            "groups":[{}],"slot_px":[0,512,576,369],"context_px":[209,43,186,313]}))
        self.assertEqual(geometry(scene,None,(576,1024),884)["document"]["slot_px"],[0,512,576,369])
        scene.documents.receipt["slot_px"][-1]=380
        with self.assertRaisesRegex(ValueError,"allowed canvas"):
            geometry(scene,None,(576,1024),884)
        self.assertEqual(sum(count_frames([("host",),("document","containment_compare")]).values()),2)


if __name__=="__main__":
    unittest.main()
