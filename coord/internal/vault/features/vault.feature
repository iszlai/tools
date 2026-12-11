Feature: Related vault notes at task start
  A cheap keyword lookup over the Obsidian vault picks notes related to a new task.

  Background:
    Given a temp vault with notes:
      | path                                  | heading                   | body                                              |
      | wiki/entities/rate-limiter.md         | Rate limiter              | token bucket per tenant                           |
      | wiki/sessions/2026-11-02-exports.md   | Export job session        | we discussed the rate limiter for exports briefly |
      | wiki/concepts/kafka.md                | Kafka consumer lag        | partitions and offsets                            |
      | wiki/index.md                         | Index                     | rate limiter export api kafka everything          |
      | .obsidian/workspace.md                | Rate limiter workspace    | rate limiter                                      |
      | attachments/rate-limiter.md           | Rate limiter attachment   | rate limiter                                      |

  Scenario: A note whose title matches ranks first
    When I look up related notes for title "Tune the rate limiter" and prompt "exports are throttled"
    Then result 1 is "- wiki/entities/rate-limiter.md — Rate limiter"
    And result 2 is "- wiki/sessions/2026-11-02-exports.md — Export job session"
    And the result does not mention "kafka"
    And the result does not mention "index.md"
    And the result does not mention ".obsidian"
    And the result does not mention "attachments"

  Scenario: Nothing matches
    When I look up related notes for title "Quarterly invoices" and prompt "billing reconciliation"
    Then the result is empty

  Scenario: Missing or unset vault dir
    When I look up related notes in a missing vault for title "Tune the rate limiter"
    Then the result is empty
    When I look up related notes with no vault configured for title "Tune the rate limiter"
    Then the result is empty

  Scenario: At most five notes are returned
    Given 8 more notes titled "Rate limiter variant"
    When I look up related notes for title "Rate limiter" and prompt ""
    Then there are 5 results
