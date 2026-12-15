package api

import (
	"context"
	"fmt"
	"testing"
	"time"

	"github.com/weaversgrainthorpe/HOPS/internal/store"
)

// Task 195's promise (phase 3.12 b4d): the notices GET /api/config sends carry each stored notice's kind, and a
// notice that tells of removed pictures says so (picturesRemoved) with its link to Settings › Database › Removed
// pictures, so the page tells the admin at sign-in from the notice's facts, never from the shape of its id.
func TestANoticeOfRemovedPicturesCarriesItsKindAndItsLink(t *testing.T) {
	_, h, storeDB := tablesInstall(t, "v2_basic.v31.json")
	ctx := context.Background()
	at := time.Date(2026, 12, 5, 9, 0, 1, 0, time.UTC).UnixMilli()
	for _, n := range []store.NewNotice{
		{Kind: store.ImportPicturesRemovedKind, Subject: "hops-export.json", At: at},
		{Kind: "restore-recovered", Subject: "applied", At: at},
	} {
		if err := store.RaiseNotice(ctx, storeDB, n); err != nil {
			t.Fatal(err)
		}
	}
	session := loginTestUser(t, h)
	_, body, _ := getJSON(t, h, "/api/config?dashboard=", session)
	kinds := map[string]map[string]any{}
	for _, raw := range body["notices"].([]any) {
		n := raw.(map[string]any)
		if k, ok := n["kind"].(string); ok {
			kinds[k] = n
		}
	}
	imp, other := kinds[store.ImportPicturesRemovedKind], kinds["restore-recovered"]
	if imp == nil || other == nil {
		t.Fatalf("kinds sent: %v", body["notices"])
	}
	link, _ := imp["link"].(map[string]any)
	if imp["picturesRemoved"] != true || fmt.Sprint(link["href"]) != "/settings/database/removed-pictures" ||
		fmt.Sprint(link["label"]) != "Settings › Database › Removed pictures" {
		t.Errorf("the import's notice: %v", imp)
	}
	if other["picturesRemoved"] != nil || other["link"] != nil {
		t.Errorf("a notice about something else: %v", other)
	}
}
