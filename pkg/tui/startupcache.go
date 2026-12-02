package tui

import (
	"encoding/json"
	"os"
	"strings"
	"time"

	"github.com/textfuel/lazyjira/v2/pkg/config"
	"github.com/textfuel/lazyjira/v2/pkg/jira"
)

// cachedStatus mirrors jira.Status because CategoryKey has no JSON tag.
type cachedStatus struct {
	ID          string `json:"id"`
	Name        string `json:"name"`
	CategoryKey string `json:"categoryKey"`
}

// cachedIssue keeps only the fields the issue list renders. Detail data is
// fetched normally once the list is on screen.
type cachedIssue struct {
	Key          string           `json:"key"`
	Summary      string           `json:"summary"`
	Updated      time.Time        `json:"updated"`
	Status       *cachedStatus    `json:"status,omitempty"`
	Priority     *jira.Priority   `json:"priority,omitempty"`
	Assignee     *jira.User       `json:"assignee,omitempty"`
	Reporter     *jira.User       `json:"reporter,omitempty"`
	IssueType    *jira.IssueType  `json:"issueType,omitempty"`
	Labels       []string         `json:"labels,omitempty"`
	Components   []jira.Component `json:"components,omitempty"`
	Sprint       *jira.Sprint     `json:"sprint,omitempty"`
	CustomFields map[string]any   `json:"customFields,omitempty"`
}

type startupCache struct {
	Host       string            `json:"host"`
	Email      string            `json:"email,omitempty"`
	ProjectKey string            `json:"projectKey"`
	ProjectID  string            `json:"projectID"`
	Projects   []jira.Project    `json:"projects,omitempty"`
	Tab        int               `json:"tab"`
	Tabs       map[int]cachedTab `json:"tabs,omitempty"`
}

// cachedTab carries the query signature so a list is only restored onto the
// tab it was fetched for.
type cachedTab struct {
	Name   string        `json:"name"`
	JQL    string        `json:"jql"`
	Issues []cachedIssue `json:"issues,omitempty"`
}

func newCachedIssue(issue jira.Issue, fieldIDs map[string]bool) cachedIssue {
	e := cachedIssue{
		Key:        issue.Key,
		Summary:    issue.Summary,
		Updated:    issue.Updated,
		Priority:   issue.Priority,
		Assignee:   issue.Assignee,
		Reporter:   issue.Reporter,
		IssueType:  issue.IssueType,
		Labels:     issue.Labels,
		Components: issue.Components,
		Sprint:     issue.Sprint,
	}
	if issue.Status != nil {
		e.Status = &cachedStatus{
			ID:          issue.Status.ID,
			Name:        issue.Status.Name,
			CategoryKey: issue.Status.CategoryKey,
		}
	}
	for id, value := range issue.CustomFields {
		if !fieldIDs[id] {
			continue
		}
		if e.CustomFields == nil {
			e.CustomFields = make(map[string]any)
		}
		e.CustomFields[id] = value
	}
	return e
}

func (e cachedIssue) toIssue() jira.Issue {
	issue := jira.Issue{
		Key:          e.Key,
		Summary:      e.Summary,
		Updated:      e.Updated,
		Priority:     e.Priority,
		Assignee:     e.Assignee,
		Reporter:     e.Reporter,
		IssueType:    e.IssueType,
		Labels:       e.Labels,
		Components:   e.Components,
		Sprint:       e.Sprint,
		CustomFields: e.CustomFields,
	}
	if e.Status != nil {
		issue.Status = &jira.Status{
			ID:          e.Status.ID,
			Name:        e.Status.Name,
			CategoryKey: e.Status.CategoryKey,
		}
	}
	return issue
}

// startupCachePath is the advisory file holding the last projects and issue
// lists, so the first frame can paint before the network answers.
func startupCachePath() string {
	return config.CachePath()
}

func loadStartupCache() *startupCache {
	data, err := os.ReadFile(startupCachePath()) //nolint:gosec // fixed path under the config dir
	if err != nil {
		return nil
	}
	var cache startupCache
	if err := json.Unmarshal(data, &cache); err != nil {
		return nil
	}
	return &cache
}

func saveStartupCache(cache startupCache) {
	dir := config.ConfigDir()
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return
	}
	data, err := json.Marshal(cache)
	if err != nil {
		return
	}
	path := startupCachePath()
	if err := os.WriteFile(path, data, 0o600); err != nil {
		return
	}
	// os.WriteFile only applies the mode on create; tighten pre-existing files.
	_ = os.Chmod(path, 0o600)
}

// restoreStartupCache paints the last known project and issue lists so the
// first frame is not empty. The normal startup fetches replace this data.
func (a *App) restoreStartupCache() {
	if !a.cacheStartup {
		return
	}
	cache := loadStartupCache()
	if cache == nil ||
		!strings.EqualFold(cache.Host, a.cfg.Jira.Host) ||
		!strings.EqualFold(cache.Email, a.cfg.Jira.Email) {
		return
	}

	projectAllowed := len(a.cfg.Projects) == 0
	for _, p := range a.cfg.Projects {
		if strings.EqualFold(p.Key, cache.ProjectKey) {
			projectAllowed = true
			break
		}
	}
	if cache.ProjectKey != "" && projectAllowed {
		a.projectKey = cache.ProjectKey
		a.projectID = cache.ProjectID
		a.statusPanel.SetProject(a.projectKey)
	}
	if len(cache.Projects) > 0 {
		a.projectList.SetProjects(cache.Projects)
	}
	if a.projectKey != "" {
		a.projectList.SetActiveKey(a.projectKey)
	}

	for tab, cached := range cache.Tabs {
		if tab < 0 || tab >= len(a.cfg.IssueTabs) {
			continue
		}
		cfgTab := a.cfg.IssueTabs[tab]
		if cached.Name != cfgTab.Name || cached.JQL != cfgTab.JQL {
			continue
		}
		issues := make([]jira.Issue, len(cached.Issues))
		for i, e := range cached.Issues {
			issues[i] = e.toIssue()
		}
		a.issuesList.SetIssuesForTab(tab, issues)
	}
	a.issuesList.SetTabIndex(cache.Tab)
}

// persistStartupCache records the current project and issue lists. Only the
// configured tabs are kept; transient JQL and hierarchy tabs are skipped.
func (a *App) persistStartupCache() {
	if !a.cacheStartup {
		return
	}
	fieldIDs := make(map[string]bool, len(a.cfg.Fields))
	for _, f := range a.cfg.Fields {
		fieldIDs[f.ID] = true
	}

	cache := startupCache{
		Host:       a.cfg.Jira.Host,
		Email:      a.cfg.Jira.Email,
		ProjectKey: a.projectKey,
		ProjectID:  a.projectID,
		Projects:   a.projectList.AllProjects(),
		Tab:        a.issuesList.GetTabIndex(),
		Tabs:       make(map[int]cachedTab),
	}
	for tab, issues := range a.issuesList.CachedTabs() {
		if tab < 0 || tab >= len(a.cfg.IssueTabs) {
			continue
		}
		cfgTab := a.cfg.IssueTabs[tab]
		entries := make([]cachedIssue, len(issues))
		for i, issue := range issues {
			entries[i] = newCachedIssue(issue, fieldIDs)
		}
		cache.Tabs[tab] = cachedTab{Name: cfgTab.Name, JQL: cfgTab.JQL, Issues: entries}
	}
	saveStartupCache(cache)
}
