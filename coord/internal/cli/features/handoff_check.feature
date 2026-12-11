Feature: handoff-check hook
  The Stop hook nudges a worker whose handoff.md went stale while it kept editing; PreCompact logs context pressure.

  Background:
    Given a coord data dir with task "TH-7" whose handoff.md was last touched 45 minutes ago

  Scenario: Fresh handoff gives no output
    Given the handoff was touched 1 minute ago
    And the transcript shows an Edit tool call after the handoff mtime
    When the Stop hook runs
    Then there is no output

  Scenario: Stale handoff with edits since blocks
    Given the transcript shows an Edit tool call after the handoff mtime
    When the Stop hook runs
    Then the output is a block decision mentioning the handoff path

  Scenario: Stale handoff but no editing since gives no output
    Given the transcript shows only a Read tool call
    When the Stop hook runs
    Then there is no output

  Scenario: Edits older than the handoff do not count
    Given the transcript shows an Edit tool call before the handoff mtime
    When the Stop hook runs
    Then there is no output

  Scenario: stop_hook_active never blocks
    Given the transcript shows an Edit tool call after the handoff mtime
    When the Stop hook runs with stop_hook_active
    Then there is no output

  Scenario: Blocks are rate limited
    Given the transcript shows an Edit tool call after the handoff mtime
    When the Stop hook runs
    Then the output is a block decision mentioning the handoff path
    When the Stop hook runs 10 minutes later
    Then there is no output
    When the Stop hook runs 31 minutes later
    Then the output is a block decision mentioning the handoff path

  Scenario: No COORD_TASK means silent exit
    Given the transcript shows an Edit tool call after the handoff mtime
    When the Stop hook runs without COORD_TASK
    Then there is no output

  Scenario: PreCompact records an event
    When the PreCompact hook runs
    Then a "precompact" event exists for "TH-7"
    And there is no output
