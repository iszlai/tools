Feature: Work threads
  A task is a th issue, a git worktree and a tmux session running claude.

  Background:
    Given a fresh coord data dir and a git repo with an initial commit

  Scenario: Creating a task sets up issue, worktree, session and boot files
    When I create a task titled "Fix the Flaky Login Test!" with prompt "Investigate why login_test flakes on CI"
    Then a th issue exists with status "doing" and label "coord"
    And a worktree exists on branch "coord/th-1-fix-the-flaky-login-test"
    And a live tmux session "coord-TH-1" runs in the worktree with COORD_TASK "TH-1"
    And boot.md and handoff.md exist for the task
    And the fake claude received a boot prompt containing "Investigate why login_test flakes on CI"

  Scenario: List reports whether the session is live
    Given I create a task titled "Listing" with prompt "list me"
    When I list tasks
    Then the list has 1 task "TH-1" with SessionLive true
    When the tmux session "coord-TH-1" is killed
    And I list tasks
    Then the list has 1 task "TH-1" with SessionLive false

  Scenario: A non-git repo path fails cleanly
    When I create a task titled "Nope" with prompt "x" in a non-git directory
    Then creation fails with an error mentioning "not a git repository"
    And no th issue is in status "doing"
    And no worktree directory exists
