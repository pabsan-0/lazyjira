package jira

import (
	"net/http"
	"testing"

	"github.com/textfuel/lazyjira/v2/pkg/internal/testkit"
)

func TestClient_GetTeams_DiscoversOrgAndPaginates(t *testing.T) {
	t.Parallel()

	client, recorded := newSequenceClient(t, cloudOpts(),
		testkit.StubResponse{Status: http.StatusOK, Body: `{"cloudId": "cloud-1"}`},
		testkit.StubResponse{Status: http.StatusOK, Body: `{"data": {"tenantContexts": [{"orgId": "org-1"}]}}`},
		testkit.StubResponse{Status: http.StatusOK, Body: `{"cursor": "next", "entities": [{"teamId": "t1", "displayName": "Platform"}]}`},
		testkit.StubResponse{Status: http.StatusOK, Body: `{"entities": [{"teamId": "t2", "displayName": "Design"}]}`},
	)

	teams, err := client.GetTeams(t.Context())
	if err != nil {
		t.Fatalf("GetTeams: %v", err)
	}

	if len(*recorded) != 4 {
		t.Fatalf("made %d requests, want 4", len(*recorded))
	}
	testkit.AssertEqual(t, "tenant path", (*recorded)[0].Path, "/_edge/tenant_info")
	testkit.AssertEqual(t, "graphql path", (*recorded)[1].Path, "/gateway/api/graphql")
	testkit.AssertEqual(t, "teams path", (*recorded)[2].Path, "/gateway/api/public/teams/v1/org/org-1/teams")
	testkit.AssertEqual(t, "site id", (*recorded)[2].Query.Get("siteId"), "cloud-1")
	testkit.AssertEqual(t, "second cursor", (*recorded)[3].Query.Get("cursor"), "next")

	if len(teams) != 2 {
		t.Fatalf("len(teams) = %d, want 2", len(teams))
	}
	testkit.AssertEqual(t, "teams[0].ID", teams[0].ID, "t1")
	testkit.AssertEqual(t, "teams[1].Name", teams[1].Name, "Design")
}

func TestClient_GetTeams_UsesConfiguredOrgID(t *testing.T) {
	t.Parallel()

	opts := cloudOpts()
	opts.OrgID = "org-fixed"
	client, recorded := newSequenceClient(t, opts,
		testkit.StubResponse{Status: http.StatusOK, Body: `{"cloudId": "cloud-1"}`},
		testkit.StubResponse{Status: http.StatusOK, Body: `{"entities": [{"teamId": "t1", "displayName": "Platform"}]}`},
	)

	teams, err := client.GetTeams(t.Context())
	if err != nil {
		t.Fatalf("GetTeams: %v", err)
	}

	testkit.AssertEqual(t, "path", (*recorded)[1].Path, "/gateway/api/public/teams/v1/org/org-fixed/teams")
	if len(teams) != 1 {
		t.Fatalf("len(teams) = %d, want 1", len(teams))
	}
}

func TestClient_GetTeams_ServerUnsupported(t *testing.T) {
	t.Parallel()

	client, _ := newRecordingClient(t, serverOpts(), testkit.StubResponse{Status: http.StatusOK})
	if _, err := client.GetTeams(t.Context()); err == nil {
		t.Fatal("GetTeams on server should fail")
	}
}
