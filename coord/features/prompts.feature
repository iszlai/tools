Feature: Prompts catalog
  Embedded default prompts that the user can override per data dir, edit, reset and diff.

  Background:
    Given a fresh coord data dir

  Scenario: The catalog lists the defaults, none overridden
    When I list the prompts
    Then the list contains "boot.md.tmpl" in group "Session prompts" of kind "template"
    And the list contains "respawn-preamble.md.tmpl" in group "Session prompts" of kind "template"
    And the list contains "agents/side-quest.md" in group "Subagents" of kind "text"
    And the list contains "agents/investigator.md" in group "Subagents" of kind "text"
    And the list contains "agents/pr-reviewer-responder.md" in group "Subagents" of kind "text"
    And the list contains "slack/review-request.md.tmpl" in group "Templates" of kind "template"
    And the list contains "slack/deploy.md.tmpl" in group "Templates" of kind "template"
    And the list contains "verify.md.tmpl" in group "Templates" of kind "template"
    And no prompt is overridden

  Scenario: An override of the boot prompt is used by Boot until it is reset
    When I save "boot.md.tmpl" as "CUSTOM BOOT for {{.ID}} in {{.Worktree}}"
    Then "boot.md.tmpl" is overridden
    And Boot for task "TH-7" renders "CUSTOM BOOT for TH-7 in /wt/TH-7"
    When I reset "boot.md.tmpl"
    Then "boot.md.tmpl" is not overridden
    And Boot for task "TH-7" renders text containing "You are the worker for coord task **TH-7**"

  Scenario: Every default template renders with its data
    Then every default template renders without error

  Scenario: An invalid template is rejected and leaves no file
    When I save "boot.md.tmpl" as "broken {{.ID"
    Then the save fails with an error mentioning "template"
    And no override file exists for "boot.md.tmpl"
    When I save "verify.md.tmpl" as "deployed to {{.Nope}}"
    Then the save fails with an error mentioning "Nope"
    And no override file exists for "verify.md.tmpl"

  Scenario Outline: A name that escapes the prompts dir is rejected
    When I save "<name>" as "x"
    Then the save fails with an error mentioning "invalid prompt name"
    And nothing was written outside the prompts dir

    Examples:
      | name                 |
      | ../escape.md         |
      | agents/../../x.md    |
      | /tmp/abs.md          |

  Scenario: AgentsJSON builds the claude --agents object and reflects overrides
    When I build the agents JSON
    Then it is a JSON object with agents "side-quest, investigator, pr-reviewer-responder"
    And every agent has a description and a prompt
    And agent "side-quest" has model "haiku" and tool "Write"
    When I save "agents/investigator.md" with description "Custom investigator" and prompt "Only look, never touch."
    And I build the agents JSON
    Then agent "investigator" has description "Custom investigator" and prompt "Only look, never touch."

  Scenario: An agent file without frontmatter is rejected
    When I save "agents/side-quest.md" as "just a body"
    Then the save fails with an error mentioning "frontmatter"

  Scenario: The diff against the default shows the changed line
    When I save "verify.md.tmpl" with its first line replaced by "Check {{.ID}} on {{.Env}} now."
    Then the diff for "verify.md.tmpl" has a removed line starting with "{{.ID}} ({{.Title}}) is deployed"
    And the diff for "verify.md.tmpl" has an added line "Check {{.ID}} on {{.Env}} now."
    When I reset "verify.md.tmpl"
    Then the diff for "verify.md.tmpl" is empty
