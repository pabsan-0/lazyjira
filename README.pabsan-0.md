# lazyjira local changes

Fork-specific behavior. Not intended for upstream.

## Issue list

### Person columns

Add `reporter` and `reviewer` to `gui.issueListFields`. `reviewer` is a custom field: it uses the `fields:` entry whose `name` is `Reviewer` (case-insensitive).

```yaml
fields:
  - id: "customfield_12345"
    name: "Reviewer"
    type: "user"

gui:
  issueListFields:
    - key
    - assignee
    - reporter
    - reviewer
    - summary
```

### Field substitutions

`gui.issueListFieldSubs` applies ordered regex substitutions to issue list field values. Patterns use Go `regexp` syntax; replacements use `$1` or `${1}`.

```yaml
gui:
  issueListFieldSubs:
    assignee:
      - pattern: '^(\p{L})\p{L}*\s+(?:.*\s+)?(\p{L})\p{L}*$'
        replace: '${1}${2}'
```

This turns `María López` into `ML`. Use `\p{L}` for Unicode letters; Go's `\w` matches ASCII only.

### Field widths

Person columns default to 12 chars. Override them with `gui.issueListFieldWidths`:

```yaml
gui:
  issueListFieldWidths:
    reporter: 4
    reviewer: 4
```

### Row highlighting

`gui.highlightRows` takes a regex matched against the visible row text (key, summary, status, priority, assignee, type).

```yaml
gui:
  highlightRows: "Critical|Blocked"
```

## Info panel system fields

`fields:` entries whose `id` is not a `customfield_*` are now fetched and shown too.

Original Estimate is a system field (`timeoriginalestimate`, seconds). Add it like this:

```yaml
fields:
  - id: "timeoriginalestimate"
    name: "Original Estimate"
    type: "text"
```

- Shown the way Jira formats it, e.g. `2h 30m` or `1d 2h`.
- Press `e` on it and type any duration Jira accepts: `1w 2d 3h`, `2d`, `90m`, or a bare number in Jira's default unit.
- The value is sent as text and Jira parses it with the site's workday config, so a day means whatever your Jira instance says it means.
- Remaining estimate is sent back unchanged, so editing the original estimate does not overwrite it.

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

## Startup cache

The last project's issue lists and the project list are saved to `cache.json` in the config directory.

- On start the saved lists are painted immediately; the active tab is refreshed right away.
- The tab you were last on reopens first.
- Switching into a tab shows its saved list and refreshes it once per session, debounced so holding the key does not fire a query per repeat.
- Only the last used project is kept. Switching projects replaces the cache.
- The cache is tied to host, account email, project, and each tab's name+JQL; any mismatch drops the data.
- Respects `cache.enabled`; `cache.ttl` is not used yet.
- `lazyjira logout` deletes the cache alongside the credentials.
- Only custom fields listed under `fields:` are cached. Issue details are still fetched.

## Inherited containers

New issues inherit the cursor issue's `is contained in` link.

- The inherited container is shown as an editable `Contained in` row in the create form.
- Multiple containers can be comma-separated.
- Clearing the row removes the inherited link.
- Link creation happens after the issue is created; a link failure does not undo the issue.
