import unittest
from unittest.mock import Mock
from produce_auto import produce


class Loop(unittest.TestCase):
    def setUp(self):
        self.host = Mock()
        self.start = {"upload_id": "demo"}
        self.ready = dict(
            status="ready",
            purpose="auto-visual-review",
            sheets=2,
            prompt="inspect",
            request_sha256="b",
        )
        self.job = dict(job_id="1")
        self.answer = dict(status="accept", summary="reviewed", notes=[])

    def test_round_trip(self):
        self.host.call.side_effect = [
            self.job,
            dict(status="waiting"),
            dict(
                self.ready, purpose="auto-script-review", sheets=0, request_sha256="a"
            ),
            {},
            self.ready,
            dict(image_url="1"),
            dict(image_url="2"),
            {},
            dict(status="completed"),
            dict(artifact_id="r"),
        ]
        decide = Mock(
            side_effect=[
                dict(status="checked", choices=[], summary="read"),
                self.answer,
            ]
        )
        self.assertEqual(produce(self.host, self.start, decide)["artifact_id"], "r")
        decide.assert_called_with("auto-visual-review", "inspect", ["1", "2"])

    def test_block(self):
        self.host.call.side_effect = [
            self.job,
            self.ready,
            dict(image_url="1"),
            dict(image_url="2"),
            {},
        ]
        with self.assertRaises(RuntimeError):
            produce(
                self.host, self.start, lambda *args: dict(self.answer, status="block")
            )

    def test_no_blind_accept(self):
        self.host.call.side_effect = [self.job, dict(self.ready, sheets=0)]
        with self.assertRaises(ValueError):
            produce(self.host, self.start, lambda *args: self.answer)
