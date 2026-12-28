# Copyright 2026 Maruf Yunus
# SPDX-License-Identifier: Apache-2.0
"""Uses version 2 of the official MCP client, in its old and its new way. Started by TestOfficialClient."""
import asyncio
import json
import sys

from mcp import ClientSession, StdioServerParameters
from mcp.client.stdio import stdio_client


async def main():
    command, config = sys.argv[1:]
    for modern in (False, True):
        async with stdio_client(StdioServerParameters(command=command, args=["mcp", "--config", config])) as streams:
            async with ClientSession(*streams) as session:
                hello = await (session.discover() if modern else session.initialize())
                assert "try_steps" in hello.instructions, hello
                tools = [t.name for t in (await session.list_tools()).tools]
                assert tools == ["how_to", "try_steps", "save_test", "run_tests", "prove_tests", "compare_tests", "list_tests"], tools

                async def call(name, **arguments):
                    r = await session.call_tool(name, arguments)
                    return r.is_error, r.content[0].text

                step = {"http": "POST /users", "send": {"name": "Ann", "role": "admin"}, "keep": {"id": "json.id"}}
                clean = [{"http": "DELETE /users/{{id}}"}]
                assert "Example" in (await call("how_to"))[1]
                error, text = await call("try_steps", steps=[step], cleanup=clean)
                assert not error and '"role": "admin"' in text, text
                error, text = await call("save_test", test=f"user {modern}", steps=[{**step, "expect": {"status": 201}}], cleanup=clean)
                assert not error and text.startswith("REJECTED") and "json.role is never checked" in text, text
                error, text = await call("save_test", test=f"user {modern}", steps=json.dumps([step]), cleanup=clean)
                assert text.startswith("ACCEPTED"), text
                assert "All good" in (await call("run_tests"))[1]
                assert "PROVED" in (await call("prove_tests", names=[f"user {modern}"]))[1]
                assert f"user {modern}" in (await call("list_tests"))[1]
                error, text = await call("try_steps", steps=[{"run": ["rm", "-rf", "x"]}])
                assert error and "does not allow the command" in text, text
    print("fine")


asyncio.run(main())
