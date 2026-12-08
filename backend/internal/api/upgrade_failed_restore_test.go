package api

import (
	"errors"
	"go/ast"
	"go/parser"
	"go/token"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
	"time"
)

// Owner's ruling R24-1 (2026-12-08, "b"): while an upgrade has failed, Restore on Settings › Backups works; the chosen
// backup is put in place at the next start, before HOPS tries the upgrade again. Nothing else opens.

// failedUpgradeTextFiles are the files whose words the failed-upgrade page shows (the upgrade's What and ToDo, the
// safety backup's place, the start's own refusals).
var failedUpgradeTextFiles = []string{
	filepath.Join("..", "store", "upgrade.go"),
	filepath.Join("..", "store", "oldtables.go"),
	filepath.Join("..", "store", "convert.go"),
	filepath.Join("..", "..", "cmd", "hops", "startup_upgrade.go"),
}

// sourceTexts is every string an upgrade's words can be made of in file: each constant, with the constants it is built
// from put in (another package's constant as «pkg.Name»), and each string literal on its own.
func sourceTexts(t *testing.T, file string) []string {
	t.Helper()
	f, err := parser.ParseFile(token.NewFileSet(), file, nil, 0)
	if err != nil {
		t.Fatal(err)
	}
	exprs := map[string]ast.Expr{}
	for _, d := range f.Decls {
		g, ok := d.(*ast.GenDecl)
		if !ok || g.Tok != token.CONST {
			continue
		}
		for _, s := range g.Specs {
			v := s.(*ast.ValueSpec)
			for i, n := range v.Names {
				if i < len(v.Values) {
					exprs[n.Name] = v.Values[i]
				}
			}
		}
	}
	var eval func(e ast.Expr, depth int) string
	eval = func(e ast.Expr, depth int) string {
		if depth > 20 {
			return ""
		}
		switch x := e.(type) {
		case *ast.BasicLit:
			if s, err := strconv.Unquote(x.Value); err == nil {
				return s
			}
		case *ast.BinaryExpr:
			return eval(x.X, depth+1) + eval(x.Y, depth+1)
		case *ast.ParenExpr:
			return eval(x.X, depth+1)
		case *ast.Ident:
			if v, ok := exprs[x.Name]; ok {
				return eval(v, depth+1)
			}
		case *ast.SelectorExpr:
			if p, ok := x.X.(*ast.Ident); ok {
				return "«" + p.Name + "." + x.Sel.Name + "»"
			}
		}
		return ""
	}
	var out []string
	for _, e := range exprs {
		out = append(out, eval(e, 0))
	}
	ast.Inspect(f, func(n ast.Node) bool {
		if lit, ok := n.(*ast.BasicLit); ok && lit.Kind == token.STRING {
			if s, err := strconv.Unquote(lit.Value); err == nil {
				out = append(out, s)
			}
		}
		return true
	})
	return out
}

// Every Settings page the failed-upgrade page's words send the admin to is one HOPS serves while the upgrade has
// failed, for what the words ask: reading Settings › Backups (the safety backup's place), and Restore on it (review
// R24-1). A text naming any other Settings page, or asking for something on Settings › Backups the gate refuses, fails.
func TestTheFailedUpgradePageSendsTheAdminOnlyWhereHOPSServes(t *testing.T) {
	allowed := func(method, path string) bool {
		return openWhileFailed(httptest.NewRequest(method, path, nil))
	}
	checked := 0
	for _, file := range failedUpgradeTextFiles {
		for _, text := range sourceTexts(t, file) {
			if !strings.Contains(text, "Settings ›") {
				continue
			}
			checked++
			rest := strings.ReplaceAll(text, "Settings › Backups", "")
			if strings.Contains(rest, "Settings ›") {
				t.Errorf("%s: %q names a Settings page HOPS doesn't serve while an upgrade has failed", filepath.Base(file), text)
			}
			if !allowed(http.MethodGet, "/api/backups") {
				t.Errorf("%s: %q names Settings › Backups, which isn't served while an upgrade has failed", filepath.Base(file), text)
			}
			if strings.Contains(text, "Restore") || strings.Contains(text, "«database.RestoreButton»") {
				if !allowed(http.MethodPost, "/api/backups/hops-backup-2026-12-01_06-00-00Z_manual.db.gz") {
					t.Errorf("%s: %q asks for Restore on Settings › Backups, which HOPS refuses while an upgrade has failed", filepath.Base(file), text)
				}
			}
		}
	}
	if checked == 0 {
		t.Fatal("no failed-upgrade text names a Settings page: the test read nothing it could check")
	}
}

// What the gate lets through while an upgrade has failed: Restore of a named backup, and nothing else that changes
// anything (the other backup actions, their sentinels, any other page).
func TestTheGateOpensOnlyRestoreWhileAnUpgradeHasFailed(t *testing.T) {
	const name = "hops-backup-2026-12-01_06-00-00Z_manual.db.gz"
	for _, c := range []struct {
		method, path string
		open         bool
	}{
		{http.MethodPost, "/api/backups/" + name, true},
		{http.MethodGet, "/api/backups/" + name, true},
		{http.MethodGet, "/api/backups", true},
		{http.MethodPost, "/api/backups", false},
		{http.MethodPatch, "/api/backups/" + name, false},
		{http.MethodDelete, "/api/backups/" + name, false},
		{http.MethodPost, "/api/backups/upload", false},
		{http.MethodPost, "/api/backups/cleanup", false},
		{http.MethodPost, "/api/backups/check", false},
		{http.MethodDelete, "/api/backups/pending-restore", false},
		{http.MethodDelete, "/api/backups/leftover", false},
		{http.MethodDelete, "/api/backups/damaged-copy", false},
		{http.MethodPost, "/api/backups/" + name + "/x", false},
		{http.MethodPost, "/api/restart", false},
		{http.MethodPost, "/api/config/reset", false},
	} {
		if got := openWhileFailed(httptest.NewRequest(c.method, c.path, nil)); got != c.open {
			t.Errorf("%s %s: open %v, want %v", c.method, c.path, got, c.open)
		}
	}
}

// Restore works while the upgrade has failed: signed in, with the CSRF token, it is staged (applied at the next start,
// before the upgrade runs again) and HOPS restarts; without the token, or signed out, nothing is staged.
func TestARestoreWorksWhileTheUpgradeHasFailed(t *testing.T) {
	r, h, _ := tablesInstall(t, "v2_basic.v31.json")
	session, csrf := loginTestUserWithCSRF(t, h)
	_, made := send(t, h, http.MethodPost, "/api/backups", nil, session, csrf)
	name := made["name"].(string)
	r.SetUpgradeOutcome(UpgradeOutcome{Failed: true, Plain: "HOPS couldn't read your saved dashboards"})
	pending := filepath.Join(r.config.DataDir, "hops.db.restore-pending")
	notStaged := func(what string) {
		t.Helper()
		if _, err := os.Stat(pending); !errors.Is(err, os.ErrNotExist) {
			t.Fatalf("%s: a restore was staged (%v)", what, err)
		}
	}
	w := httptest.NewRecorder()
	h.ServeHTTP(w, httptest.NewRequest(http.MethodPost, "/api/backups/"+name, strings.NewReader(`{"password":"a-new-password-1"}`)))
	if w.Code != http.StatusUnauthorized || strings.Contains(w.Body.String(), "dashboards") {
		t.Fatalf("signed out: %d %s", w.Code, w.Body.String())
	}
	notStaged("signed out")
	w = httptest.NewRecorder()
	h.ServeHTTP(w, authedRequest(http.MethodPost, "/api/backups/"+name, strings.NewReader(`{"password":"a-new-password-1"}`), session, ""))
	if w.Code != http.StatusForbidden {
		t.Fatalf("no CSRF token: %d %s", w.Code, w.Body.String())
	}
	notStaged("no CSRF token")
	code, b := send(t, h, http.MethodPost, "/api/backups/"+name, map[string]any{"password": "a-new-password-1"}, session, csrf)
	if code != http.StatusOK || b["restarting"] != true {
		t.Fatalf("restore: %d %v", code, b)
	}
	if _, err := os.Stat(pending); err != nil {
		t.Fatalf("not staged: %v", err)
	}
	select {
	case <-r.ShutdownRequested():
	case <-time.After(5 * time.Second):
		t.Fatal("no restart was asked for")
	}
}

// A damaged backup is refused while the upgrade has failed, as at any other time: nothing staged, the same words.
func TestADamagedBackupIsRefusedWhileTheUpgradeHasFailed(t *testing.T) {
	r, h, db := tablesInstall(t, "v2_basic.v31.json")
	session, csrf := loginTestUserWithCSRF(t, h)
	_, made := send(t, h, http.MethodPost, "/api/backups", nil, session, csrf)
	name := made["name"].(string)
	if _, err := db.Exec(`UPDATE backups SET damaged_at = 1800000000000, damage_detail = 'gzip: invalid header' WHERE file_name = ?`, name); err != nil {
		t.Fatal(err)
	}
	r.SetUpgradeOutcome(UpgradeOutcome{Failed: true, Plain: "HOPS couldn't read your saved dashboards"})
	code, b := send(t, h, http.MethodPost, "/api/backups/"+name, map[string]any{"password": "a-new-password-1"}, session, csrf)
	if code != http.StatusUnprocessableEntity || !strings.HasPrefix(fmt_(b["error"]), "This backup is damaged and can't be restored, so nothing was restored.") {
		t.Fatalf("damaged: %d %v", code, b)
	}
	if _, err := os.Stat(filepath.Join(r.config.DataDir, "hops.db.restore-pending")); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("a damaged backup was staged: %v", err)
	}
}

// The failed-upgrade page's sentence ends with a full stop, whichever failure it is (review R24-6): the upgrade's words
// end bare (UpgradeFailure.Plain, the start's own refusals), so the page's hint is made a sentence where it is sent.
func TestTheFailedUpgradePagesSentenceEndsWithAFullStop(t *testing.T) {
	r, h, _ := tablesInstall(t, "v2_basic.v31.json")
	r.SetUpgradeOutcome(UpgradeOutcome{Failed: true, Plain: "This data was last used by a newer HOPS (9.0.0), so this HOPS (3.2.0) didn't change it. Start the newer HOPS again"})
	session := loginTestUser(t, h)
	_, body, _ := getJSON(t, h, "/api/config?dashboard=", session)
	if hint := fmt_(body["backupHint"]); !strings.HasSuffix(hint, "Start the newer HOPS again.") {
		t.Fatalf("%q", hint)
	}
}
