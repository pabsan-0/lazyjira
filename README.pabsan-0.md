# lazyjira local changes

Fork-specific behavior. Not intended for upstream.

## Atlassian Team fields

Set `type: team` on a custom field to use the Atlassian Teams picker.

```yaml
fields:
  - id: "customfield_10020"
    name: "Team"
    type: "team"
```

The team list is loaded once at startup from the Atlassian Teams API and cached in memory.

- Team fields appear in the create form even when Jira create metadata reports an unsupported schema type.
- Submitting sends the raw team UUID in the custom field.
- If the Teams API fails, the field falls back to a text input for the UUID.

### Organization ID

The org ID is discovered automatically. If discovery or the Teams request fails, set it manually:

```yaml
jira:
  orgId: "your-org-id"
```

`JIRA_ORG_ID` overrides the config value.

## Create flow

- `n` opens the create form pre-filled from the issue under the cursor.
- `ctrl+n` opens a blank create form.
- Summary and Description always start empty.
- Project defaults to the cursor issue's project and can be changed in the form.
- Issue type defaults to the cursor issue's type when available in that project.
- Changing Project or Issue type re-fetches create metadata and rebuilds the form, keeping values for fields that still exist.
- Before submitting, you must type `create` exactly to confirm the new issue.

## Copied fields

Prefill copies every target create field where the source has a value:

- Priority, assignee, reporter, labels, components, sprint.
- Due date, time tracking, fix versions, Team, and custom fields.
- Select and multi-select values are filtered against the target project's allowed values.

Skipped: Status, resolution, links, attachments, comments, worklogs, and parent.

## Inherited containers

New issues inherit the cursor issue's `is contained in` link.

- The inherited container is shown as an editable `Contained in` row in the create form.
- Multiple containers can be comma-separated.
- Clearing the row removes the inherited link.
- Link creation happens after the issue is created; a link failure does not undo the issue.
