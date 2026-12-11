Feature: PR tracking
  coord watches the GitHub PR of each task, moves its stage and raises inbox items.

  Background:
    Given a task "TH-1" with a fake gh and a fake claude that just echoes its input

  Scenario: No PR leaves the task working with an empty inbox
    Given GitHub has no PR for the branch
    When coord checks the PR of "TH-1"
    Then the stage of "TH-1" is "working"
    And the inbox has 0 open items

  Scenario: A new PR is stored, staged and announced once
    Given GitHub has PR #12 "OPEN" with review "" and CI "PENDING" and 0 unresolved threads
    When coord checks the PR of "TH-1"
    And coord checks the PR of "TH-1"
    Then "TH-1" has PR #12 state "OPEN" CI "PENDING" review "" unresolved 0
    And the stage of "TH-1" is "pr-open"
    And the inbox has 1 open "needs-post" item saying "Post PR #12 for review"
    And the inbox has 1 open items

  Scenario: Unresolved threads move the task to in-review and clear when resolved
    Given GitHub has PR #12 "OPEN" with review "REVIEW_REQUIRED" and CI "SUCCESS" and 2 unresolved threads
    When coord checks the PR of "TH-1"
    Then the stage of "TH-1" is "in-review"
    And the inbox has 1 open "needs-review" item saying "2 unresolved review threads"
    When GitHub has PR #12 "OPEN" with review "REVIEW_REQUIRED" and CI "SUCCESS" and 0 unresolved threads
    And coord checks the PR of "TH-1"
    Then the inbox has 0 open "needs-review" items

  Scenario: Failing CI raises a review item
    Given GitHub has PR #12 "OPEN" with review "" and CI "FAILURE" and 0 unresolved threads
    When coord checks the PR of "TH-1"
    Then the inbox has 1 open "needs-review" item saying "CI failing"

  Scenario: Approved and green is ready to merge
    Given GitHub has PR #12 "OPEN" with review "APPROVED" and CI "SUCCESS" and 0 unresolved threads
    When coord checks the PR of "TH-1"
    Then the stage of "TH-1" is "approved"
    And the inbox has 1 open "needs-approval" item saying "Ready to merge"

  Scenario: Merging resolves items and the stage never goes back
    Given GitHub has PR #12 "OPEN" with review "APPROVED" and CI "FAILURE" and 1 unresolved threads
    When coord checks the PR of "TH-1"
    Given GitHub has PR #12 "OPEN" with review "APPROVED" and CI "SUCCESS" and 0 unresolved threads
    When coord checks the PR of "TH-1"
    Then the inbox has 1 open "needs-approval" item saying "Ready to merge"
    Given GitHub has PR #12 "MERGED" with review "APPROVED" and CI "SUCCESS" and 0 unresolved threads
    When coord checks the PR of "TH-1"
    Then the stage of "TH-1" is "merged"
    And the inbox has 0 open "needs-approval" items
    And the inbox has 0 open "needs-review" items
    Given GitHub has PR #12 "OPEN" with review "" and CI "PENDING" and 0 unresolved threads
    When coord checks the PR of "TH-1"
    Then the stage of "TH-1" is "merged"

  Scenario: gh failing is not fatal
    Given gh is broken
    When coord checks the PR of "TH-1"
    Then the check reported an error
    And the stage of "TH-1" is "working"

  Scenario: Address comments types the request into the worker session
    Given GitHub has PR #12 "OPEN" with review "REVIEW_REQUIRED" and CI "FAILURE" and 3 unresolved threads
    When coord checks the PR of "TH-1"
    And I ask "TH-1" to address the comments
    Then the session of "TH-1" shows "There are 3 unresolved review threads and CI is failure on PR #12"
    And the session of "TH-1" shows "pr-reviewer-responder"

  Scenario: Merge conflicts are handed to an idle worker once per head commit
    Given GitHub has PR #12 "OPEN" with review "" and CI "SUCCESS" and 0 unresolved threads
    And GitHub reports the PR as conflicting at head "aaa111"
    And the worker of "TH-1" is "working"
    When coord checks the PR of "TH-1"
    Then coord asked "TH-1" to resolve conflicts 0 times
    And "TH-1" has merge state "DIRTY"
    Given the worker of "TH-1" is "idle"
    When coord checks the PR of "TH-1"
    And coord checks the PR of "TH-1"
    Then coord asked "TH-1" to resolve conflicts 1 times
    And the session of "TH-1" shows "has merge conflicts with main"
    Given GitHub reports the PR as conflicting at head "bbb222"
    When coord checks the PR of "TH-1"
    Then coord asked "TH-1" to resolve conflicts 2 times

  Scenario: Someone else's PR mentioned in the conversation drives the stage only
    Given GitHub has no PR for the branch
    And the conversation mentions PR #1779 "MERGED" by "someone" merged after the task started
    When coord checks the PR of "TH-1"
    Then the stage of "TH-1" is "merged"
    And the inbox has 0 open items

  Scenario: A PR merged before the task started is only a reference
    Given GitHub has no PR for the branch
    And the conversation mentions PR #1500 "MERGED" by "me" merged before the task started
    When coord checks the PR of "TH-1"
    Then the stage of "TH-1" is "working"

  Scenario: My open PR from another branch is tracked like the task's own, ahead of a merged one
    Given GitHub has no PR for the branch
    And the conversation mentions PR #1780 "OPEN" by "me"
    And the conversation mentions PR #1778 "MERGED" by "me" merged after the task started
    When coord checks the PR of "TH-1"
    Then the stage of "TH-1" is "pr-open"
    And the inbox has 1 open "needs-post" item saying "Post PR #1780 for review"

