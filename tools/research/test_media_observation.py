import pathlib
import subprocess
import tempfile
import unittest

from media_observation import observe, sha


class ObservationTest(unittest.TestCase):
    def test_real_decode_and_fail_closed(self):
        with tempfile.TemporaryDirectory() as tmp:
            root = pathlib.Path(tmp)
            inp, work = root/'input', root/'work'
            inp.mkdir(); work.mkdir()
            video = inp/'fixture.mp4'
            subprocess.run(['ffmpeg','-v','error','-f','lavfi','-i','testsrc2=size=160x284:rate=30:duration=1',
                            '-c:v','libx264','-threads','1',str(video)], check=True)
            args = dict(input_root=inp, work_root=work)
            r = observe(str(video), 3, 30, 5, **args)
            self.assertEqual([s['frame'] for s in r['samples']], [3,8,13,18,23,28])
            self.assertEqual(r['source_sha256'], sha(video))
            self.assertEqual(r['evidence_sha256'], sha(pathlib.Path(r['evidence'])))
            self.assertFalse(r['promotion_allowed'])
            for sample in r['samples']:
                self.assertEqual(sample['preview_sha256'], sha(pathlib.Path(sample['preview'])))
            link = inp/'link.mp4'; link.symlink_to(video)
            for path, start, end, step in [(link,0,10,1),(video,0,301,1),(video,0,40,1),(video,0,300,1)]:
                with self.assertRaises(ValueError):
                    observe(str(path), start, end, step, **args)
            with self.assertRaises(ValueError):
                observe(str(root/'outside.mp4'),0,10,1,**args)


if __name__ == '__main__':
    unittest.main()
