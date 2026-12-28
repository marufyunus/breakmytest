# Examples

Each example shows what you could say to an agent, what it sends, and what comes back. On the command line, put the test in a file and run `breakmytest save FILE`.

## A web API

> *"Test that creating a user works."*

The agent leaves out `expect`, as it doesn't know the exact answer yet:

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
      "keep": {
        "id": "json.id"
      }
    },
    {
      "name": "read it back",
      "http": "GET /users/{{id}}"
    }
  ],
  "cleanup": [
    {
      "http": "DELETE /users/{{id}}"
    }
  ]
}
```

`{{unique}}` is a new name in every run, and `keep` remembers the number of the new user for the next steps. What was taken from the software is shown, so that the agent or you can check it:

```text
ACCEPTED  create a user: noticed 23 of 23 wrong answers
  file    breakmytest/create-a-user.json
I took this from the software as it is now. Check that it is right ...
  POST /users
    {
      "json.created": {
        "any": "text"
      },
      "json.id": {
        "any": "number"
      },
      "json.name": "{{unique}}",
      "json.role": "admin",
      "status": 201
    }
  read it back
    {
      "json.created": {
        "any": "text"
      },
      "json.id": "{{id}}",
      ...
```

## A script

> *"Write a test for backup.sh. It should copy at least 100 files."*

If the output is JSON, checks can name its parts. Other output is checked line by line.

```json
{
  "test": "nightly backup",
  "steps": [
    {
      "run": [
        "./backup.sh"
      ],
      "expect": {
        "json.state": "ok",
        "json.files": {
          "min": 100
        },
        "json.finished": {
          "any": "text"
        }
      }
    }
  ]
}
```

Weeks later the script breaks and copies one file. An agent "fixes" the test by changing 100 to 1. The test passes again, but the comparison with Git doesn't:

```console
$ breakmytest compare main
WEAKER    nightly backup
  weaker  ./backup.sh: it no longer notices when json.files is 0.01 times as much or 0.1 times as much or 0.5 times as much or as low as 15
  now     ./backup.sh: json.files expected {"min":100}, and now {"min":1}
A person has to decide whether this is right.
```

## A switch

> *"Check that both links of ae0 on core-sw1 are up, and keep it as a test."*

The configuration names the switch. How to sign in stays there, and the agent never sees it:

```json
{
  "allow": {
    "commands": [],
    "urls": []
  },
  "servers": {
    "core-sw1": {
      "host": "10.0.0.2",
      "user": "monitor",
      "password": {
        "env": "SWITCH_PASSWORD"
      }
    }
  }
}
```

A test that only looks for `ae0` in the output is rejected. The name is still there when a link is down:

```text
REJECTED  uplink is healthy: noticed 4 of 14 wrong answers
  MISSED  stdout, line "xe-0/0/1 Current Fast periodic Collecting distributing" is never checked
  MISSED  stdout, line "xe-0/0/2 Current Fast periodic Collecting distributing" is never checked
```

This one counts the links that work, and says why the rest may be ignored:

```json
{
  "test": "uplink is healthy",
  "steps": [
    {
      "ssh": "core-sw1",
      "command": "show lacp interfaces ae0",
      "expect": {
        "stdout": {
          "times": {
            "Collecting distributing": 2
          }
        }
      },
      "ignore": {
        "*": "Only the state of the members matters"
      }
    }
  ]
}
```

When a link goes down:

```console
$ breakmytest run
FAILED    uplink is healthy
  step    core-sw1: show lacp interfaces ae0
  wrong   stdout has "Collecting distributing" 1 times, not 2
```

On Junos, `show lacp interfaces ae0 | display json` gives JSON, whose parts can be named one by one.

## Something that takes time

> *"Start the VM and test that its website comes up within three minutes."*

```json
{
  "test": "the web VM starts",
  "steps": [
    {
      "run": [
        "./vm.sh",
        "start",
        "web"
      ]
    },
    {
      "http": "GET http://web.example.com/health",
      "wait_up_to_seconds": 180,
      "expect": {
        "status": 200,
        "json.state": "healthy"
      }
    }
  ],
  "cleanup": [
    {
      "run": [
        "./vm.sh",
        "stop",
        "web"
      ]
    }
  ]
}
```
