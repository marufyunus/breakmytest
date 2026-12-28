# Connecting agents

breakmytest runs on the machine where the agent works, and the agent starts it: `breakmytest mcp`. Run `breakmytest init` in your project first. It is found in the folder where the agent works and in those above it. Elsewhere, add `--config /path/to/breakmytest.json`.

## Claude Code

```sh
claude mcp add breakmytest -- breakmytest mcp
```

To share it with a team, commit this `.mcp.json`:

```json
{
  "mcpServers": {
    "breakmytest": {
      "command": "breakmytest",
      "args": [
        "mcp"
      ]
    }
  }
}
```

## GitHub Copilot in VS Code

In `.vscode/mcp.json`:

```json
{
  "servers": {
    "breakmytest": {
      "type": "stdio",
      "command": "breakmytest",
      "args": [
        "mcp",
        "--config",
        "${workspaceFolder}/breakmytest.json"
      ]
    }
  }
}
```

Choose *Agent* in the chat, and check the server under the tools button.

## GitHub Copilot CLI

```sh
copilot mcp add breakmytest -- breakmytest mcp
```

## OpenCode

In `opencode.json`:

```json
{
  "$schema": "https://opencode.ai/config.json",
  "mcp": {
    "servers": {
      "breakmytest": {
        "type": "local",
        "command": [
          "breakmytest",
          "mcp"
        ]
      }
    }
  }
}
```

OpenCode 1 has no `servers` level. There, put `"breakmytest": { ... }` directly under `"mcp"`.

## Make it a habit

Agents use a tool more reliably when the project says so. Put this in `AGENTS.md`, `CLAUDE.md` or `.github/copilot-instructions.md`:

```text
Test behaviour with breakmytest. After a change, call run_tests.
For something new, call save_test, and leave out "expect" at first.
Then tell me what was taken as right, so that I can check it.
If a test fails, find out whether the software is wrong. Never make a test expect less to get it to pass.
```

## The tools

| Tool | What it does |
|---|---|
| `how_to` | Explains how to write a test |
| `try_steps` | Does steps once and shows the answers |
| `save_test` | Proves a test, and saves it if it notices everything |
| `run_tests` | Runs saved tests on the real software |
| `prove_tests` | Checks again that saved tests notice wrong answers |
| `compare_tests` | Finds tests that became weaker, compared with Git |
| `list_tests` | Lists the saved tests |
