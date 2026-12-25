"""Calibrate the gate using fixed reply fixtures. Does not certify a model or movie."""
from unittest import TestCase
from unittest.mock import patch
from time import perf_counter
import json

CASES=(
    ("layer-conflict","layer_review","当前镜头只有静图推拉，没有主体动作",False),
    ("director-conflict","director_axes","画面存在静态图片缩放",False),
    ("av-conflict","av_review","配音正常，但有静图平移",False),
    ("cached-conflict","layer_review","只有静图推拉",False),
    ("legacy-rejection","observations","这里仍有静图推拉",False),
    ("normal","observations","摄像机跟随跑动人物",True),
    ("negative","layer_review","未发现静图推拉",True),
    ("corrected","director_axes","已消除静图平移",True),
    ("absent","av_review","没有静图放大",True),
    ("non-trigger","layer_review","字幕推拉，主体在持续走动",True),
)


def experiment(checker):
    from test_portrait import Portrait as _Fixture
    results=[]
    for name,field,text,expected in CASES:
        with patch("test_portrait.Precheck",checker):
            case=_Fixture()
            case.setUp()
        try:
            answer=case.args()
            if field=="observations":
                answer[field]["template"]=text
            else:
                answer[field]={"test":dict(ms=400,observed=text,ok=True)}
            start=perf_counter()
            if name=="cached-conflict":
                clean=case.args()
                case.submit(clean)
                p=case.screen.root/"precheck-result.json"
                data=json.loads(p.read_bytes())
                data[field]=answer[field]
                p.write_text(json.dumps(data))
            else:
                case.submit(answer)
            status=case.screen.call("video_precheck_next",{})["status"]
            results.append(dict(case=name,expected=expected,accepted=status=="pending_full_review",
                                ms=round((perf_counter()-start)*1000,3)))
        finally:
            case.doCleanups()
    return results


class Calibration(TestCase):
    def test_no_missed_conflicts_or_false_rejections(self):
        from precheck import Precheck
        rows=experiment(Precheck)
        self.assertEqual([r["case"] for r in rows if r["expected"]!=r["accepted"]],[])
