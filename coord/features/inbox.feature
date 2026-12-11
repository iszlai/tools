Feature: Waiting on me
  Claude Code hooks tell coord when a worker is busy, blocked or done; the inbox lists what needs the user.

  Background:
    Given a fresh coord data dir with a task "TH-1"

  Scenario: The generated hook settings are valid and run the coord binary by absolute quoted path
    When I generate the hook settings for a binary in a path with spaces
    Then the settings are valid JSON with hooks for UserPromptSubmit, PreToolUse, Notification, Stop and PreCompact
    And every hook command starts with the quoted absolute binary path
    And Stop also runs handoff-check and PreCompact runs handoff-check with --precompact
    And rewriting the unchanged settings does not touch the file

  Scenario: A permission notification puts the task in waiting and opens one inbox item
    When the hook receives a "Notification" event with message "Claude needs your permission to use Bash"
    Then task "TH-1" has state "waiting"
    And there is 1 open inbox item for "TH-1" of kind "needs-answer" with detail "Claude needs your permission to use Bash"

  Scenario: Repeated notifications dedupe and keep the latest detail
    When the hook receives a "Notification" event with message "first question"
    And the hook receives a "Notification" event with message "second question"
    Then there is 1 open inbox item for "TH-1" of kind "needs-answer" with detail "second question"

  Scenario: The idle "waiting for your input" reminder after a turn adds no second item
    Given a transcript whose last assistant message is "All done. The refactor is in place and tests pass."
    When the hook receives a "Stop" event with message ""
    And the hook receives a "Notification" event with message "Claude is waiting for your input"
    Then task "TH-1" has state "idle"
    And there is 1 open inbox item for "TH-1" of kind "update" with detail "All done."

  Scenario: Tool use or a new prompt means the worker is going again
    Given the hook received a "Notification" event with message "need input"
    When the hook receives a "PreToolUse" event with message ""
    Then task "TH-1" has state "working"
    And there are 0 open inbox items
    When the hook receives a "Stop" event with message ""
    And the hook receives a "UserPromptSubmit" event with message ""
    Then task "TH-1" has state "working"
    And there are 0 open inbox items

  Scenario: Stop reports the last assistant text from the transcript
    Given a transcript whose last assistant message is "All done. The refactor is in place and tests pass."
    When the hook receives a "Stop" event with message ""
    Then task "TH-1" has state "idle"
    And there is 1 open inbox item for "TH-1" of kind "update" with detail "All done."

  Scenario: Stop without a readable transcript falls back to a plain detail
    When the hook receives a "Stop" event with message ""
    Then there is 1 open inbox item for "TH-1" of kind "update" with detail "Finished its turn"

  Scenario: An update shows the first sentence of a markdown reply as plain text
    When the hook receives a "Stop" event with last message "**PR #1779 merged** at 09:59 UTC, but it isn't [live](https://x) yet. - **Live version:** older"
    Then there is 1 open inbox item for "TH-1" of kind "update" with detail "PR #1779 merged at 09:59 UTC, but it isn't live yet."

  Scenario: What the worker asks for becomes the turn's item, with its kind
    When the worker asks "deploy" "PR #1779 is merged but not live; start a release."
    And the hook receives a "Stop" event with message ""
    Then there is 1 open inbox item for "TH-1" of kind "needs-deploy" with detail "PR #1779 is merged but not live; start a release."
    When the hook receives a "UserPromptSubmit" event with message ""
    Then there are 0 open inbox items
    When the hook receives a "Stop" event with message ""
    Then there is 1 open inbox item for "TH-1" of kind "update" with detail "Finished its turn"

  Scenario: An unknown ask kind is rejected
    When the worker asks "please" "do something"
    Then the ask failed

  Scenario: PRs mentioned in the conversation are linked to the task
    Given the task's repo has origin "git@github.com:acme/widgets.git"
    And a transcript whose last assistant message is "Opened https://github.com/acme/other/pull/7 for the client."
    When the hook receives a "UserPromptSubmit" event with prompt "please review PR #1779"
    And the hook receives a "Stop" event with message ""
    Then task "TH-1" has linked PRs "https://github.com/acme/other/pull/7, https://github.com/acme/widgets/pull/1779"

  Scenario: Hook events are recorded and items can be dismissed
    When the hook receives a "Notification" event with message "hello"
    Then the event log for "TH-1" contains "hook:Notification"
    When I dismiss the open inbox item
    Then there are 0 open inbox items

  Scenario: Without COORD_TASK the hook does nothing and exits 0
    When the hook command runs as a subprocess without COORD_TASK and a "Notification" payload
    Then the process exits 0
    And there are 0 open inbox items

  Scenario: The hook command as a subprocess updates state and exits 0
    When the hook command runs as a subprocess for "TH-1" with a "Notification" payload "subprocess ask"
    Then the process exits 0
    And task "TH-1" has state "waiting"
    And there is 1 open inbox item for "TH-1" of kind "needs-answer" with detail "subprocess ask"

  Scenario: Garbage input never fails the hook
    When the hook command runs as a subprocess for "TH-1" with garbage on stdin
    Then the process exits 0
