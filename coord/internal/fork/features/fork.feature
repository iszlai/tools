Feature: Fork a task and let tasks talk to each other

  Background:
    Given a repo and a fake claude that just echoes its input
    And a task "TH-1" titled "Build the thing"

  Scenario Outline: Forking creates a child with its own worktree and the right th edge
    When "TH-1" forks "Deploy PR" with relation "<relation>"
    Then "TH-2" is a child of "TH-1" with its own worktree, branch and live session
    And the boot prompt of "TH-2" contains "Forked from TH-1 'Build the thing'. Read its handoff first: `coord show TH-1`."
    And "TH-2" is blocked by "<child blocked by>"
    And "TH-1" is blocked by "<parent blocked by>"
    And "TH-1" has a th comment containing "forked TH-2"
    And "TH-2" has a th comment containing "forked from TH-1"

    Examples:
      | relation     | child blocked by | parent blocked by |
      | none         | nothing          | nothing           |
      | parent-waits | nothing          | TH-2              |
      | after-parent | TH-1             | nothing           |

  Scenario: Fork rejects an unknown relation
    When "TH-1" forks "Bad" with relation "sideways"
    Then forking failed mentioning "unknown relation"

  Scenario: show prints what another task needs to know
    Given the handoff of "TH-1" says "Decided to use a token bucket"
    When "TH-1" forks "Deploy PR" with relation "parent-waits"
    And I run show for "TH-1"
    Then the show output contains "# TH-1: Build the thing"
    And the show output contains "stage: working"
    And the show output contains "children: TH-2"
    And the show output contains "blocked-by: TH-2"
    And the show output contains "Decided to use a token bucket"
    And the show output contains "forked TH-2"

  Scenario: Messages wait for an idle target and are typed in once
    Given a task "TH-2" titled "Other"
    And the worker of "TH-2" is "working"
    When "TH-1" messages "TH-2" saying "please rebase"
    And "TH-1" messages "TH-2" saying "and then rerun CI"
    And coord runs a delivery pass
    Then "TH-2" has 2 undelivered messages
    And the session of "TH-2" does not show "coord msg from TH-1"
    When the worker of "TH-2" is "idle"
    And coord runs a delivery pass
    Then the session of "TH-2" shows "coord msg from TH-1: please rebase"
    And "TH-2" has 1 undelivered messages
    And "TH-2" has state "working"
    And the session of "TH-2" does not show "and then rerun CI"
    When the worker of "TH-2" is "idle"
    And coord runs a delivery pass
    Then the session of "TH-2" shows "coord msg from TH-1: and then rerun CI"
    And "TH-2" has 0 undelivered messages

  Scenario: The sixth message in ten minutes is refused and flagged in the inbox
    Given a task "TH-2" titled "Other"
    When "TH-1" messages "TH-2" 5 times
    Then every message was accepted
    When "TH-1" messages "TH-2" saying "one more"
    Then the message was refused mentioning "rate limit"
    And "TH-2" has 5 undelivered messages
    And the inbox has an open "message" item saying "TH-1 is messaging TH-2 a lot; check for a loop"

  Scenario: Dependents hear once when what they wait on is merged
    When "TH-1" forks "Follow-up" with relation "after-parent"
    And the worker of "TH-2" is "idle"
    And coord runs a delivery pass
    Then "TH-2" has 0 undelivered messages
    When the stage of "TH-1" becomes "merged"
    And coord runs a delivery pass
    Then the session of "TH-2" shows "TH-1 'Build the thing' is merged — you may be unblocked."
    When the worker of "TH-2" is "idle"
    And coord runs a delivery pass
    Then "TH-2" has received 1 messages from "coord"
