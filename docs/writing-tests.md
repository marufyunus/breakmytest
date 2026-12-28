# Writing tests

`breakmytest howto` prints this text too, and agents get it from the tool `how_to`.

<!-- howto -->
```text
A step does one thing, and is one of:
  {"run": ["./backup.sh", "--all"], "stdin": "...", "folder": "sub"}     a program, without a shell
  {"http": "POST /users", "send": {"name": "Ann"}, "headers": {}}         a web API. "/..." is added to url of the configuration
  {"ssh": "core-sw1", "command": "show lacp interfaces ae0"}              a server of the configuration
More fields of a step:
  "name"                  what it does, in a few words
  "expect"                what has to come back. Leave it out to have it written from the real answer
  "keep"                  {"id": "json.id"} makes {{id}} available to later steps and to cleanup
  "ignore"                {"json.created": "why it does not matter"}. A reason is needed. {"*": "why"} ignores all that expect does not look at.
                          {"stdout: Last change*": "why"} ignores lines
  "wait_up_to_seconds"    try again until it fits, for things that take time
  "timeout_seconds"       for one answer, 30 without it
cleanup is a list of steps that always run at the end. {{unique}} is a new word in every run, for names. {{secret.name}} is a secret of the configuration.

What answers look like:
  run, ssh   exit, stdout, stderr. If the output is JSON, it is json instead of stdout
  http       status, headers.content-type, json or body
  Without a check, exit has to be 0 and status a success.
expect names places in the answer: "json.items.0.name", or "json.items.*.name" for all entries. A plain value has to be the same. Checks:
  {"any": "number"}                              is a value of this kind: text (not empty), number, bool, list, object or value
  {"contains": "done"}                           is a text with this in it, or a list with this entry. A list means all of them
  {"count": 3}                                   is a list with this many entries. Takes a number, or min and max
  {"equals": {"a": 1}}                           is exactly this, also for lists and objects
  {"has_lines": ["Done"]}                        is a text that has each of these lines. <any> stands for anything
  {"lacks": "warning"}                           is a text or list without this
  {"lines": ["Files: <any>", "Done"]}            is a text with exactly these lines. <any> stands for anything
  {"matches": "^v[0-9]+$"}                       is a text that fits this regular expression
  {"max": 200}                                   is a number, at most this
  {"min": 100}                                   is a number, at least this
  {"not": "error"}                               is anything but this
  {"one_of": ["a", "b"]}                         is one of these values
  {"times": {"Collecting": 2}}                   is a text in which each of these appears this often

Example:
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
<!-- /howto -->

## The configuration

`breakmytest.json` belongs to a person. Tests can only use what it allows.

| Field | What it is |
|---|---|
| `folder` | Where tests are saved, beside the configuration |
| `url` | The address of your software. `"GET /users"` is added to it |
| `allow.commands` | Programs that tests may run, by their first words. `"git status"` allows `git status -s`, but not `git push`. A shell such as `sh` allows everything |
| `allow.urls` | More addresses that tests may reach |
| `servers` | Machines for `ssh`, with `host`, and `port`, `user`, `key` or `password` if needed |
| `vars` | Values for `{{name}}` |
| `secrets` | Values for `{{secret.name}}`, each from a variable (`"env"`) or a file (`"file"`) |

SSH uses the `ssh` program of your system with its keys and settings. A server has to be known: connect once by hand.

## What is stored

Each test has a file with the answers it was proved with, in `answers`. Commit both, as `prove` and `compare` need them. Values under names such as `password`, `token` or `cookie` are left out, wherever else they appear in the answers. Look through other private data before you commit it.

## What counts as a wrong answer

For each value: that it is missing, empty or different. For lists: that they are empty, one entry short or one too long. For lines of text: that they are missing, or that a number or a word such as `up`, `ok` or `enabled` is different. For limits such as `min`: a value far outside of what was seen.

Values that changed between the two runs only have to be there and be of the right kind. Two runs a second apart can't show what changes slowly, such as days left or free space. Look for these when a test is saved, and use a limit instead.
