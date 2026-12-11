Feature: Auth preflight
  Workers run `coord auth-check` before BigQuery/MCP work. coord only checks gcloud tokens
  (never logs in) and records the user's MCP reauth as a dated marker.

  Background:
    Given a fake gcloud that prints a secret token
    And a temp coord data dir

  Scenario: Everything is fine
    Given gcloud user credentials are valid
    And gcloud ADC is valid
    And the MCP marker is dated today
    When I run auth-check
    Then auth-check exits 0
    And the output is exactly "ok"
    And the secret token appears in no output

  Scenario: Expired gcloud user credentials name the fix
    Given gcloud user credentials are expired
    And gcloud ADC is valid
    And the MCP marker is dated today
    When I run auth-check
    Then auth-check exits 1
    And the output has 1 line
    And the output contains "run `gcloud auth login`"
    And the secret token appears in no output

  Scenario: Failing ADC names its own fix
    Given gcloud user credentials are valid
    And gcloud ADC is expired
    And the MCP marker is dated today
    When I run auth-check
    Then auth-check exits 1
    And the output has 1 line
    And the output contains "run `gcloud auth application-default login`"
    And the secret token appears in no output

  Scenario: A marker from yesterday is stale
    Given gcloud user credentials are valid
    And gcloud ADC is valid
    And the MCP marker is dated yesterday
    When I run auth-check
    Then auth-check exits 1
    And the output contains "MCP auth not confirmed today"

  Scenario: No marker at all fails
    Given gcloud user credentials are valid
    And gcloud ADC is valid
    When I run auth-check
    Then auth-check exits 1
    And the output contains "Reauth MCP"

  Scenario: Everything failing gives one line per check
    Given gcloud user credentials are expired
    And gcloud ADC is expired
    And the MCP marker is dated yesterday
    When I run auth-check
    Then auth-check exits 1
    And the output has 3 lines
    And the secret token appears in no output

  Scenario: Confirming writes today's marker and the check passes
    Given gcloud user credentials are valid
    And gcloud ADC is valid
    And the MCP marker is dated yesterday
    When I confirm the MCP reauth
    Then the MCP marker contains today's date
    When I run auth-check
    Then auth-check exits 0

  Scenario: Reauth MCP success surfaces the authorize URL
    Given a fake mcp-reauth that succeeds
    When I click Reauth MCP
    Then reauth succeeded
    And the reauth output contains "https://mcp.example.com/authorize?id=abc-123"

  Scenario: Reauth MCP failure surfaces the error output
    Given a fake mcp-reauth that fails
    When I click Reauth MCP
    Then reauth failed mentioning "no authorize URL in the output"
