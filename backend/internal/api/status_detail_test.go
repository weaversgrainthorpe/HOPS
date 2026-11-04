package api

import "testing"

func TestGetStatus_ReturnsDetail(t *testing.T) {
	router, db := setupTestRouter(t)
	c := newClient(t, router)
	seed(t, db)
	setTileCheck(t, db, "e1", true)
	if _, err := db.Exec(`INSERT INTO status_cache (entry_id, status, detail) VALUES ('e1','down','text not found in the first 256 KB')`); err != nil {
		t.Fatal(err)
	}
	code, resp := c.do("GET", "/api/status/e1", nil)
	if code != 200 || resp["detail"] != "text not found in the first 256 KB" {
		t.Fatalf("%d %v", code, resp)
	}
}

func TestGetStatus_OldRowHasNoDetailKey(t *testing.T) {
	router, db := setupTestRouter(t)
	c := newClient(t, router)
	seed(t, db)
	setTileCheck(t, db, "e1", true)
	if _, err := db.Exec(`INSERT INTO status_cache (entry_id, status) VALUES ('e1','up')`); err != nil {
		t.Fatal(err)
	}
	code, resp := c.do("GET", "/api/status/e1", nil)
	if _, has := resp["detail"]; code != 200 || has {
		t.Fatalf("%d %v", code, resp)
	}
}
