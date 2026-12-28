<h1 align="center">breakmytest</h1>

<p align="center"><b>Your AI agent says it's tested. This proves the test would notice.</b></p>

<p align="center">
  <a href="https://github.com/marufyunus/breakmytest/actions/workflows/ci.yml"><img src="https://github.com/marufyunus/breakmytest/actions/workflows/ci.yml/badge.svg" alt="CI"></a>
  <a href="https://github.com/marufyunus/breakmytest/releases/latest"><img src="https://img.shields.io/github/v/release/marufyunus/breakmytest" alt="Release"></a>
  <a href="LICENSE"><img src="https://img.shields.io/badge/license-Apache%202.0-blue" alt="License"></a>
</p>

You don't trust a smoke alarm because it is quiet. You press the button and listen for the beep. **breakmytest presses that button on your tests.** It breaks the answers of your software on purpose, and saves a test only if the test notices.

It tests programs, web APIs, servers and network devices from the outside, so the language they are written in doesn't matter. AI agents use it over [MCP](https://modelcontextprotocol.io), people and CI on the command line.

![A weak test is rejected with reasons, a strong one is accepted](docs/demo.svg)

## How it works

![Use the software, remember the answer, break the answer. If the test notices, it is saved. If not, it is sent back](docs/how-it-works.svg)

Both tests below pass on a normal day, and nobody can tell them apart. Only the right one would notice that Ann became a guest:

![A weak test misses two of four wrong answers, a strong one notices all](docs/weak-and-strong.svg)

The answers are broken on paper: breakmytest alters what it recorded. It never damages your software.

## With an AI agent

You ask in your own words. The agent does the rest, and can't talk its way past the proof:

![You ask the agent, the agent saves a test with breakmytest, and later finds a bug with it](docs/with-ai.svg)

Things you can ask:

- *"Test that creating, reading and deleting a user works."*
- *"Write a test for backup.sh. It should copy at least 100 files."*
- *"Check that both links of ae0 on core-sw1 are up, and keep it as a test."*
- *"Run all tests. If one fails, find out whether the code or the test is wrong."*
- *"Which of our tests are too weak? Make them stronger."*

And when an agent weakens a test to get it to pass, that is found too:

![An agent bends a test, and breakmytest compare reports it as weaker](docs/guard.svg)

## Get started

**1. Install it.** Download the file for your system from the [latest release](https://github.com/marufyunus/breakmytest/releases/latest). It is one program that needs nothing else. On Linux:

```sh
curl -fLo breakmytest https://github.com/marufyunus/breakmytest/releases/latest/download/breakmytest-linux-amd64
chmod +x breakmytest
sudo mv breakmytest /usr/local/bin/
```

**2. Say what may be tested.** In your project, `breakmytest init` writes `breakmytest.json`. Set the address of your software, or the programs that tests may run:

```json
{
  "folder": "breakmytest",
  "url": "http://127.0.0.1:8080",
  "allow": {
    "commands": [
      "./backup.sh"
    ],
    "urls": []
  }
}
```

**3. Connect your agent**, for example Claude Code:

```sh
claude mcp add breakmytest -- breakmytest mcp
```

[Connecting agents](docs/clients.md) covers GitHub Copilot, OpenCode and others.

**4. Ask:** *"Use breakmytest to test that creating a user works."*

No agent at hand? The [sample shop](examples/shop) takes two minutes on the command line.

## What a test looks like

A saved test is a short JSON file in your repository. You can read it, change it and review it like any other file:

```json
{
  "test": "create a user",
  "steps": [
    {
      "http": "POST /users",
      "send": {
        "name": "{{unique}}",
        "role": "admin"
      },
      "expect": {
        "status": 201,
        "json.id": {
          "any": "number"
        },
        "json.name": "{{unique}}",
        "json.role": "admin"
      },
      "keep": {
        "id": "json.id"
      }
    }
  ],
  "cleanup": [
    {
      "http": "DELETE /users/{{id}}"
    }
  ]
}
```

You rarely write `expect` yourself. Leave it out, and breakmytest does the steps twice, takes over what stays the same, and checks only the kind of what changes, such as times and numbers. [Examples](docs/examples.md) shows an API, a script and a switch. [Writing tests](docs/writing-tests.md) explains every check.

## In CI

```sh
breakmytest run --junit report.xml     # does the software still work?
breakmytest prove                      # would the tests notice if not?
breakmytest compare origin/main        # did somebody make a test weaker?
```

Each one ends with an error if the answer is bad. No AI is involved.

## How it is built

![An AI agent and the command line use one program with four parts, which reaches your software through connectors](docs/architecture.svg)

- **Only what you allow.** Tests run only the programs and reach only the addresses and servers in `breakmytest.json`. An agent can't change that through breakmytest.
- **Secrets stay out.** A test names a secret, and never holds it. Passwords, tokens and cookies in answers are not stored.
- **It cleans up.** `cleanup` runs after every test, also after one that failed.

## What it can't do

- **Know what is right.** If the software is wrong when you save a test, the test takes that over. That is why breakmytest shows what it took, for you to check.
- **Know what you forgot.** It proves that a test notices wrong answers to the questions it asks. It can't tell that a question is missing.
- **See a browser.** For clicking through web pages, use Playwright beside it.
- **Undo what steps do.** A test that creates a VM really creates one. Give it a cleanup step.

## License

[Apache 2.0](LICENSE). Copyright 2026 Maruf Yunus.
