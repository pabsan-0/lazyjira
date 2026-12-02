package tui

import (
	"os"
	"testing"
	"time"

	"github.com/textfuel/lazyjira/v2/pkg/config"
	"github.com/textfuel/lazyjira/v2/pkg/jira"
	"github.com/textfuel/lazyjira/v2/pkg/jira/jiratest"
)

func newCachingFake(t *testing.T) *jiratest.FakeClient {
	t.Helper()
	fake := &jiratest.FakeClient{T: t}
	fake.SetOnRequestFunc = func(func(jira.RequestLog)) {}
	fake.SetCustomFieldsFunc = func([]string) {}
	return fake
}

func newCachingApp(t *testing.T, cfg *config.Config) *App {
	t.Helper()
	cfg.Cache.Enabled = true
	return NewAppWithAuth(cfg, newCachingFake(t), AuthSaved)
}

func TestStartupCacheRoundTrip(t *testing.T) {
	t.Setenv("LAZYJIRA_CONFIG_DIR", t.TempDir())
	cfg := fullConfig()
	cfg.IssueTabs = config.DefaultIssueTabs()
	app := newCachingApp(t, cfg)

	_, _ = app.handleIssuesLoaded(issuesLoadedMsg{tab: 0, projectKey: testProject, issues: []jira.Issue{{
		Key:       testKey,
		Summary:   "cached summary",
		Updated:   time.Now(),
		Status:    &jira.Status{Name: "Done", CategoryKey: "done"},
		IssueType: &jira.IssueType{Name: "Story"},
		Assignee:  &jira.User{DisplayName: "Ada"},
		CustomFields: map[string]any{
			"customfield_10015": 5.0,
			"customfield_other": "not configured",
		},
	}}})

	restored := newCachingApp(t, cfg)
	if restored.projectKey != testProject {
		t.Errorf("projectKey = %q, want %s", restored.projectKey, testProject)
	}
	issues := restored.issuesList.CurrentIssues()
	if len(issues) != 1 || issues[0].Key != testKey {
		t.Fatalf("restored issues = %v, want %s", issues, testKey)
	}
	if issues[0].Summary != "cached summary" || issues[0].Status == nil || issues[0].Status.CategoryKey != "done" {
		t.Errorf("restored issue lost fields: %+v", issues[0])
	}
	if _, ok := issues[0].CustomFields["customfield_other"]; ok {
		t.Error("unconfigured custom field should not be cached")
	}
	if _, ok := issues[0].CustomFields["customfield_10015"]; !ok {
		t.Error("configured custom field should survive the round trip")
	}
}

func TestStartupCacheIgnoresOtherHost(t *testing.T) {
	t.Setenv("LAZYJIRA_CONFIG_DIR", t.TempDir())
	cfg := fullConfig()
	cfg.IssueTabs = config.DefaultIssueTabs()
	saveStartupCache(startupCache{
		Host:       "other.atlassian.net",
		Email:      cfg.Jira.Email,
		ProjectKey: testProject,
		Tab:        0,
		Tabs:       map[int]cachedTab{},
	})

	app := newCachingApp(t, cfg)
	if issues := app.issuesList.CurrentIssues(); len(issues) != 0 {
		t.Errorf("cache from another host should be ignored, got %v", issues)
	}
}

func TestStartupCacheIgnoresOtherAccount(t *testing.T) {
	t.Setenv("LAZYJIRA_CONFIG_DIR", t.TempDir())
	cfg := fullConfig()
	cfg.IssueTabs = config.DefaultIssueTabs()
	saveStartupCache(startupCache{
		Host:       cfg.Jira.Host,
		Email:      "other@example.com",
		ProjectKey: testProject,
		Tab:        0,
		Tabs: map[int]cachedTab{0: {
			Name:   cfg.IssueTabs[0].Name,
			JQL:    cfg.IssueTabs[0].JQL,
			Issues: []cachedIssue{{Key: testKey}},
		}},
	})

	app := newCachingApp(t, cfg)
	if issues := app.issuesList.CurrentIssues(); len(issues) != 0 {
		t.Errorf("cache from another account should be ignored, got %v", issues)
	}
}

func TestStartupCacheDropsChangedTab(t *testing.T) {
	t.Setenv("LAZYJIRA_CONFIG_DIR", t.TempDir())
	cfg := fullConfig()
	cfg.IssueTabs = config.DefaultIssueTabs()
	saveStartupCache(startupCache{
		Host:       cfg.Jira.Host,
		Email:      cfg.Jira.Email,
		ProjectKey: testProject,
		Tab:        0,
		Tabs: map[int]cachedTab{0: {
			Name:   cfg.IssueTabs[0].Name,
			JQL:    "project = OLD ORDER BY updated DESC",
			Issues: []cachedIssue{{Key: testKey}},
		}},
	})

	app := newCachingApp(t, cfg)
	if issues := app.issuesList.CurrentIssues(); len(issues) != 0 {
		t.Errorf("cache for a changed tab query should be dropped, got %v", issues)
	}
}

func TestHandleIssuesLoadedDropsOtherProject(t *testing.T) {
	t.Setenv("LAZYJIRA_CONFIG_DIR", t.TempDir())
	cfg := fullConfig()
	cfg.IssueTabs = config.DefaultIssueTabs()
	app := newCachingApp(t, cfg)
	app.projectKey = testProject

	_, cmd := app.handleIssuesLoaded(issuesLoadedMsg{
		tab:        0,
		projectKey: "OTHER",
		issues:     []jira.Issue{{Key: testKey}},
	})

	if cmd != nil {
		t.Error("stale project response should not schedule follow-up work")
	}
	if issues := app.issuesList.CurrentIssues(); len(issues) != 0 {
		t.Errorf("stale project response should be dropped, got %v", issues)
	}
	if cache := loadStartupCache(); cache != nil && len(cache.Tabs) > 0 {
		t.Error("stale project response should not be persisted")
	}
}

func TestTabSwitchPersistsLastTab(t *testing.T) {
	t.Setenv("LAZYJIRA_CONFIG_DIR", t.TempDir())
	app := focusApp(t)
	app.cacheStartup = true
	app.projectKey = testProject
	tabs := config.DefaultIssueTabs()
	app.cfg.IssueTabs = tabs
	app.issuesList.SetTabs(tabs)
	app.issuesList.SetIssuesForTab(1, []jira.Issue{{Key: testKey}})
	app.tabsFetched = map[int]bool{1: true} // no network on this switch
	app.side = sideLeft
	app.leftFocus = focusIssues

	_, _, _ = app.handleTabAction(ActNextTab)

	cache := loadStartupCache()
	if cache == nil {
		t.Fatal("cache was not written")
	}
	if cache.Tab != 1 {
		t.Errorf("cached tab = %d, want 1", cache.Tab)
	}
}

func TestStartupCacheHonorsConfigDisabled(t *testing.T) {
	t.Setenv("LAZYJIRA_CONFIG_DIR", t.TempDir())
	cfg := fullConfig()
	cfg.IssueTabs = config.DefaultIssueTabs()
	cfg.Cache.Enabled = false
	saveStartupCache(startupCache{
		Host:       cfg.Jira.Host,
		Email:      cfg.Jira.Email,
		ProjectKey: testProject,
		Tab:        0,
		Tabs: map[int]cachedTab{0: {
			Name:   cfg.IssueTabs[0].Name,
			JQL:    cfg.IssueTabs[0].JQL,
			Issues: []cachedIssue{{Key: "OLD-1"}},
		}},
	})

	app := NewAppWithAuth(cfg, newCachingFake(t), AuthSaved)
	if issues := app.issuesList.CurrentIssues(); len(issues) != 0 {
		t.Errorf("disabled cache should not restore issues, got %v", issues)
	}

	_, _ = app.handleIssuesLoaded(issuesLoadedMsg{tab: 0, projectKey: testProject, issues: []jira.Issue{{Key: "NEW-1"}}})
	cache := loadStartupCache()
	if cache == nil || len(cache.Tabs[0].Issues) == 0 || cache.Tabs[0].Issues[0].Key != "OLD-1" {
		t.Error("disabled cache should not persist fetched issues")
	}
}

func TestStartupCacheTightensFileMode(t *testing.T) {
	t.Setenv("LAZYJIRA_CONFIG_DIR", t.TempDir())
	app := focusApp(t)
	app.cacheStartup = true
	app.projectKey = testProject
	path := startupCachePath()
	if err := os.WriteFile(path, []byte("{}"), 0o644); err != nil {
		t.Fatalf("seed cache: %v", err)
	}

	app.persistStartupCache()

	info, err := os.Stat(path)
	if err != nil {
		t.Fatalf("stat cache: %v", err)
	}
	if perm := info.Mode().Perm(); perm != 0o600 {
		t.Errorf("cache mode = %o, want 600", perm)
	}
}
