# Contributing

Bug reports, ideas and pull requests are welcome.

```sh
git clone https://github.com/marufyunus/breakmytest
cd breakmytest
go vet ./...
go test ./...
```

One test uses the official MCP client: `pip install "mcp>=2"`. It is skipped without it.

A few ground rules:

- A false alarm is as bad as a miss. People stop listening to a tool that complains about nothing.
- Say what is missed in words that lead to the check that is needed.
- A new way to break an answer needs a test that shows what it finds, and one that shows when it stays quiet.
- Proving never touches the software.
- Secrets never get into a test, a recorded answer or an error.
- Only the standard library.
- After a change to the format, run `UPDATE=1 go test -run TestReference .` to write `docs/writing-tests.md` again.
- Submit only work you have the right to license under Apache 2.0.
