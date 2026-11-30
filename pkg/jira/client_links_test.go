package jira

import (
	"encoding/json"
	"net/http"
	"testing"

	"github.com/textfuel/lazyjira/v2/pkg/internal/testkit"
)

func TestClient_AddIssueLink(t *testing.T) {
	t.Parallel()

	client, recorded := newRecordingClient(t, cloudOpts(), testkit.StubResponse{Status: http.StatusCreated})

	if err := client.AddIssueLink(t.Context(), "Container", "PROJ-1", "PARENT-1"); err != nil {
		t.Fatalf("AddIssueLink: %v", err)
	}

	testkit.AssertEqual(t, "method", recorded.Method, http.MethodPost)
	testkit.AssertEqual(t, "path", recorded.Path, "/rest/api/3/issueLink")

	var body struct {
		Type         map[string]string `json:"type"`
		InwardIssue  map[string]string `json:"inwardIssue"`
		OutwardIssue map[string]string `json:"outwardIssue"`
	}
	if err := json.Unmarshal(recorded.Body, &body); err != nil {
		t.Fatalf("decode body: %v", err)
	}
	testkit.AssertEqual(t, "type", body.Type["name"], "Container")
	testkit.AssertEqual(t, "inward", body.InwardIssue["key"], "PROJ-1")
	testkit.AssertEqual(t, "outward", body.OutwardIssue["key"], "PARENT-1")
}
