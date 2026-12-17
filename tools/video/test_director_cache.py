import copy
import unittest
import pathlib
import shutil
import subprocess
import tempfile
from director_cache import keys, sample_gate, chunk_receipt, reusable_chunk


class DirectorCacheTest(unittest.TestCase):
    def setUp(self):
        self.runtime = 'a'*64
        self.plan = dict(frames=900, fps=30, width=540, height=960, caption_sha256='b'*64,
                         shots=[dict(start=0, end=450, mode='a', transition='cut'),
                                dict(start=450, end=900, mode='person', transition='blur')],
                         assets={'a': {'sha256':'c'*64}}, limitations=[])
        self.cues = [dict(start_ms=0,end_ms=1000)]
        self.audit = dict(schema='agentfactory.experimental.actual-frame-audit/v1',
                          plan_sha256='d'*64, video_sha256='e'*64,
                          shots=[dict(shot=1,frame=225,mode='a',matches=10,inliers=9,status='matched'),
                                 dict(shot=2,frame=675,mode='person',matches=10,inliers=9,status='matched')],
                          captions=[dict(cue=1,frame=14,white_pixel_coverage=.95,status='matched')], transition_captions=[])

    def test_cross_chunk_transition_dependency(self):
        a=keys(self.plan,self.runtime)
        p=copy.deepcopy(self.plan)
        p['assets']['a']['sha256']='f'*64
        b=keys(p,self.runtime)
        self.assertEqual(sum(a[k]!=b[k] for k in a),2)
        p['shots'][1]['transition']='cut'
        a=keys(p,self.runtime)
        p['assets']['a']['sha256']='c'*64
        b=keys(p,self.runtime)
        self.assertNotEqual(a['00000-00450'],b['00000-00450'])
        self.assertEqual(a['00450-00900'],b['00450-00900'])

    def test_global_invalidation(self):
        a=keys(self.plan,self.runtime)
        self.assertTrue(all(a[k]!=v for k,v in keys(self.plan,'f'*64).items()))
        p=copy.deepcopy(self.plan)
        p['caption_sha256']='f'*64
        self.assertTrue(all(a[k]!=v for k,v in keys(p,self.runtime).items()))
        p=copy.deepcopy(self.plan)
        p['assets']['unused']={'sha256':'f'*64}
        self.assertEqual(a,keys(p,self.runtime))

    def gate(self,audit):
        return sample_gate(self.plan,self.cues,'d'*64,'e'*64,audit)

    def test_report_complete_and_failed_sample(self):
        self.assertEqual(self.gate(self.audit)['status'],'sampled_correspondence_passed')
        a=copy.deepcopy(self.audit)
        a['shots'][0].update(inliers=3,status='review_required')
        self.assertEqual(self.gate(a)['failures'],[dict(kind='shots',id=1,frame=225)])

    def test_reject_missing_duplicate_wrong_hash_wrong_status(self):
        for edit in (lambda a:a['shots'].pop(),lambda a:a['shots'].append(a['shots'][0]),
                     lambda a:a.update(video_sha256='0'*64),lambda a:a['captions'][0].update(frame=15),
                     lambda a:a['shots'][0].update(inliers=2),lambda a:a['captions'][0].update(white_pixel_coverage=float('nan'))):
            a=copy.deepcopy(self.audit)
            edit(a)
            with self.assertRaises(ValueError):self.gate(a)

    @unittest.skipUnless(shutil.which('ffmpeg') and shutil.which('ffprobe'), 'requires FFmpeg')
    def test_actual_chunk_receipt(self):
        with tempfile.TemporaryDirectory() as tmp:
            path=pathlib.Path(tmp)/'chunk.mp4'
            subprocess.run(['ffmpeg','-v','error','-f','lavfi','-i','color=red:s=540x960:r=30:d=1',
                '-c:v','libx264','-threads','1','-preset','ultrafast','-pix_fmt','yuv420p',
                '-video_track_timescale','90000','-an',str(path)],check=True)
            receipt=chunk_receipt(path,'00000-00030',self.runtime)
            self.assertTrue(reusable_chunk(path,receipt,'00000-00030',self.runtime))
            self.assertFalse(reusable_chunk(path,receipt,'00000-00030','f'*64))
            self.assertFalse(reusable_chunk(path,{'sha':receipt['sha256']},'00000-00030',self.runtime))
            with path.open('ab') as f:f.write(b'changed')
            self.assertFalse(reusable_chunk(path,receipt,'00000-00030',self.runtime))


if __name__=='__main__':
    unittest.main()
