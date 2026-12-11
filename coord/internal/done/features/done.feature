Feature: Done closes a finished task
  Done optionally asks the worker to capture the task to the vault, then kills the session, removes the
  worktree (keeping the branch), marks the th issue done, and closes the task out in coord.db.

  Background:
    Given a repo, a temp vault and a fake claude that echoes its input
    And a running task "TH-1" titled "Rate limiter for the export API"
    And "TH-1" has an open "needs-review" inbox item

  Scenario: Done with capture sends the done prompt and waits for idle
    When I press Done on "TH-1" with capture while the Stop hook fires
    Then the session of "TH-1" was sent the done prompt mentioning "capture-session"
    And Done waited for the worker to go idle
    And Done succeeded
    And the tmux session of "TH-1" is gone
    And the worktree of "TH-1" is removed
    And the branch of "TH-1" still exists
    And the th issue "TH-1" is done
    And the stage of "TH-1" is "done"
    And "TH-1" has no open inbox items
    And a "done" event for "TH-1" has payload containing '"captured":true'

  Scenario: Done without capture closes the task straight away
    When I press Done on "TH-1" without capture
    Then Done succeeded
    And the session of "TH-1" was not sent the done prompt
    And the tmux session of "TH-1" is gone
    And the worktree of "TH-1" is removed
    And the branch of "TH-1" still exists
    And the th issue "TH-1" is done
    And the stage of "TH-1" is "done"
    And "TH-1" has no open inbox items
    And a "done" event for "TH-1" has payload containing '"captured":false'

  Scenario: A dirty worktree stops Done with a clear error; re-running after cleaning succeeds
    Given the worktree of "TH-1" has an uncommitted file "notes.txt"
    When I press Done on "TH-1" without capture
    Then Done failed mentioning "uncommitted changes"
    And Done failed mentioning "notes.txt"
    And the worktree of "TH-1" still exists with "notes.txt"
    And the tmux session of "TH-1" is still live
    And the th issue "TH-1" is not done
    And the stage of "TH-1" is "working"
    And "TH-1" has 1 open inbox item
    When the file "notes.txt" is committed in the worktree of "TH-1"
    And I press Done on "TH-1" without capture
    Then Done succeeded
    And the worktree of "TH-1" is removed
    And the branch of "TH-1" still exists
    And the th issue "TH-1" is done
    And the stage of "TH-1" is "done"

  Scenario: Capture is sent only once across re-runs
    Given the worktree of "TH-1" has an uncommitted file "notes.txt"
    When I press Done on "TH-1" with capture while the Stop hook fires
    Then Done failed mentioning "uncommitted changes"
    And the session of "TH-1" was sent the done prompt 1 time
    When the file "notes.txt" is committed in the worktree of "TH-1"
    And I press Done on "TH-1" with capture while the Stop hook fires
    Then Done succeeded
    And a "done" event for "TH-1" has payload containing '"captured":false'

  Scenario: A new task's boot prompt lists related vault notes
    Given the vault has a note "wiki/entities/rate-limiter.md" with heading "Rate limiter" and body "token bucket notes"
    When I create a task "TH-2" titled "Tune the rate limiter" with prompt "the export API is throttled"
    Then the boot prompt of "TH-2" contains "## Related vault notes"
    And the boot prompt of "TH-2" contains "- wiki/entities/rate-limiter.md — Rate limiter"
