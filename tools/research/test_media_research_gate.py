import copy
import json
from pathlib import Path
import shutil
import subprocess
import tempfile
import unittest

from media_observation import observe
from media_research_gate import NAME, prepare, capture, replay


class MediaResearchGateTest(unittest.TestCase):
    def test_actual_replay_and_rejection(self):
        with tempfile.TemporaryDirectory() as tmp:
            root = Path(tmp)
            inp, work, out = root/'input', root/'work', root/'output'
            for p in (inp, work, out):
                p.mkdir()
            source = inp/'fixture.mp4'
            subprocess.run(['ffmpeg','-v','error','-f','lavfi','-i',
                            'testsrc2=size=160x284:rate=30:duration=1','-c:v','libx264','-threads','1',str(source)],check=True)
            spec = dict(source='fixture.mp4',start=3,end=30,step=5)
            pending = prepare(spec,inp,work)
            with self.assertRaises(FileNotFoundError):
                capture(pending,inp,work,out)
            (work/NAME).symlink_to(source)
            with self.assertRaises(OSError):
                capture(pending,inp,work,out)
            (work/NAME).unlink()
            report = observe(str(source),3,30,5,input_root=inp,work_root=work)
            shutil.copyfile(report['evidence'],work/NAME)
            with self.assertRaises(ValueError):
                prepare(spec,inp,work)
            bad = copy.deepcopy(pending); bad['spec']['start'] = 4
            with self.assertRaises(ValueError):
                capture(bad,inp,work,out)
            frozen = capture(pending,inp,work,out)
            receipt = dict(schema='agentfactory.freehand-run/v1',status='completed_candidate',cleanup_confirmed=True,
                           promotion_allowed=False,session_id='fixture',media_verification=frozen)
            (out/'receipt.json').write_text(json.dumps(receipt))
            # Changing the agent's work file after capture cannot change replay.
            (work/NAME).write_text('{}')
            for value in (dict(receipt, status='failed'), dict(receipt, promotion_allowed=True),
                          dict(receipt, media_verification=None)):
                with self.assertRaises(ValueError):
                    replay(value,spec,inp,out)
            result = replay(receipt,spec,inp,out)
            self.assertEqual(result['samples_verified'],6)
            self.assertFalse(result['promotion_allowed'])
            (out/NAME).write_text('{}')
            with self.assertRaises(ValueError):
                replay(receipt,spec,inp,out)


if __name__ == '__main__':
    unittest.main()
