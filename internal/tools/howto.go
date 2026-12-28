// Copyright 2026 Maruf Yunus
// SPDX-License-Identifier: Apache-2.0

package tools

import (
	"fmt"
	"strings"
)

const instructions = `breakmytest makes tests that can be trusted. It saves a test only after proving that the test notices wrong answers.
Work like this:
1. try_steps shows what the software really answers.
2. save_test runs the steps twice, writes expectations for steps without expect, alters the answers and looks whether the test notices. If it does not, it says what is missed: add checks to expect and save again.
3. Read what was taken as right. If the software was wrong at that moment, the test is wrong too. Say so, instead of saving it.
4. run_tests runs saved tests after every change.
If a test fails, find out whether the software is wrong before touching the test. Never make a test expect less only to get it to pass. how_to explains the format.`

const format = `A step does one thing, and is one of:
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
%s
Example:
%s`

const example = `{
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
}`

// HowTo explains the format of tests.
func HowTo() string {
	var b strings.Builder
	for _, c := range checkList() {
		fmt.Fprintf(&b, "  %-46s %s\n", c[0], c[1])
	}
	return fmt.Sprintf(format, b.String(), example)
}
