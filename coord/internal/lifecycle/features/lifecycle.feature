Feature: Merge, deploy and verify
  coord merges the PR on a click, offers the deploy, follows the deploy PRs and sends the verify prompt.

  Background:
    Given a task "TH-1" with Linear id "ABC-1" at stage "approved" with PR #12, a fake gh and a private tmux

  Scenario: Merge runs gh with the squash method and resolves the merge item
    Given the inbox has a "needs-approval" item with key "merge"
    When I merge "TH-1"
    Then gh was called with "pr merge 12 --squash"
    And the stage of "TH-1" is "merged"
    And the inbox has 0 open "needs-approval" items

  Scenario: A refused merge surfaces gh's message and changes nothing
    Given gh refuses to merge with "Pull request is not mergeable: required approvals missing"
    When I merge "TH-1"
    Then the action failed saying "required approvals missing"
    And the stage of "TH-1" is "approved"

  Scenario: Tick raises needs-deploy once at stage merged
    Given the stage of "TH-1" is set to "merged"
    When the lifecycle ticks
    And the lifecycle ticks
    Then the inbox has 1 open "needs-deploy" item saying "Deploy repo (merged PR #12)"

  Scenario: Deploy types the command but does not run it
    Given the stage of "TH-1" is set to "merged"
    And the lifecycle ticks
    When I start the deploy of "TH-1"
    Then the deploy window shows "git switch main && git pull --ff-only && deploy-tool -t ABC-1" exactly once
    And the claude window exists
    And the deploy window is the current window
    And the inbox has 0 open "needs-deploy" items
    And the lifecycle ticks without raising needs-deploy again

  Scenario: Deploy PRs are detected, posted and followed to deployed
    Given the stage of "TH-1" is set to "merged"
    And I start the deploy of "TH-1"
    When the deploy window prints "https://github.com/acme/k8s/pull/77" and "https://github.com/acme/k8s/pull/78" and the own PR
    And the lifecycle ticks
    Then the stage of "TH-1" is "deploy-pr"
    And the deploy PRs of "TH-1" are "https://github.com/acme/k8s/pull/77,https://github.com/acme/k8s/pull/78"
    And the inbox has 1 open "needs-post" item with key "post-deploy"
    When GitHub reports deploy PR 77 as merged
    And the lifecycle ticks
    Then the stage of "TH-1" is "deploy-pr"
    When GitHub reports deploy PR 78 as merged
    And the lifecycle ticks
    Then the stage of "TH-1" is "deployed"
    And the inbox has 1 open "needs-verify" item

  Scenario: Verify sends the rendered prompt to the claude window
    Given the stage of "TH-1" is set to "deployed"
    When I verify "TH-1"
    Then the claude window shows "is deployed to live"
    And the stage of "TH-1" is "verifying"

  Scenario: Items the task has moved past are resolved on the next tick
    Given the inbox has a "needs-review" item with key "turn"
    And the inbox has a "needs-post" item with key "post-review"
    And the inbox has a "needs-deploy" item with key "deploy"
    And the inbox has a "needs-verify" item with key "verify"
    And the stage of "TH-1" is set to "deployed"
    When the lifecycle ticks
    Then the inbox has 0 open "needs-review" items
    And the inbox has 0 open "needs-post" items
    And the inbox has 0 open "needs-deploy" items
    And the inbox has 1 open "needs-verify" item

  Scenario: A done task's items are all resolved and no new ones are raised
    Given the inbox has a "needs-deploy" item with key "turn"
    And the inbox has a "message" item with key "msg"
    And the stage of "TH-1" is set to "done"
    When the lifecycle ticks
    Then the inbox has 0 open "needs-deploy" items
    And the inbox has 0 open "message" items
