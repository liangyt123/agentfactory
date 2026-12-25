import base64
import importlib.util
import json
import sys
import tempfile
import unittest
from pathlib import Path
from unittest.mock import Mock

from video_functions import SPEC
from video_mcp import MAX_EVIDENCE_BYTES, _mcp_result, call_host, parse_evidence_image, tool_catalog


class FakeTypes:
    class TextContent:
        def __init__(self, text):
            self.text = text
            self.type = "text"

    class ImageContent:
        def __init__(self, data, mime_type):
            self.data = data
            self.mime_type = mime_type
            self.type = "image"

    class CallToolResult:
        def __init__(self, content, structured_content=None, is_error=False):
            self.content = content
            self.structured_content = structured_content
            self.is_error = is_error


class VideoMcpTest(unittest.TestCase):
    def test_catalog_uses_host_schemas_and_copies_them(self):
        catalog = tool_catalog()
        self.assertEqual({tool["name"] for tool in catalog}, set(SPEC))
        start = next(tool for tool in catalog if tool["name"] == "video_start")
        self.assertEqual(start["inputSchema"]["required"], ["upload_id"])
        start["inputSchema"]["required"].clear()
        self.assertEqual(
            next(
                tool for tool in tool_catalog()
                if tool["name"] == "video_start"
            )["inputSchema"]["required"],
            ["upload_id"],
        )

    def test_image_content_is_decoded_as_mcp_image(self):
        image = b"\xff\xd8fixture\xff\xd9"
        encoded = base64.b64encode(image).decode("ascii")
        result = _mcp_result(
            {
                "result": {
                    "sheet": 1,
                    "sha256": "abc",
                    "image_url": "data:image/jpeg;base64," + encoded,
                }
            },
            FakeTypes,
        )
        self.assertFalse(result.is_error)
        self.assertEqual(result.structured_content, {"sheet": 1, "sha256": "abc"})
        self.assertEqual([c.type for c in result.content], ["text", "image"])
        self.assertEqual(base64.b64decode(result.content[1].data), image)
        self.assertEqual(result.content[1].mime_type, "image/jpeg")

    def test_evidence_data_url_is_strict_and_bounded(self):
        self.assertEqual(
            parse_evidence_image("data:image/jpeg;base64,YWJj"),
            b"abc",
        )
        for value in (
            "data:image/png;base64,YWJj",
            "data:image/jpeg;base64,%%%=",
        ):
            with self.assertRaises(ValueError):
                parse_evidence_image(value)
        with self.assertRaises(ValueError):
            parse_evidence_image(
                "data:image/jpeg;base64,"
                + base64.b64encode(b"x" * (MAX_EVIDENCE_BYTES + 1)).decode("ascii")
            )

    def test_host_errors_are_mcp_tool_errors(self):
        result = _mcp_result({"error": "unknown video tool"}, FakeTypes)
        self.assertTrue(result.is_error)
        self.assertEqual(result.content[0].text, "unknown video tool")

    def test_call_delegates_to_existing_dispatch(self):
        host = Mock()
        host.call.return_value = {"job_id": "job"}
        reply = call_host(host, "video_start", {"upload_id": "clip"})
        self.assertEqual(reply, {"call_id": "mcp", "result": {"job_id": "job"}})
        host.call.assert_called_once_with(
            "video_start", {"upload_id": "clip"}
        )

    @unittest.skipUnless(importlib.util.find_spec("mcp"), "MCP SDK is not installed")
    def test_real_stdio_server_discovers_and_dispatches_tools(self):
        import anyio
        from mcp import ClientSession, StdioServerParameters, stdio_client, types

        with tempfile.TemporaryDirectory(prefix="video-mcp-test-") as temp:
            base = Path(temp)
            upload = base / "authorized.mp4"
            upload.write_bytes(b"test fixture only")
            config = base / "host.json"
            config.write_text(
                json.dumps(
                    {
                        "binary": sys.executable,
                        "workflow": "legacy_auto",
                        "root": str(base / "jobs"),
                        "uploads": {"clip": str(upload)},
                        "reviewer": "integration-test",
                    }
                ),
                encoding="utf-8",
            )
            config.chmod(0o600)
            server_path = Path(__file__).with_name("video_mcp.py").resolve()

            async def exercise_stdio(portrait=False):
                params = StdioServerParameters(
                    command=sys.executable,
                    args=["-u", str(server_path), "--config", str(config)],
                    cwd=str(server_path.parent.parent.parent),
                )
                async with stdio_client(params) as (read_stream, write_stream):
                    async with ClientSession(read_stream, write_stream) as session:
                        await session.initialize()
                        listed = await session.list_tools()
                        if portrait:
                            from portrait_mcp import SPEC as graph
                            self.assertEqual({tool.name for tool in listed.tools},set(graph))
                            reply=await session.call_tool("video_status",{"job_id":"missing"})
                            self.assertTrue(reply.is_error)
                            return
                        self.assertEqual({tool.name for tool in listed.tools}, set(SPEC))
                        reply = await session.call_tool(
                            "video_evidence",
                            {
                                "job_id": "not-a-job",
                                "request_sha256": "0" * 64,
                                "sheet": 0,
                            },
                        )
                        self.assertTrue(reply.is_error)
                        self.assertEqual(reply.content[0].text, "unknown job")

            anyio.run(exercise_stdio)
            config.write_text(json.dumps(dict(root=str(base/"jobs"),uploads={"clip":str(upload)},
                                              portrait=dict(voice_only=True))))
            anyio.run(exercise_stdio,True)
            image_result = _mcp_result(
                {
                    "result": {
                        "sha256": "fixture",
                        "image_url": "data:image/jpeg;base64,/9j/Zml4dHVyZf/9",
                    }
                },
                types,
            )
            self.assertFalse(image_result.is_error)
            self.assertEqual(image_result.content[1].type, "image")
            self.assertEqual(image_result.content[1].mime_type, "image/jpeg")


if __name__ == "__main__":
    unittest.main()
