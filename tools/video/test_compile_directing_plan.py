import unittest
from compile_directing_plan import compile_plan


class CompileTest(unittest.TestCase):
    def request(self):
        r=dict(schema="agentfactory.semantic-beats/v1",template_sha256="a"*64,
               input_sha256="b"*64,duration_frames=90,
               cues=[dict(id=f"c{i}",start=i*30,end=(i+1)*30) for i in range(3)],
               assets=[dict(id=k,kind="illustration",sha256=str(i)*64)
                       for i,k in enumerate(("machine","gear_a","gear_b"),1)],
               beats=[])
        for i,(asset,delta) in enumerate((
            ("machine",{"identity":"machine","gear":"gear_a"}),
            ("gear_b",{"gear":"gear_b"}),("",""))):
            r["beats"].append(dict(start=i*30,end=(i+1)*30,cue=f"c{i}",
                purpose="explain_process" if asset else "none",
                explains="The gearbox stays, its gear changes." if asset else "",
                object="gearbox" if asset else "",primary_asset=asset,change=delta or {},retire=[]))
        return r

    def test_new_story_auto_derives_keep_and_change(self):
        r=self.request()
        plan,result=compile_plan(r,{"tested_pin":"a"*64})
        self.assertEqual(result["status"],"plan_valid")
        self.assertEqual(plan["shots"][1]["keep"],["identity"])
        self.assertEqual(plan["shots"][1]["update"],{"gear":"gear_b"})
        self.assertEqual(plan["shots"][2]["mode"],"keep_host")

    def test_missing_asset_preserves_explicit_block_and_work_order(self):
        r=self.request()
        r["assets"].pop()
        plan,result=compile_plan(r,{})
        self.assertEqual(plan["shots"][1]["mode"],"source_missing")
        self.assertEqual(result["asset_requests"][0]["missing_asset_ids"],["gear_b"])
        self.assertEqual(result["status"],"blocked_missing_asset")

    def test_same_object_cannot_get_new_identity(self):
        r=self.request()
        r["beats"][1]["change"]["identity"]="gear_b"
        with self.assertRaisesRegex(ValueError,"identity changed"):
            compile_plan(r,{})

    def test_new_story_drops_previous_layers(self):
        r=self.request()
        r["beats"][1].update(object="backup_box",change={"identity":"gear_b"})
        plan,_=compile_plan(r,{})
        self.assertEqual(plan["shots"][1]["keep"],[])
        self.assertEqual(plan["shots"][1]["update"],{"identity":"gear_b"})

    def test_untyped_edit_actions_are_rejected(self):
        r=self.request()
        r["beats"][1]["keep"]=["identity"]
        with self.assertRaisesRegex(ValueError,"wrong fields"):
            compile_plan(r,{})


if __name__=="__main__":
    unittest.main()
