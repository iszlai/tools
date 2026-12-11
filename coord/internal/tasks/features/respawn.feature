Feature: Handoff and respawn
  A task's claude session can be restarted with a fresh context. The new session boots from the
  handoff plus facts the app gathers itself.

  Background:
    Given a fresh coord data dir and a git repo with a running task "Fix the flaky login test"
    And the handoff says "DECISION: retry with exponential backoff"
    And the worktree has an uncommitted file "dirty-marker.txt"
    And a previous transcript exists for the task

  Scenario: Hard respawn replaces the session and boots from handoff and facts
    When I respawn the task hard
    Then the tmux session was replaced by a new live one
    And the claude session id changed
    And the respawn file and the new claude's prompt contain:
      | Fix the flaky login test                 |
      | DECISION: retry with exponential backoff |
      | dirty-marker.txt                         |
      | git log --oneline                        |
      | worker contract                          |
      | .jsonl                                   |
    And a "respawned" event exists with payload containing '"graceful":false'

  Scenario: Graceful respawn asks for a handoff update and proceeds once the Stop hook fires
    When I respawn the task gracefully while the Stop hook fires
    Then the old session was asked to update the handoff
    And a "respawned" event exists with payload containing '"timed_out":false'
    And the tmux session was replaced by a new live one
    And the task showed as respawning while it ran and not after

  Scenario: Graceful respawn times out without a Stop hook and still respawns
    When I respawn the task gracefully with no Stop hook and a 1s timeout
    Then the old session was asked to update the handoff
    And a "respawn-timeout" event exists with payload containing 'did not update handoff'
    And a "respawned" event exists with payload containing '"timed_out":true'
    And the tmux session was replaced by a new live one

  Scenario: Recover after the tmux session died resumes the same conversation
    Given the task's tmux session was killed
    When I recover the task
    Then the task's session is live again
    And the claude session id is unchanged
    And claude was started with "--resume" and the old session id
    And a "recovered" event exists with payload containing ''

  Scenario: Recover without the old transcript starts fresh from the handoff
    Given the task's tmux session was killed
    And the previous transcript is gone
    When I recover the task
    Then the task's session is live again
    And the claude session id changed
    And a "respawned" event exists with payload containing '"graceful":false'
