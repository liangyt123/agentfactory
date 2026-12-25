import json
from pathlib import Path
from tempfile import TemporaryDirectory
from unittest import TestCase
import portrait_dimensions as reg
from portrait_layers import measure, compile_rules
from portrait_similarity import compare, markdown
from template_direction import digest


def fixture():
    events=[(k,0,5,"test","sample") for k in reg.LAYERS if k!="shot"]
    data=measure(events,[dict(start_ms=0,end_ms=1000)],["host"])
    return compile_rules(data,dict(digest="fixture",narrative="opening",
        layers={k:dict(state="observed",rule="example") for k in reg.LAYERS},
        relations={k:dict(state="linked",matches=[0],rule="example") for k in reg.RELATIONS}))


class RegistryTest(TestCase):
    def test_contract(self):
        self.assertEqual((len(reg.LAYERS),len(reg.RELATIONS),len(reg.AXES)),(10,8,19))
        self.assertEqual(set(reg.guidance(fixture())),set(reg.AXES))
        self.assertEqual(len(reg.repair_hints([dict(axis=a) for a in reg.AXES])),19)
        self.assertEqual(reg.active(None),[])
        self.assertEqual(reg.active(dict(stats=dict(subtitle={}),relations={})),["layer_subtitle","layer_narrative"])

    def test_bad_definitions(self):
        with TemporaryDirectory() as tmp:
            path=Path(tmp)/"test.yaml"
            for mutate in [lambda ds:ds.pop(),lambda ds:ds.append(ds[0]),
                           lambda ds:ds[0].pop("observe"),lambda ds:ds[2].update(production="unknown"),
                           lambda ds:next(d for d in ds if d["kind"]=="pair").update(to="unknown")]:
                doc=json.loads(reg.PATH.read_bytes())
                mutate(doc["dimensions"])
                path.write_text(json.dumps(doc))
                with self.assertRaises(ValueError):
                    reg.load(path)
            doc=json.loads(reg.PATH.read_bytes())
            doc["special_checks"].pop("motion")
            path.write_text(json.dumps(doc))
            with self.assertRaisesRegex(ValueError,"special evidence"):
                reg.load(path)
            path.write_text(reg.PATH.read_text().replace('"version":','"version":1,"version":'))
            with self.assertRaisesRegex(ValueError,"duplicate"):
                reg.load(path)

    def test_incomplete(self):
        for mutate in [lambda m:m["stats"].pop("shot"),lambda m:m["registry"].update(version=0),
                       lambda m:m["relations"].pop("voice_sfx"),lambda m:m.update(relation_states=None)]:
            model=fixture()
            mutate(model)
            with self.assertRaises(ValueError):
                reg.active(model)

    def test_coverage(self):
        model=fixture()
        model["rules"].pop("camera")
        model["stats"]["camera"]["duration_frames"]=dict(count=0)
        model["relations"].clear()
        model["relation_states"]=dict.fromkeys(reg.RELATIONS,"no_match")
        profile=dict(layer_model=model,pin="a",layouts=dict(host=dict(seconds=2)))
        plan=dict(layer_model=model,pin="a",profile=digest(profile),shots=[
            dict(layout="host",start=i,end=i+1000,example=dict(start=0,end=500)) for i in (0,1000)])
        row=dict(shot=0,ms=2,reference_ms=1,observed="first shot notes",ok=True)
        screen=dict(layer_review=dict(layer_camera=row))
        def report():
            return compare(profile,plan,screen)
        d=report()["dimensions"]
        self.assertEqual(d["sync_voice_sfx"]["status"],"not_applicable")
        self.assertEqual(d["layer_camera"]["state"],"absent")
        self.assertEqual(d["layer_camera"]["status"],"incomplete")
        second=dict(row,shot=1,axis="layer_camera",ms=1001,observed="second shot notes")
        screen["layer_passes"]=[second]
        self.assertEqual(report()["dimensions"]["layer_camera"]["status"],"passed")
        second.update(ok=False,fix="adjust camera")
        self.assertIn("2 / 2|退回",markdown(report()))
        second.update(ms=2000)
        self.assertEqual(report()["dimensions"]["layer_camera"]["reviewed"],1)
        screen["layer_passes"]=[dict(row,axis="layer_camera")]
        self.assertEqual(report()["dimensions"]["layer_camera"]["reviewed"],1)
