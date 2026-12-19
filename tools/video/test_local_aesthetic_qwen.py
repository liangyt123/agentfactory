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


if __name__ == "__main__":
    unittest.main()
