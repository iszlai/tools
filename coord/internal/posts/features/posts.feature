Feature: Slack drafts and Linear link
  needs-post items render a Slack draft the user copies and posts by hand; coord never sends to Slack.
  Workers record the Linear ticket with `coord set`.

  Background:
    Given task "TH-3" titled "Fix the widget" with PR 42 at "https://github.com/acme/widgets/pull/42"
    And gh describes PRs with title "Widget fix" and body "## Summary\n<!-- template -->\n\n- Stops the widget from leaking"

  Scenario: coord set records the Linear ticket
    When the worker runs "coord set TH-3 linear=abc-123 linear_url=https://linear.app/acme/issue/ABC-123"
    Then the command succeeds
    And task "TH-3" has linear id "ABC-123" and linear url "https://linear.app/acme/issue/ABC-123"
    And a "linear-set" event exists for "TH-3"

  Scenario Outline: coord set rejects bad input
    When the worker runs "<cmd>"
    Then the command fails
    And task "TH-3" has linear id "" and linear url ""

    Examples:
      | cmd                                                  |
      | coord set TH-3 linear=GT123                           |
      | coord set TH-3 linear=ABC-123 linear_url=http://x.io   |
      | coord set TH-3 owner=me                               |
      | coord set TH-99 linear=ABC-1                           |
      | coord set TH-3                                        |

  Scenario: Review draft uses the task PR, gh summary and Linear id
    Given the worker ran "coord set TH-3 linear=ABC-123"
    And a needs-post item "post-review" for "TH-3"
    When I draft the post
    Then the draft channel is "#pr-reviews"
    And the draft contains "*Fix the widget* (widgets#42)"
    And the draft contains "https://github.com/acme/widgets/pull/42"
    And the draft contains "Widget fix — Stops the widget from leaking"
    And the draft contains "Ticket: ABC-123"

  Scenario: Summary falls back to the task title when gh fails
    Given gh is broken
    And a needs-post item "post-review" for "TH-3"
    When I draft the post
    Then the draft contains "https://github.com/acme/widgets/pull/42"
    And the draft does not contain "Widget fix"
    And the draft does not contain "Ticket:"

  Scenario: Team draft uses the deploy PRs
    Given task "TH-3" has deploy PRs "https://github.com/acme/deploy/pull/7,https://github.com/acme/deploy/pull/8"
    And a needs-post item "post-deploy" for "TH-3"
    When I draft the post
    Then the draft channel is "#deploys"
    And the draft contains "(deploy#7)"
    And the draft contains "https://github.com/acme/deploy/pull/7"
    And the draft contains "https://github.com/acme/deploy/pull/8"
    And the draft does not contain "https://github.com/acme/widgets/pull/42"

  Scenario: A template override in the data dir is used
    Given the prompt override "slack/review-request.md.tmpl" is "OVERRIDE {{.ID}} {{.PRNumber}}"
    And a needs-post item "post-review" for "TH-3"
    When I draft the post
    Then the draft body is "OVERRIDE TH-3 42"

  Scenario: Mark posted resolves the item and records the post
    Given a needs-post item "post-review" for "TH-3"
    When I mark it posted with "hello reviewers"
    Then the item is resolved
    And a post to "#pr-reviews" with body "hello reviewers" is recorded for "TH-3"
    And a "posted" event exists for "TH-3"
    And marking it posted again fails

  Scenario: Drafting a non-post item fails
    Given a "needs-review" item for "TH-3"
    When I draft the post
    Then drafting failed
