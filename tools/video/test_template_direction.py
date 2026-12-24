import json
import sqlite3
import tempfile
import unittest
from pathlib import Path
from template_direction import (AXES, LIMITS, approve_plan, direct, feedback, inspect, learn,
                                material, review_plan, validate_notes)
from release_verified import checksum


class Director(unittest.TestCase):
    def setUp(self):
        folder=tempfile.TemporaryDirectory()
        self.addCleanup(folder.cleanup)
        root=Path(folder.name)
        self.cfg=dict(owner="u",direction_db=str(root/"db"))
        db=self.db=sqlite3.connect(self.cfg["direction_db"])
        self.addCleanup(db.close)
        video=root/"master"
        video.write_bytes(b"test")
        self.pin=self.cfg["reference_sha256"]=checksum(video)
        gray=root/"gray"
        gray.write_bytes(bytes(5184*30)+bytes([150])*5184*30)
        audio=root/"audio"
        audio.write_bytes(bytes(32000))
        csv=root/"sections"
        csv.write_text("start,end,category\n0,1,人物主讲及叠层\n1,2,纸面图解及文档\n")
        learn(db,video,self.pin,csv,gray,audio)
        self.caps=[[0,1000,"intro"],[1000,2000,"amount"]]
        self.beats=[dict(until=1,anchor="intro",intent="reaction",layout="story"),
                    dict(until=2,anchor="amount",intent="evidence",layout="board")]

    def plan(self):
        return direct(self.db,self.pin,"u",self.caps,self.beats)

    def test_clock_and_binding(self):
        plan=self.plan()
        body=dict(direction=plan,shots=[[0,1000],[1000,2000]],captions=self.caps)
        self.assertEqual(review_plan(body,self.cfg),plan)
        with self.assertRaises(ValueError):
            review_plan(body,dict(self.cfg,owner="other"))
        plan["shots"][0]["move"]="changed"
        with self.assertRaises(ValueError):
            review_plan(body,self.cfg)

    def test_no_stale_script(self):
        self.caps[0][2]="new"
        with self.assertRaises(ValueError):
            self.plan()

    def test_feedback(self):
        feedback(self.db,self.pin,"other","case","long_hold_ms",900)
        self.assertFalse(self.plan()["issues"])
        feedback(self.db,self.pin,"u","case","long_hold_ms",900)
        with self.assertRaises(ValueError):
            approve_plan(self.plan(),self.caps,self.pin)
        with self.assertRaises(ValueError):
            feedback(self.db,self.pin,"u","x","still_pct",100)

    def test_previous_cut(self):
        rows=[dict(start=a,end=b,layout="board",kind=k) for a,b,k in
              [(0,7200,"host"),(7200,17000,"still"),(17000,21000,"paper"),
               (21000,26000,"paper"),(26000,30000,"paper")]]
        ref=[dict(start=0,end=23800,kind="host"),dict(start=23800,end=30000,kind="illustration")]
        stats,fail=inspect(rows,ref,LIMITS)
        self.assertEqual(stats["opening"]["actual"]["host"],24)
        self.assertTrue({"opening:host_share","layout:board","opening:still_overuse"}<=set(fail))

    def test_no_unlicensed(self):
        self.assertIsNone(material([dict(tags=["agv"],rights="unknown")],"agv",1000))
        self.beats[0].update(intent="action",tag="missing")
        with self.assertRaises(ValueError):
            self.plan()

    def test_review(self):
        plan=self.plan()
        notes={a:dict(ms=1,reference_ms=1,observed=a+" observation example",ok=True,shot=0) for a in AXES}
        self.assertEqual(validate_notes(plan,notes),[])
        notes["mix"].update(ok=False,fix="lower impact")
        self.assertEqual(validate_notes(plan,notes)[0]["axis"],"mix")
        notes["mix"]["reference_ms"]=1100
        with self.assertRaises(ValueError):
            validate_notes(plan,notes)
        del notes["mix"]
        with self.assertRaises(ValueError):
            validate_notes(plan,notes)

    def test_director_calls(self):
        from template_direction import DirectorCalls
        tools=DirectorCalls(self.db,self.pin,"u",self.caps)
        a=tools.call("director_next",{})
        answer=dict(clock=a["clock"],reference=a["reference"],beats=self.beats)
        self.assertEqual(tools.call("director_submit",answer)["status"],"planned")
        with self.assertRaises(ValueError):
            tools.call("director_submit",dict(answer,clock="stale"))
        self.beats[0]["diagram"]=True
        with self.assertRaises(ValueError):
            tools.call("director_submit",answer)

    def test_animation_cues(self):
        from template_direction import animation_options
        options=dict(title="订单进度",items=[["order","订单","已到",0],["machine","产线","排产",.4],["roll","布料","发货",.7]])
        self.assertEqual(animation_options(dict(layout="dashboard",animation=options)),dict(animation=options))
        for invalid in (dict(options,frames=25),dict(options,items=options["items"][::-1]),dict(title="")):
            with self.assertRaises(ValueError):
                animation_options(dict(layout="dashboard",animation=invalid))
