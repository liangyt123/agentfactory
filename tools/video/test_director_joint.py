import copy
import shutil
import tempfile
import unittest
from pathlib import Path
from director_cache import transition_caption_windows, transition_caption_failures
from director_audit import transition_caption_audit
from director_joint_probe import render, measure

FONT = next((p for p in (Path('/usr/share/fonts/opentype/noto/NotoSansCJK-Regular.ttc'),
                         Path.home()/'.local/share/fonts/NotoSansCJK-Regular.ttc') if p.is_file()),None)

class JointGateTest(unittest.TestCase):
    def test_windows_and_receipt_completeness(self):
        p={'shots':[dict(start=0,end=30,transition='cut'),dict(start=30,end=45,transition='wipe'),dict(start=45,end=50,transition='fade')]}
        c=[dict(start_ms=1000,end_ms=1100),dict(start_ms=1134,end_ms=1600)]
        w=transition_caption_windows(p,c)
        self.assertEqual(w[2],[(30,1),(31,1),(32,1),(35,2),(36,2),(37,2),(38,2)])
        self.assertEqual(w[3],[(45,2),(46,2),(47,2)])
        records=[dict(shot=k,samples=[dict(frame=f,cue=i,white_pixel_coverage=1.) for f,i in v]) for k,v in w.items()]
        self.assertEqual(transition_caption_failures(p,c,records),[])
        bad=copy.deepcopy(records);bad[0]['samples'][0]['white_pixel_coverage']=.1
        self.assertEqual(transition_caption_failures(p,c,bad),[dict(kind='transition_caption',id=2,frame=30)])
        bad[0]['samples'].pop()
        with self.assertRaises(ValueError):transition_caption_failures(p,c,bad)
        with self.assertRaises(ValueError):transition_caption_failures(p,c,None)

    @unittest.skipUnless(shutil.which('ffmpeg') and FONT,'requires local fixture font and FFmpeg')
    def test_encoded_negative_and_positive_control(self):
        font=str(FONT)
        p={'width':540,'height':960,'shots':[dict(start=0,end=1,transition='cut'),dict(start=1,end=10,transition='wipe')]}
        c=[dict(start_ms=0,end_ms=33,text='旧画面仍在转场'),dict(start_ms=33,end_ms=333,text='当前内容')]
        with tempfile.TemporaryDirectory() as d:
            for arm in ('smooth-pre','curve-post'):
                path=Path(d)/(arm+'.mp4');render(path,10101,arm,font)
                rows=transition_caption_audit(p,c,path,font)
                failures=transition_caption_failures(p,c,rows)
                self.assertEqual(len(rows[0]['samples']),9)
                self.assertEqual(bool(failures),arm=='smooth-pre')
                self.assertEqual(measure(path,10101,font)['passed'],arm=='curve-post')
