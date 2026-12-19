import importlib.util
import pathlib
import unittest


spec = importlib.util.spec_from_file_location(
    "worker", pathlib.Path(__file__).with_name("local-aesthetic-qwen.py"))
worker = importlib.util.module_from_spec(spec)
spec.loader.exec_module(worker)


class ProcessorMessageTest(unittest.TestCase):
    def test_every_message_exposes_content_blocks(self):
        # Mirrors the normalization contract of ProcessorMixin in
        # transformers 4.57, which indexes each content block by "type".
        image = object()
        user = [{"type": "image", "image": image}, {"type": "text", "text": "compare"}]
        messages = worker.messages_for(user)
        self.assertEqual([m["role"] for m in messages], ["system", "user"])
        self.assertEqual([block["type"] for m in messages for block in m["content"]], ["text", "image", "text"])
        self.assertIs(messages[1]["content"][0]["image"], image)


class StrictResponseTest(unittest.TestCase):
    def test_recovers_only_a_complete_single_json_fence(self):
        self.assertEqual(worker.parse_model_response('```json\n{"preferred":"B"}\n```'), {"preferred": "B"})
        self.assertEqual(worker.parse_model_response('{"result": "uncertain"}'), {"result": "uncertain"})
        for bad in ('before\n```json\n{"x":1}\n```', '```json\n{"x":1}\n```\nafter',
                    '{"x": 1, "x": 2}', '{"outer":{"x":1,"x":2}}', '{"x": NaN}', '{} {}', '[]'):
            with self.subTest(bad=bad), self.assertRaises(ValueError):
                worker.parse_model_response(bad)


if __name__ == "__main__":
    unittest.main()
