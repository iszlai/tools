Feature: Orchestrator pane, coord brief and coord new

  Background:
    Given a data dir, a repo and a fake claude that records how it was started

  Scenario: Starting launches the pinned session in the data dir
    When I start the orchestrator
    Then the orchestrator session is live
    And claude was started 1 time
    And claude ran in the data dir
    And claude's env has COORD_DATA set to the data dir
    And claude's env has no COORD_TASK
    And the latest claude prompt contains "# coord orchestrator"
    And the latest claude prompt contains "/orchestrator/handoff.md"
    And the latest claude prompt contains "## Your handoff"
    And the latest claude prompt contains "## Tasks (0 open)"

  Scenario: Starting again while the session is live does nothing
    Given I start the orchestrator
    When I start the orchestrator
    Then claude was started 1 time
    And the orchestrator session is live

  Scenario: coord brief summarises tasks, inbox, th next and the log
    Given a task "TH-1" titled "Build the thing"
    And the inbox has a "needs-review" item for "TH-1" saying "PR #3 needs review"
    And the captain's log has an entry "Chose sqlite for state"
    When I run coord "brief"
    Then the command succeeded
    And the output contains "## Tasks (1 open)"
    And the output contains "- TH-1 \"Build the thing\" status=doing stage=working"
    And the output contains "## Inbox (1 open)"
    And the output contains "needs-review (1):"
    And the output contains "  TH-1: PR #3 needs review"
    And the output contains "## th next"
    And the output contains "## Recent log"
    And the output contains "Chose sqlite for state"
    And the output is shorter than 60 lines

  Scenario: coord new creates a task like the UI does
    When I run coord new "Fix login" with prompt "Make login work again" in the repo
    Then the command succeeded
    And the output is "TH-1"
    And task "TH-1" is titled "Fix login" with a worktree and a live session

  Scenario: Hard respawn restarts claude in the same session with handoff and brief
    Given I start the orchestrator
    And the orchestrator handoff says "Remember the deploy freeze"
    And a task "TH-1" titled "Build the thing"
    When I respawn the orchestrator "hard"
    Then claude was started 2 times
    And the orchestrator session is live
    And the claude session id changed
    And the latest claude prompt contains "restarted with a fresh context"
    And the latest claude prompt contains "# coord orchestrator"
    And the latest claude prompt contains "Remember the deploy freeze"
    And the latest claude prompt contains "- TH-1 \"Build the thing\""

  Scenario: Graceful respawn asks for a handoff first and respawns after the timeout
    Given I start the orchestrator
    When I respawn the orchestrator "graceful"
    Then claude was started 2 times
    And claude's first run was asked to update its handoff
    And the orchestrator session is live
