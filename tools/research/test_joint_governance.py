"""Joint technical governance isolation tests (not real-media qualification)."""
import copy
import sys
import tempfile
import unittest
from pathlib import Path
from unittest.mock import patch

sys.path.insert(0, str(Path(__file__).resolve().parents[1] / 'video'))
from director_skill_cycle import (JOINT_SCOPE, SCOPE, check_routed_plan, pin_profile,
                                  publish, put, scoped_identity, validate_suite)
from director_cache import keys


class JointGovernanceTest(unittest.TestCase):
    def test_suite_scope_and_reserved_seeds(self):
        suite = dict(joint=True, development=[dict(seed=1, pace='linear'), dict(seed=2, pace='linear')],
                     holdout=[dict(seed=3, pace='linear'), dict(seed=4, pace='slow_ease')])
        self.assertEqual(validate_suite(suite, False, []), [1, 2, 3, 4])
        for invalid in (dict(suite, joint=False), dict(suite, context='linear'),
                        dict(suite, joint='true')):
            with self.assertRaises(ValueError):
                validate_suite(invalid, False, [])
        with self.assertRaises(ValueError):
            validate_suite(suite, False, [4])

    @patch('director_skill_cycle.identity', return_value='a' * 64)
    def test_joint_pin_font_evidence_and_cache_isolation(self, _):
        # Injected receipts exercise policy checks only. Real media evidence is separate.
        with tempfile.TemporaryDirectory() as tmp:
            root = Path(tmp); (root / 'objects').mkdir()
            font = root / 'font'; font.write_bytes(b'font-a')
            s = dict(technical_skill_catalog=str(root), font=str(font))
            rt = scoped_identity(s, JOINT_SCOPE)
            self.assertNotEqual(rt, scoped_identity(s, SCOPE))
            c = dict(scope=JOINT_SCOPE, runtime=rt, pending=None, active=0,
                     versions=[dict(profile='smooth-v1', parent=-1)], qualified=False)
            seed = publish(root, None, c)
            with self.assertRaises(ValueError):
                pin_profile(s)
            ev = dict(scope=JOINT_SCOPE, runtime=rt, caption_order='post', decision='promote',
                      candidate='curve-v1-320-500-680', baseline='smooth-v1')
            e = put(root, ev)
            c.update(qualified=True, qualification_evidence=e, active=1)
            c['versions'].append(dict(profile=ev['candidate'], parent=0, evidence=e))
            promoted = publish(root, seed, c)
            pin = pin_profile(s)
            self.assertEqual(pin['catalog_sha256'], promoted)
            self.assertEqual(pin['caption_order'], 'post')
            with self.assertRaises(ValueError):
                pin_profile(dict(s, technical_skill_contexts={'shot-002': 'linear'}))
            plan = dict(frames=60, shots=[dict(shot_id='shot-001', start=0, end=60, mode='person', transition='cut')],
                        assets={}, technical_skill_pin=pin, wipe_profile=pin['profile'])
            check_routed_plan(plan, pin)
            bad = copy.deepcopy(plan); bad['wipe_profile'] = 'smooth-v1'
            with self.assertRaises(ValueError):
                check_routed_plan(bad, pin)
            self.assertNotEqual(keys(plan, 'a'*64), keys(bad, 'a'*64))
            with self.assertRaises(ValueError):
                check_routed_plan(plan, dict(pin, caption_order='pre'))
            wrong = put(root, dict(ev, scope=SCOPE))
            badhead = publish(root, promoted, dict(c, qualification_evidence=wrong))
            with self.assertRaises(ValueError):
                pin_profile(s)
            self.assertEqual(pin_profile(dict(s, technical_skill_pin=pin)), pin)
            font.write_bytes(b'font-b')
            with self.assertRaises(ValueError):
                pin_profile(dict(s, technical_skill_pin=pin))


if __name__ == '__main__':
    unittest.main()
