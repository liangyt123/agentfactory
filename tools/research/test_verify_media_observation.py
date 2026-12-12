import copy
import json
from pathlib import Path
import subprocess
import tempfile
import unittest

from media_observation import observe
from verify_media_observation import verify


class MediaReplayTest(unittest.TestCase):
    def test_replay_and_tampering(self):
        with tempfile.TemporaryDirectory() as tmp:
            root = Path(tmp)
            inp, work = root/'input', root/'work'
            inp.mkdir(); work.mkdir()
            video = inp/'fixture.mp4'
            subprocess.run(['ffmpeg', '-v', 'error', '-f', 'lavfi', '-i',
                            'testsrc2=size=160x284:rate=30:duration=1', '-c:v',
                            'libx264', '-threads', '1', str(video)], check=True)
            result = observe(str(video), 3, 30, 5, input_root=inp, work_root=work)
            report = Path(result['evidence'])
            good = json.loads(report.read_text())
            reproduced = verify(video, report, 3, 30, 5)
            self.assertEqual(reproduced['samples_verified'], 6)
            self.assertFalse(reproduced['promotion_allowed'])
            for field, value in [('source_sha256', '0'*64), ('tool_sha256', '0'*64),
                                 ('contact_sha256', '0'*64), ('promotion_allowed', True),
                                 ('samples', good['samples'][:-1])]:
                forged = copy.deepcopy(good); forged[field] = value
                report.write_text(json.dumps(forged))
                with self.assertRaises(ValueError):
                    verify(video, report, 3, 30, 5)
            for field, value in [('decoded_rgb_sha256', '0'*64), ('frame', 4),
                                 ('mean_luminance', 999), ('preview_sha256', '0'*64)]:
                forged = copy.deepcopy(good); forged['samples'][0][field] = value
                report.write_text(json.dumps(forged))
                with self.assertRaises(ValueError):
                    verify(video, report, 3, 30, 5)
            report.write_text(json.dumps(good))
            with self.assertRaises(ValueError):
                verify(video, report, 4, 30, 5)
            # Paths in reports are not authority to read agent-selected files.
            good['samples'][0]['preview'] = '/nonexistent/never-open.png'
            good['contact_sheet'] = '/nonexistent/never-open.jpg'
            report.write_text(json.dumps(good))
            self.assertEqual(verify(video, report, 3, 30, 5)['samples_verified'], 6)


if __name__ == '__main__':
    unittest.main()
