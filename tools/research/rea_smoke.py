"""Original REA CLI and stdio MCP smoke, independent of any agent."""
import asyncio
import json
from pathlib import Path
import subprocess
import tempfile
import zipfile
from mcp import ClientSession, StdioServerParameters
from mcp.client.stdio import stdio_client


async def smoke():
    with tempfile.TemporaryDirectory() as tmp:
        target = Path(tmp)/"fixture.zip"
        with zipfile.ZipFile(target, "w") as z:
            z.writestr("hello.txt", "ordinary fixture")
        result = subprocess.check_output(["rea", "inspect-artifact", str(target), "--json"], text=True, timeout=90)
        assert "evidence_id" in result and "normalized_result" in result
        async with stdio_client(StdioServerParameters(command="rea", args=["mcp"])) as (read, write):
            async with ClientSession(read, write) as session:
                await session.initialize()
                tools = await session.list_tools()
                assert {"open_binary", "inspect_artifact", "inspect_analysis_view"} <= {x.name for x in tools.tools}
                opened = await session.call_tool("open_binary", {"path": str(target)})
                assert not opened.isError, opened
                inspected = await session.call_tool("inspect_artifact", {})
                assert not inspected.isError, inspected
                content = inspected.model_dump_json()
                assert "evidence_id" in content and "normalized_result" in content
                print(json.dumps({"rea_cli": True, "rea_mcp": True, "tools": len(tools.tools)}))


if __name__ == "__main__":
    asyncio.run(asyncio.wait_for(smoke(), timeout=120))
