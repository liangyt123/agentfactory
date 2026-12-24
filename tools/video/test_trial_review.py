import json
import tempfile
import unittest
from pathlib import Path
from unittest.mock import patch

from release_verified import checksum, copy_verified
from test_audience import fixture
from trial_review import review_trial


class TrialTests(unittest.TestCase):
    def setUp(self):
        tmp = tempfile.TemporaryDirectory()
        self.addCleanup(tmp.cleanup)
        self.dir = Path(tmp.name)
        self.ref = self.dir/"master.mp4"
        self.ref.write_bytes(b"reference")
        self.movie = self.dir/"piece.mp4"
        self.movie.write_bytes(b"trial")
        self.dest = self.dir/"ok.preview.mp4"
        self.cfg = dict(reference=self.ref, reference_sha256=checksum(self.ref))
        for mock in (patch("audience.media",lambda p: dict(sha=checksum(p),ms=30000)),
                     patch("audience.reference_features",return_value=(
                         dict(stream=dict(sha=checksum(self.ref),ms=30000)),False))):
            mock.start()
            self.addCleanup(mock.stop)

    def trial(self, decide=fixture, **kw):
        return review_trial(self.movie,self.cfg,self.dir/"private",self.dest,decide,**kw)

    def test_missing_reader(self):
        self.assertEqual(self.trial(None)["status"],"pending_review")
        with self.assertRaises(RuntimeError):
            self.trial(lambda *a: dict(status="unavailable"))
        self.assertFalse(self.dest.exists())

    def test_sampled(self):
        with self.assertRaises(ValueError):
            self.trial(lambda *a: dict(fixture(*a),mode="sampled"))
        self.assertFalse(self.dest.exists())

    def test_rejection_loop(self):
        def reject(*args):
            return dict(fixture(*args),status="reject",fixes=["00:02 improve contrast"])
        self.assertEqual(self.trial(reject)["status"],"rejected")
        with self.assertRaises(ValueError):
            self.trial(reject,revise=lambda _: self.movie,retries=1)
        self.assertFalse(self.dest.exists())

    def test_revised_trial_restarts_both_roles(self):
        roles = []
        def decide(*args):
            roles.append(args[0])
            a = fixture(*args)
            if len(roles)==1:
                a.update(status="reject",fixes=["00:02 improve contrast"])
            return a
        def revise(fixes):
            self.assertFalse(self.dest.exists())
            self.movie.write_bytes(b"changed")
            return self.movie
        self.trial(decide,revise=revise,retries=1)
        self.assertEqual(roles,["auto-template-av","auto-viewer-av"]*2)
        self.assertEqual(self.dest.read_bytes(),b"changed")

    def test_substitution(self):
        state = self.trial()
        original = next(self.dir.glob("private/*/run/review.mp4"))
        target = self.dir/"other.preview.mp4"
        self.ref.write_bytes(b"replaced")
        with self.assertRaises(ValueError):
            copy_verified(original,state,target)
        self.ref.write_bytes(b"reference")
        original.write_bytes(b"replaced")
        with self.assertRaises(ValueError):
            copy_verified(original,state,target)
        self.assertFalse(target.exists())
        self.assertEqual(self.dest.read_bytes(),b"trial")

    def test_no_master(self):
        self.dest = self.dir/"master-out.mp4"
        with self.assertRaises(ValueError):
            self.trial()
        self.assertFalse(self.dest.exists())
