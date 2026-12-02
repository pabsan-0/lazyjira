package tui

import (
	"fmt"
	"maps"
	"sort"
	"strconv"
	"strings"

	tea "github.com/charmbracelet/bubbletea"

	"github.com/textfuel/lazyjira/v2/pkg/config"
	"github.com/textfuel/lazyjira/v2/pkg/jira"
	"github.com/textfuel/lazyjira/v2/pkg/tui/components"
)

// handleIssuesLoaded processes newly fetched issues
func (a *App) handleIssuesLoaded(msg issuesLoadedMsg) (tea.Model, tea.Cmd) {
	// A response for a project the user already switched away from must not
	// be shown or persisted under the current project.
	if msg.projectKey != "" && !strings.EqualFold(msg.projectKey, a.projectKey) {
		return a, nil
	}
	a.statusPanel.SetError("")
	*a.logFlag = false
	a.statusPanel.SetOnline(true)
	a.issuesList.SetIssuesForTab(msg.tab, msg.issues)

	var cmds []tea.Cmd
	if msg.tab == a.issuesList.GetTabIndex() {
		a.issuesList.SetIssues(msg.issues)
		for _, issue := range msg.issues {
			cmds = append(cmds, prefetchIssue(a.client, issue.Key))
		}
	}
	if a.tabsFetched == nil {
		a.tabsFetched = make(map[int]bool)
	}
	a.tabsFetched[msg.tab] = true
	a.persistStartupCache()
	if msg.tab == a.issuesList.GetTabIndex() && a.side == sideLeft && a.leftFocus == focusIssues {
		if cmd := a.previewSelectedIssue(); cmd != nil {
			cmds = append(cmds, cmd)
		}
	}
	if a.gitDetectedKey != "" {
		detectedKey := a.gitDetectedKey
		projectKey, _, _ := strings.Cut(detectedKey, "-")
		if !strings.EqualFold(projectKey, a.projectKey) {
			projects := a.projectList.AllProjects()
			for _, p := range projects {
				if strings.EqualFold(p.Key, projectKey) {
					if cmd := a.selectProject(&p); cmd != nil {
						cmds = append(cmds, cmd)
					}
					cmds = append(cmds, a.fetchActiveTab())
					a.gitDetectedKey = ""
					return a, tea.Batch(cmds...)
				}
			}
		}
		switch {
		case a.issuesList.SelectByKey(detectedKey):
			cmds = append(cmds, fetchIssueDetail(a.client, detectedKey))
			a.gitDetectedKey = ""
		case a.issuesList.GetTabIndex() != 0:
			a.issuesList.SetTabIndex(0)
			cmds = append(cmds, a.fetchActiveTab())
		default:
			a.gitDetectedKey = ""
		}
	}
	return a, tea.Batch(cmds...)
}

// handleIssueDetailLoaded applies a freshly fetched issue. DetailView follows
// previewKey; InfoPanel follows the list selection so its tab and cursor are
// preserved when a preview of another issue arrives.
func (a *App) handleIssueDetailLoaded(msg issueDetailLoadedMsg) (tea.Model, tea.Cmd) {
	a.statusPanel.SetError("")
	*a.logFlag = false
	a.statusPanel.SetOnline(true)
	a.issueCache[msg.issue.Key] = msg.issue
	if a.previewKey == "" || a.previewKey == msg.issue.Key {
		a.detailView.UpdateIssueData(msg.issue)
	}
	if sel := a.issuesList.SelectedIssue(); sel != nil && sel.Key == msg.issue.Key {
		a.infoPanel.SetIssue(msg.issue)
	}
	a.issuesList.PatchIssue(msg.issue)

	return a, a.prefetchRelated(msg.issue)
}

// handleIssuePrefetched caches prefetched issue data silently
func (a *App) handleIssuePrefetched(msg issuePrefetchedMsg) (tea.Model, tea.Cmd) {
	if msg.issue == nil {
		return a, nil
	}
	a.issueCache[msg.issue.Key] = msg.issue
	if sel := a.issuesList.SelectedIssue(); sel != nil && sel.Key == msg.issue.Key {
		if a.detailView.IssueKey() == "" || a.detailView.IssueKey() == msg.issue.Key {
			a.detailView.UpdateIssueData(msg.issue)
		}
		if a.infoPanel.IssueKey() == "" || a.infoPanel.IssueKey() == msg.issue.Key {
			a.infoPanel.SetIssue(msg.issue)
		}
	}
	return a, nil
}

// handleTransitionDone re-fetches data after a transition
func (a *App) handleTransitionDone() (tea.Model, tea.Cmd) {
	sel := a.issuesList.SelectedIssue()
	if sel == nil {
		return a, nil
	}
	return a, tea.Batch(
		fetchIssueDetail(a.client, sel.Key),
		a.fetchActiveTab(),
	)
}

// handleTransitionsLoaded shows the transition picker modal
func (a *App) handleTransitionsLoaded(msg transitionsLoadedMsg) (tea.Model, tea.Cmd) {
	if len(msg.transitions) == 0 {
		return a, nil
	}
	var items []components.ModalItem
	for _, t := range msg.transitions {
		label := t.Name
		hint := ""
		if t.To != nil {
			label += " → " + t.To.Name
			hint = t.To.Description
		}
		items = append(items, components.ModalItem{ID: t.ID, Label: label, Hint: hint})
	}
	issueKey := msg.issueKey
	a.onSelect = func(item components.ModalItem) tea.Cmd {
		return doTransition(a.client, issueKey, item.ID)
	}
	a.modal.Show("Transition: "+issueKey, items)
	return a, nil
}

// handlePrioritiesLoaded shows the priority picker modal
func (a *App) handlePrioritiesLoaded(msg prioritiesLoadedMsg) (tea.Model, tea.Cmd) {
	if len(msg.priorities) == 0 {
		return a, nil
	}
	var items []components.ModalItem
	for _, p := range msg.priorities {
		items = append(items, components.ModalItem{ID: p.ID, Label: p.Name})
	}
	if a.onSelect == nil {
		a.onSelect = func(item components.ModalItem) tea.Cmd {
			if sel := a.issuesList.SelectedIssue(); sel != nil {
				a.optimisticFieldUpdate(sel.Key, fldPriority, &jira.Priority{ID: item.ID, Name: item.Label})
				return updateIssueField(a.client, sel.Key, fldPriority, map[string]string{"id": item.ID})
			}
			return nil
		}
	}
	a.modal.Show("Priority", items)
	return a, nil
}

// handleUsersLoaded shows the assignee/reporter picker modal
func (a *App) handleUsersLoaded(msg usersLoadedMsg) (tea.Model, tea.Cmd) {
	if a.projectKey != "" && len(msg.users) > 0 {
		a.usersCache[a.projectKey] = msg.users
	}
	if msg.issueKey == "" {
		return a, nil
	}
	if msg.issueKey == createUsersSentinel {
		if a.onChecklist != nil {
			a.modal.ShowChecklist("Select users", a.buildUserItems(msg.users), nil)
			return a, nil
		}
		return a.showCreateUserPicker(msg.users)
	}
	sel := a.issuesList.SelectedIssue()
	if sel == nil {
		return a, nil
	}
	currentAssigneeID := ""
	if sel.Assignee != nil {
		currentAssigneeID = sel.Assignee.AccountID
	}

	myAccountID := ""
	if a.currentUser != nil {
		myAccountID = a.currentUser.AccountID
	}

	var items []components.ModalItem

	if a.currentUser != nil {
		meLabel := a.currentUser.DisplayName + " (me)"
		meFound := false
		for _, u := range msg.users {
			if u.AccountID == myAccountID {
				items = append(items, components.ModalItem{ID: u.AccountID, Label: meLabel, Active: u.AccountID == currentAssigneeID})
				meFound = true
				break
			}
		}
		if !meFound {
			items = append(items, components.ModalItem{ID: a.currentUser.AccountID, Label: meLabel, Active: a.currentUser.AccountID == currentAssigneeID})
		}
	}

	items = append(items, components.ModalItem{ID: "", Label: "None", Active: currentAssigneeID == ""})

	for _, u := range msg.users {
		if u.AccountID == myAccountID {
			continue
		}
		items = append(items, components.ModalItem{ID: u.AccountID, Label: u.DisplayName, Active: u.AccountID == currentAssigneeID})
	}

	a.modal.Show("Assignee: "+sel.Key, items)
	return a, nil
}

// handleBoardsLoaded caches boards and resolves the board for the current project
func (a *App) handleBoardsLoaded(msg boardsLoadedMsg) (tea.Model, tea.Cmd) {
	a.boards = msg.boards
	a.resolveBoardID()
	return a, nil
}

func (a *App) invalidateInFlight() {
	a.parentEpoch++
	a.childrenEpoch++
	a.previewEpoch++
	a.pendingWalk = pendingWalk{}
}

func (a *App) resolveBoardID() {
	a.boardID = 0
	for _, b := range a.boards {
		if b.ProjectKey == a.projectKey {
			a.boardID = b.ID
			return
		}
	}
}

// handleSprintsLoaded shows the sprint picker modal
func (a *App) handleSprintsLoaded(msg sprintsLoadedMsg) (tea.Model, tea.Cmd) {
	sel := a.issuesList.SelectedIssue()
	if sel == nil {
		return a, nil
	}
	currentSprintID := 0
	if sel.Sprint != nil {
		currentSprintID = sel.Sprint.ID
	}
	var items []components.ModalItem
	items = append(items, components.ModalItem{ID: "0", Label: "None", Active: currentSprintID == 0})
	for _, s := range msg.sprints {
		if s.State == "closed" {
			continue
		}
		label := s.Name
		if s.State == "active" {
			label += " (active)"
		}
		items = append(items, components.ModalItem{
			ID:     strconv.Itoa(s.ID),
			Label:  label,
			Active: s.ID == currentSprintID,
		})
	}
	if a.onSelect == nil {
		issueKey := sel.Key
		a.onSelect = func(item components.ModalItem) tea.Cmd {
			sprintID, _ := strconv.Atoi(item.ID)
			if sprintID == 0 {
				a.optimisticFieldUpdate(issueKey, fldSprint, nil)
				return updateIssueField(a.client, issueKey, "sprint", nil)
			}
			a.optimisticFieldUpdate(issueKey, fldSprint, &jira.Sprint{ID: sprintID, Name: item.Label})
			return moveToSprint(a.client, sprintID, issueKey)
		}
	}
	a.modal.Show("Sprint: "+sel.Key, items)
	return a, nil
}

// handleLabelsLoaded shows the labels checklist modal
func (a *App) handleLabelsLoaded(msg labelsLoadedMsg) (tea.Model, tea.Cmd) {
	sel := a.issuesList.SelectedIssue()
	if sel == nil {
		return a, nil
	}
	cached := sel
	if c, ok := a.issueCache[sel.Key]; ok {
		cached = c
	}
	selected := make(map[string]bool)
	for _, l := range cached.Labels {
		selected[l] = true
	}
	var items []components.ModalItem
	for _, l := range msg.labels {
		items = append(items, components.ModalItem{ID: l, Label: l})
	}
	a.modal.ShowChecklist("Labels: "+sel.Key, items, selected)
	return a, nil
}

// handleComponentsLoaded shows the components checklist modal
func (a *App) handleComponentsLoaded(msg componentsLoadedMsg) (tea.Model, tea.Cmd) {
	sel := a.issuesList.SelectedIssue()
	if sel == nil {
		return a, nil
	}
	cached := sel
	if c, ok := a.issueCache[sel.Key]; ok {
		cached = c
	}
	selected := make(map[string]bool)
	for _, c := range cached.Components {
		selected[c.ID] = true
	}
	var items []components.ModalItem
	for _, c := range msg.components {
		items = append(items, components.ModalItem{ID: c.ID, Label: c.Name})
	}
	a.modal.ShowChecklist("Components: "+sel.Key, items, selected)
	return a, nil
}

// handleIssueTypesLoaded shows the issue type picker modal or create form type picker
func (a *App) handleIssueTypesLoaded(msg issueTypesLoadedMsg) (tea.Model, tea.Cmd) {
	if a.createCtx.intent {
		a.createCtx.intent = false
		a.createCtx.issueTypes = msg.issueTypes
		pick := a.defaultCreateType(msg.issueTypes)
		if pick == nil {
			a.statusPanel.SetError("No creatable issue types in " + a.createCtx.projectKey)
			a.createForm.Hide()
			a.createCtx = createCtx{}
			return a, nil
		}
		return a.handleCreateFormTypeSelected(components.CreateFormTypeSelectedMsg{
			TypeID:   pick.ID,
			TypeName: pick.Name,
		})
	}
	items := make([]components.ModalItem, 0, len(msg.issueTypes))
	for _, t := range msg.issueTypes {
		items = append(items, components.ModalItem{ID: t.ID, Label: t.Name})
	}
	a.modal.Show("Issue Type", items)
	return a, nil
}

// defaultCreateType keeps the source issue type when it exists in the project,
// otherwise the first creatable type (subtask types for a subtask).
func (a *App) defaultCreateType(types []jira.IssueType) *jira.IssueType {
	subtaskOnly := a.createCtx.parentKey != ""
	var first *jira.IssueType
	for i := range types {
		if types[i].Subtask != subtaskOnly {
			continue
		}
		if a.createCtx.issueTypeID != "" && types[i].ID == a.createCtx.issueTypeID {
			return &types[i]
		}
		if first == nil {
			first = &types[i]
		}
	}
	return first
}

func createTypeItems(types []jira.IssueType, subtaskOnly bool) []components.ModalItem {
	items := make([]components.ModalItem, 0, len(types))
	for _, t := range types {
		if t.Subtask == subtaskOnly {
			items = append(items, components.ModalItem{ID: t.ID, Label: t.Name})
		}
	}
	return items
}

// handleProjectsLoaded processes the project list from API
func (a *App) handleProjectsLoaded(msg projectsLoadedMsg) (tea.Model, tea.Cmd) {
	projects := msg.projects
	if !a.demoMode {
		if creds, err := config.LoadCredentials(); err == nil && creds != nil && creds.LastProject != "" {
			for i, p := range projects {
				if p.Key == creds.LastProject {
					projects[0], projects[i] = projects[i], projects[0]
					break
				}
			}
		}
	}
	a.projectList.SetProjects(projects)
	if a.projectKey == "" && len(projects) > 0 {
		a.projectKey = projects[0].Key
		a.projectID = projects[0].ID
		a.statusPanel.SetProject(a.projectKey)
		a.projectList.SetActiveKey(a.projectKey)
		a.resolveBoardID()
		a.persistStartupCache()
		return a, a.fetchActiveTab()
	}
	a.persistStartupCache()
	return a, nil
}

// prefetchRelated batches a single JQL search for all linked issues and subtasks not yet in cache
func (a *App) prefetchRelated(issue *jira.Issue) tea.Cmd {
	if issue == nil {
		return nil
	}
	seen := make(map[string]bool)
	var keys []string

	collect := func(key string) {
		if key == "" || seen[key] {
			return
		}
		seen[key] = true
		if _, ok := a.issueCache[key]; !ok {
			keys = append(keys, key)
		}
	}

	for _, sub := range issue.Subtasks {
		collect(sub.Key)
	}
	for _, link := range issue.IssueLinks {
		if link.OutwardIssue != nil {
			collect(link.OutwardIssue.Key)
		}
		if link.InwardIssue != nil {
			collect(link.InwardIssue.Key)
		}
	}
	if issue.Parent != nil {
		collect(issue.Parent.Key)
	}
	if len(keys) == 0 {
		return nil
	}
	return batchPrefetch(a.client, keys)
}

// prefetchChildrenDetails warms issueCache for the given children so that
// drilling into one from the Sub tab doesn't require a per-key fetch. Skips
// keys that are already cached.
func (a *App) prefetchChildrenDetails(children []jira.Issue) tea.Cmd {
	var keys []string
	for _, c := range children {
		if c.Key == "" {
			continue
		}
		if _, ok := a.issueCache[c.Key]; ok {
			continue
		}
		keys = append(keys, c.Key)
	}
	if len(keys) == 0 {
		return nil
	}
	return batchPrefetch(a.client, keys)
}

// handleBatchPrefetched caches all issues from a batch prefetch
func (a *App) handleBatchPrefetched(msg batchPrefetchedMsg) (tea.Model, tea.Cmd) {
	for i := range msg.issues {
		a.issueCache[msg.issues[i].Key] = &msg.issues[i]
	}
	return a, nil
}

// handleCreateProjectSelected sets the chosen project and loads its issue types.
func (a *App) handleCreateProjectSelected(msg createProjectSelectedMsg) (tea.Model, tea.Cmd) {
	projectID, ok := a.resolveProjectID(msg.projectKey)
	if !ok {
		a.statusPanel.SetError("Cannot create issue in " + msg.projectKey + ": project not found")
		return a, nil
	}
	a.createCtx.projectKey = msg.projectKey
	a.createCtx.projectID = projectID
	a.createCtx.intent = true
	a.createCtx.issueTypes = nil
	if a.createForm.IsVisible() {
		a.createForm.SetLoading(true)
	}
	*a.logFlag = true
	return a, fetchIssueTypes(a.client, projectID)
}

// handleCreateFormTypeSelected fetches create metadata for selected type
func (a *App) handleCreateFormTypeSelected(msg components.CreateFormTypeSelectedMsg) (tea.Model, tea.Cmd) {
	a.createCtx.issueTypeID = msg.TypeID
	a.createCtx.issueTypeName = msg.TypeName
	cacheKey := a.createCtx.projectKey + ":" + msg.TypeID
	if cached, ok := a.createMetaCache[cacheKey]; ok {
		if a.createForm.IsVisible() {
			a.createForm.SetLoading(true)
		}
		return a.handleCreateMetaLoaded(createMetaLoadedMsg{fields: cached})
	}
	a.createForm.SetLoading(true)
	*a.logFlag = true
	return a, fetchCreateMeta(a.client, a.createCtx.projectKey, msg.TypeID)
}

// handleCreatePreFormError aborts a create flow that failed before the form was
// populated. The form is hidden (never resumed empty) and the failure is shown
// as a readable status message carrying Jira's own wording.
func (a *App) handleCreatePreFormError(msg createPreFormErrorMsg) (tea.Model, tea.Cmd) {
	subtask := a.createCtx.parentKey != ""
	text := formatCreateError(msg.err, a.createCtx.projectKey, subtask)
	a.createForm.Hide()
	a.createCtx = createCtx{}
	a.statusPanel.SetError(text)
	a.modal.ShowError("Error", []components.ModalItem{{Label: text}})
	return a, nil
}

// handleCreateMetaLoaded builds form fields from metadata
func (a *App) handleCreateMetaLoaded(msg createMetaLoadedMsg) (tea.Model, tea.Cmd) {
	cacheKey := a.createCtx.projectKey + ":" + a.createCtx.issueTypeID
	if _, ok := a.createMetaCache[cacheKey]; !ok {
		a.createMetaCache[cacheKey] = msg.fields
	}
	rebuild := a.createForm.IsVisible()
	var snap components.CreateFormSnapshot
	if rebuild {
		snap = a.createForm.Snapshot()
	}

	fields := a.buildCreateFields(msg.fields)
	if !rebuild {
		if a.cfg.GUI.ShouldPrefillFromTab() {
			tab := a.issuesList.ActiveTab()
			if tab.JQL != "" {
				jql := resolveTabJQL(tab, a.projectKey, a.cfg.Jira.Email)
				prefill := ParseJQLPrefill(jql)
				ApplyPrefill(fields, prefill, a.currentUser, a.isCloud)
			}
		}
		if src := a.createCtx.sourceIssue; src != nil {
			applySourcePrefill(fields, src, a.isCloud)
		}
	}

	a.createForm.ShowForm(fields, a.createCtx.issueTypeName, a.createCtx.projectKey)
	if rebuild {
		a.createForm.Restore(snap)
	}

	var cmds []tea.Cmd
	if _, ok := a.usersCache[a.projectKey]; !ok {
		cmds = append(cmds, fetchUsers(a.client, a.projectKey, ""))
	}
	if len(cmds) > 0 {
		return a, tea.Batch(cmds...)
	}
	return a, nil
}

// skipSourcePrefill lists fields that cannot or should not be copied into a
// create form. Only fields present in the target create metadata are ever
// considered; this is a safety net for fields Jira exposes but create doesn't
// meaningfully accept.
var skipSourcePrefill = map[string]bool{
	"summary": true, "description": true, "project": true, "issuetype": true,
	fldContainedIn: true,
	"status":       true, "resolution": true, "resolutiondate": true,
	"created": true, "updated": true, "creator": true,
	"key": true, "parent": true,
	"attachment": true, "issuelinks": true, "subtasks": true,
	"comment": true, "worklog": true, "watches": true, "votes": true,
	"timespent": true, "timeSpent": true, "aggregatetimespent": true,
	"aggregateprogress": true, "progress": true, "workratio": true,
	"lastViewed": true, "thumbnail": true,
	"aggregatetimeoriginalestimate": true, "aggregatetimeestimate": true,
}

// containedInLinks captures the "is contained in" relationships of the source
// issue so a newly created issue can inherit the same containers.
func containedInLinks(issue *jira.Issue) []pendingIssueLink {
	if issue == nil {
		return nil
	}
	seen := make(map[string]bool)
	var links []pendingIssueLink
	for _, link := range issue.IssueLinks {
		if link.Type == nil || link.InwardIssue == nil || link.Type.Name == "" {
			continue
		}
		if !strings.EqualFold(strings.TrimSpace(link.Type.Inward), "is contained in") &&
			!strings.EqualFold(strings.TrimSpace(link.Type.Name), "is contained in") {
			continue
		}
		key := link.Type.Name + "\x00" + link.InwardIssue.Key
		if seen[key] {
			continue
		}
		seen[key] = true
		links = append(links, pendingIssueLink{linkType: link.Type.Name, containerKey: link.InwardIssue.Key})
	}
	return links
}

func containedInKeys(links []pendingIssueLink) string {
	keys := make([]string, 0, len(links))
	for _, link := range links {
		if link.containerKey != "" {
			keys = append(keys, link.containerKey)
		}
	}
	return strings.Join(keys, ", ")
}

// linksFromForm parses the editable "Contained in" row back into links.
func linksFromForm(raw any, existing []pendingIssueLink) []pendingIssueLink {
	text, _ := raw.(string)
	text = strings.TrimSpace(text)
	if text == "" || strings.EqualFold(text, "None") {
		return nil
	}
	if len(existing) == 0 || existing[0].linkType == "" {
		return nil
	}
	linkType := existing[0].linkType
	var links []pendingIssueLink
	for _, key := range strings.Fields(strings.ReplaceAll(text, ",", " ")) {
		links = append(links, pendingIssueLink{linkType: linkType, containerKey: key})
	}
	return links
}

// applySourcePrefill copies as many target create fields as possible from the
// source issue.
func applySourcePrefill(fields []components.CreateFormField, src *jira.Issue, isCloud bool) {
	for i := range fields {
		fid := fields[i].FieldID
		if skipSourcePrefill[fid] {
			continue
		}

		raw, ok := src.RawFields[fid]
		if !ok && strings.HasPrefix(fid, "customfield_") {
			raw, ok = src.CustomFields[fid]
		}
		if !ok || raw == nil {
			if val, display, ok := typedSourceValue(fid, src, isCloud); ok {
				fields[i].Value = val
				fields[i].DisplayValue = display
			}
			continue
		}

		val, display := sourceFieldValue(fields[i], raw, isCloud)
		if val == nil || display == "" {
			continue
		}
		fields[i].Value = val
		fields[i].DisplayValue = display
	}
}

// typedSourceValue is the fallback for sources built without RawFields (for
// example a search row that was never opened).
func typedSourceValue(fid string, src *jira.Issue, isCloud bool) (any, string, bool) {
	switch fid {
	case fldPriority:
		if src.Priority != nil {
			return map[string]string{"id": src.Priority.ID}, src.Priority.Name, true
		}
	case fldAssignee:
		if src.Assignee != nil {
			return personRef(src.Assignee.AccountID, isCloud), src.Assignee.DisplayName, true
		}
	case fldReporter:
		if src.Reporter != nil {
			return personRef(src.Reporter.AccountID, isCloud), src.Reporter.DisplayName, true
		}
	case fldLabels:
		if len(src.Labels) > 0 {
			return src.Labels, strings.Join(src.Labels, ", "), true
		}
	case fldComponents:
		if len(src.Components) > 0 {
			ids := make([]map[string]string, 0, len(src.Components))
			names := make([]string, 0, len(src.Components))
			for _, c := range src.Components {
				ids = append(ids, map[string]string{"id": c.ID})
				names = append(names, c.Name)
			}
			return ids, strings.Join(names, ", "), true
		}
	case fldSprint:
		if src.Sprint != nil {
			return map[string]string{"id": strconv.Itoa(src.Sprint.ID)}, src.Sprint.Name, true
		}
	}
	return nil, "", false
}

func personRef(id string, isCloud bool) map[string]string {
	key := fldName
	if isCloud {
		key = fldAccountID
	}
	return map[string]string{key: id}
}

// sourceFieldValue converts a raw GET issue value into the shape the create
// form submit expects.
func sourceFieldValue(field components.CreateFormField, raw any, isCloud bool) (any, string) {
	if field.FieldID == "timetracking" {
		if m, ok := raw.(map[string]any); ok {
			display := firstString(m["originalEstimate"], m["remainingEstimate"])
			if display != "" {
				return m, display
			}
		}
	}
	switch field.Type {
	case components.CFFieldPerson:
		return sourcePersonValue(raw, isCloud)
	case components.CFFieldTeam:
		id, name, ok := resolveAllowed(field, raw)
		if !ok || id == "" {
			return nil, ""
		}
		return id, name
	case components.CFFieldMultiSelect:
		return sourceMultiValue(field, raw)
	case components.CFFieldSingleSelect:
		id, name, ok := resolveAllowed(field, raw)
		if !ok || id == "" {
			return nil, ""
		}
		return map[string]string{"id": id}, name
	case components.CFFieldMultiText:
		s := rawStringValue(raw)
		if s == "" {
			return nil, ""
		}
		return s, s
	default:
		switch v := raw.(type) {
		case string:
			if v == "" {
				return nil, ""
			}
			return v, v
		case float64:
			return v, fmt.Sprintf("%g", v)
		case bool:
			return v, strconv.FormatBool(v)
		}
		if id, name, ok := resolveAllowed(field, raw); ok && id != "" {
			return id, name
		}
		s := rawStringValue(raw)
		if s == "" {
			return nil, ""
		}
		return s, s
	}
}

func sourcePersonValue(raw any, isCloud bool) (any, string) {
	m, ok := raw.(map[string]any)
	if !ok {
		id := rawStringValue(raw)
		if id == "" {
			return nil, ""
		}
		return personRef(id, isCloud), id
	}
	id := firstString(m["accountId"], m["name"], m["id"])
	if id == "" {
		return nil, ""
	}
	display := firstString(m["displayName"], m["name"], m["accountId"], id)
	return personRef(id, isCloud), display
}

func sourceMultiValue(field components.CreateFormField, raw any) (any, string) {
	arr, ok := raw.([]any)
	if !ok {
		id, name, ok := resolveAllowed(field, raw)
		if !ok || id == "" {
			return nil, ""
		}
		return []map[string]string{{"id": id}}, name
	}

	hasMaps := false
	for _, item := range arr {
		if _, ok := item.(map[string]any); ok {
			hasMaps = true
			break
		}
	}
	if hasMaps {
		ids := make([]map[string]string, 0, len(arr))
		names := make([]string, 0, len(arr))
		for _, item := range arr {
			id, name, ok := resolveAllowed(field, item)
			if !ok || id == "" {
				continue
			}
			ids = append(ids, map[string]string{"id": id})
			names = append(names, name)
		}
		if len(ids) == 0 {
			return nil, ""
		}
		return ids, strings.Join(names, ", ")
	}

	strs := make([]string, 0, len(arr))
	names := make([]string, 0, len(arr))
	for _, item := range arr {
		s := rawStringValue(item)
		if s == "" {
			continue
		}
		strs = append(strs, s)
		names = append(names, s)
	}
	if len(strs) == 0 {
		return nil, ""
	}
	return strs, strings.Join(names, ", ")
}

// resolveAllowed maps a raw GET value to an allowed target value by ID or label.
func resolveAllowed(field components.CreateFormField, raw any) (string, string, bool) {
	id, name := rawIDName(raw)
	if len(field.AllowedValues) == 0 {
		if id == "" {
			id = name
		}
		return id, name, id != ""
	}
	for _, av := range field.AllowedValues {
		if id != "" && av.ID == id {
			return av.ID, av.Label, true
		}
	}
	if name != "" {
		for _, av := range field.AllowedValues {
			if strings.EqualFold(av.Label, name) {
				return av.ID, av.Label, true
			}
		}
	}
	return "", "", false
}

func rawIDName(raw any) (string, string) {
	switch m := raw.(type) {
	case map[string]any:
		id := firstString(m["id"], m["key"])
		name := firstString(m["name"], m["value"], m["displayName"], id)
		return id, name
	case string:
		return m, m
	case float64:
		s := fmt.Sprintf("%g", m)
		return s, s
	}
	return "", ""
}

func rawStringValue(raw any) string {
	switch v := raw.(type) {
	case string:
		return v
	case float64:
		return fmt.Sprintf("%g", v)
	case bool:
		return strconv.FormatBool(v)
	case map[string]any:
		if s := firstString(v["value"], v["name"], v["displayName"]); s != "" {
			return s
		}
	}
	return ""
}

func firstString(values ...any) string {
	for _, v := range values {
		if s, ok := v.(string); ok && s != "" {
			return s
		}
	}
	return ""
}

// stripADFMedia removes media nodes from ADF that reference source issue attachments
func stripADFMedia(adf any) any {
	doc, ok := adf.(map[string]any)
	if !ok {
		return adf
	}
	content, ok := doc["content"].([]any)
	if !ok {
		return adf
	}
	var filtered []any
	for _, node := range content {
		n, ok := node.(map[string]any)
		if !ok {
			filtered = append(filtered, node)
			continue
		}
		nodeType, _ := n["type"].(string)
		if nodeType == "mediaSingle" || nodeType == "mediaGroup" || nodeType == "media" {
			continue
		}
		filtered = append(filtered, node)
	}
	result := make(map[string]any, len(doc))
	maps.Copy(result, doc)
	result["content"] = filtered
	return result
}

// formatCustomVal converts a custom field value to display string
func formatCustomVal(v any) string {
	if v == nil {
		return ""
	}
	switch val := v.(type) {
	case string:
		return val
	case float64:
		return fmt.Sprintf("%g", val)
	case map[string]any:
		if name, ok := val["displayName"].(string); ok {
			return name
		}
		if name, ok := val["value"].(string); ok {
			return name
		}
		if name, ok := val["name"].(string); ok {
			return name
		}
		return ""
	case []any:
		var parts []string
		for _, item := range val {
			parts = append(parts, formatCustomVal(item))
		}
		return strings.Join(parts, ", ")
	}
	return ""
}

var skipCreateFields = map[string]bool{
	"project":    true,
	"issuetype":  true,
	"attachment": true,
	"issuelinks": true,
	"parent":     true,
}

var supportedSchemaTypes = map[string]bool{
	"string":       true,
	"array":        true,
	"priority":     true,
	schemaUser:     true,
	"option":       true,
	"number":       true,
	"date":         true,
	"datetime":     true,
	"timetracking": true,
}

func (a *App) buildCreateFields(meta []jira.CreateMetaField) []components.CreateFormField {
	knownOrder := []string{"summary", "description", fldPriority, fldAssignee, fldLabels, fldComponents, fldSprint}
	metaMap := make(map[string]jira.CreateMetaField)
	for _, f := range meta {
		metaMap[f.FieldID] = f
	}

	added := make(map[string]bool)
	var fields []components.CreateFormField

	if a.createCtx.parentKey == "" {
		fields = append(fields, components.CreateFormField{
			Name:         "Project",
			FieldID:      "project",
			Type:         components.CFFieldSingleSelect,
			Required:     true,
			Value:        map[string]string{"key": a.createCtx.projectKey},
			DisplayValue: a.createCtx.projectKey,
		})
	}
	fields = append(fields, components.CreateFormField{
		Name:         "Issue type",
		FieldID:      "issuetype",
		Type:         components.CFFieldSingleSelect,
		Required:     true,
		Value:        map[string]string{"id": a.createCtx.issueTypeID},
		DisplayValue: a.createCtx.issueTypeName,
	})
	if keys := containedInKeys(a.createCtx.links); keys != "" {
		fields = append(fields, components.CreateFormField{
			Name:         "Contained in",
			FieldID:      fldContainedIn,
			Type:         components.CFFieldSingleText,
			Value:        keys,
			DisplayValue: keys,
		})
	}

	for _, fid := range knownOrder {
		mf, ok := metaMap[fid]
		if !ok {
			switch fid {
			case "summary":
				mf = jira.CreateMetaField{FieldID: "summary", Name: "Summary", Required: true, Schema: jira.CreateMetaSchema{Type: "string", System: "summary"}}
			case "description":
				mf = jira.CreateMetaField{FieldID: "description", Name: "Description", Required: false, Schema: jira.CreateMetaSchema{Type: "string", System: "description"}}
			default:
				continue
			}
		}
		fields = append(fields, a.metaToFormField(mf))
		added[fid] = true
	}

	cfgFields := make(map[string]config.FieldConfig)
	for _, cf := range a.cfg.Fields {
		cfgFields[cf.ID] = cf
	}

	var remaining []jira.CreateMetaField
	for _, mf := range meta {
		if added[mf.FieldID] || skipCreateFields[mf.FieldID] {
			continue
		}
		if !supportedSchemaTypes[mf.Schema.Type] && cfgFields[mf.FieldID].Type != "team" {
			continue
		}
		remaining = append(remaining, mf)
	}
	sort.SliceStable(remaining, func(i, j int) bool {
		if remaining[i].Required != remaining[j].Required {
			return remaining[i].Required
		}
		return false
	})
	for _, mf := range remaining {
		ff := a.metaToFormField(mf)
		if name := cfgFields[mf.FieldID].Name; name != "" {
			ff.Name = name
		}
		fields = append(fields, ff)
	}

	// Configured team fields may not be returned by create metadata (the
	// Atlassian Teams field uses an unsupported schema type).
	for _, cf := range a.cfg.Fields {
		if cf.Type != "team" || added[cf.ID] {
			continue
		}
		if _, ok := metaMap[cf.ID]; ok {
			continue
		}
		name := cf.Name
		if name == "" {
			name = cf.ID
		}
		fields = append(fields, a.metaToFormField(jira.CreateMetaField{
			FieldID: cf.ID,
			Name:    name,
			Schema:  jira.CreateMetaSchema{Type: "team"},
		}))
	}

	return fields
}

const (
	schemaArray = "array"
	schemaUser  = "user"
)

// metaToFormField converts one CreateMetaField to CreateFormField
func (a *App) metaToFormField(mf jira.CreateMetaField) components.CreateFormField {
	ft := components.CFFieldSingleText
	cfgType := a.configuredFieldType(mf.FieldID)
	switch {
	case cfgType == "team":
		ft = components.CFFieldTeam
		if a.teamFetchFailed {
			ft = components.CFFieldSingleText
		}
	case cfgType == "select":
		ft = components.CFFieldSingleSelect
	case cfgType == "multiselect":
		ft = components.CFFieldMultiSelect
	case cfgType == schemaUser:
		ft = components.CFFieldPerson
	case cfgType == "text":
		ft = components.CFFieldSingleText
	case cfgType == "textarea":
		ft = components.CFFieldMultiText
	case mf.Schema.System == "description":
		ft = components.CFFieldMultiText
	case mf.Schema.System == fldPriority || mf.Schema.System == "issuetype" || mf.Schema.System == fldSprint:
		ft = components.CFFieldSingleSelect
	case mf.Schema.System == fldAssignee || mf.Schema.System == "reporter":
		ft = components.CFFieldPerson
	case mf.Schema.System == fldLabels:
		ft = components.CFFieldMultiSelect
	case mf.Schema.System == fldComponents:
		ft = components.CFFieldMultiSelect
	case mf.Schema.Type == "option":
		ft = components.CFFieldSingleSelect
	case mf.Schema.Type == schemaArray && mf.Schema.Items == "option":
		ft = components.CFFieldMultiSelect
	case mf.Schema.Type == schemaArray && mf.Schema.Items == schemaUser:
		ft = components.CFFieldMultiSelect
	case mf.Schema.Type == schemaArray && mf.Schema.Items == "string":
		ft = components.CFFieldMultiSelect
	case mf.Schema.Type == schemaArray:
		ft = components.CFFieldMultiSelect
	case mf.Schema.Type == schemaUser:
		ft = components.CFFieldPerson
	case len(mf.AllowedValues) > 0:
		ft = components.CFFieldSingleSelect
	}

	allowed := make([]components.ModalItem, 0, len(mf.AllowedValues))
	for _, v := range mf.AllowedValues {
		allowed = append(allowed, components.ModalItem{ID: v.ID, Label: v.Name})
	}
	if ft == components.CFFieldTeam {
		allowed = teamItems(a.teams)
	}

	ff := components.CreateFormField{
		Name:          mf.Name,
		FieldID:       mf.FieldID,
		Type:          ft,
		Required:      mf.Required,
		AllowedValues: allowed,
		SchemaItems:   mf.Schema.Items,
		Number:        mf.Schema.Type == "number",
	}

	// Default the reporter to the current user, matching Jira's own behaviour
	// (reporter = creator). The user can still change or clear it.
	if mf.Schema.System == "reporter" && a.currentUser != nil {
		key := fldName
		if a.isCloud {
			key = fldAccountID
		}
		ff.Value = map[string]string{key: a.currentUser.AccountID}
		ff.DisplayValue = a.currentUser.DisplayName
	}

	if !mf.Required && ff.DisplayValue == "" && ft != components.CFFieldMultiText {
		ff.DisplayValue = "None"
	}

	return ff
}

func (a *App) hasTeamField() bool {
	for _, f := range a.cfg.Fields {
		if f.Type == "team" {
			return true
		}
	}
	return false
}

func teamItems(teams []jira.Team) []components.ModalItem {
	items := make([]components.ModalItem, 0, len(teams))
	for _, team := range teams {
		items = append(items, components.ModalItem{ID: team.ID, Label: team.Name})
	}
	return items
}

// showTeamPicker opens the team picker, fetching teams first when the startup
// cache is not ready yet.
func (a *App) showTeamPicker(title string) (tea.Model, tea.Cmd) {
	if len(a.teams) > 0 {
		a.modal.Show(title, teamItems(a.teams))
		return a, nil
	}
	a.pendingTeamPick = title
	return a, fetchTeams(a.client)
}

// handleTeamsLoaded caches team options and opens any picker waiting on them.
func (a *App) handleTeamsLoaded(msg teamsLoadedMsg) (tea.Model, tea.Cmd) {
	if msg.err != nil || len(msg.teams) == 0 {
		a.teamFetchFailed = true
		a.pendingTeamPick = ""
		if a.createForm.IsVisible() {
			a.createForm.UseTeamTextFallback()
			a.createForm.Resume()
		}
		reason := "no teams returned"
		if msg.err != nil {
			reason = msg.err.Error()
		}
		a.statusPanel.SetError("load teams: " + reason + " (enter the team ID as text)")
		return a, nil
	}
	a.teams = msg.teams
	a.teamFetchFailed = false
	if title := a.pendingTeamPick; title != "" {
		a.pendingTeamPick = ""
		a.modal.Show(title, teamItems(a.teams))
	}
	return a, nil
}

// handleIssueCreated closes form and refreshes issue list
func (a *App) handleIssueCreated(msg issueCreatedMsg) (tea.Model, tea.Cmd) {
	pending := a.createCtx.links
	a.createForm.Hide()
	a.createCtx = createCtx{}
	if msg.issue != nil {
		a.helpBar.SetStatusMsg("Created " + msg.issue.Key)
		if a.cfg.GUI.ShouldSelectCreatedIssue() {
			a.gitDetectedKey = msg.issue.Key
			a.detailView.SetIssue(nil)
		}
		cmds := []tea.Cmd{a.fetchActiveTab(), fetchIssueDetail(a.client, msg.issue.Key)}
		for _, link := range pending {
			cmds = append(cmds, addIssueLink(a.client, link.linkType, link.containerKey, msg.issue.Key))
		}
		return a, tea.Batch(cmds...)
	}
	return a, a.fetchActiveTab()
}

// handleIssueUpdated re-fetches issue data after an update. Parent changes also
// drop the hierarchy tab cache so the next switch shows the new parent/children.
func (a *App) handleIssueUpdated(msg issueUpdatedMsg) (tea.Model, tea.Cmd) {
	if msg.field == "parent" {
		a.issuesList.InvalidateTabCache()
	}
	return a, fetchIssueDetail(a.client, msg.issueKey)
}
