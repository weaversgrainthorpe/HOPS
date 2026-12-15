package store

import (
	"context"
	"testing"
)

// Task 195's promise (phase 3.12 b4d): when HOPS removes pictures (an import, an upgrade, a restore), the admin is
// told at sign-in, with a way to Settings › Database › Removed pictures. The store's notice read says which notices
// mean that (PicturesRemoved), and gives them the link to the list (Link), so the page never guesses from an id.

func wantRemovedPicturesLink(t *testing.T, n ShownNotice) {
	t.Helper()
	if !n.PicturesRemoved {
		t.Errorf("%s: not marked as saying pictures were removed", n.Kind)
	}
	if n.Link == nil || n.Link.Href != RemovedPicturesHref || n.Link.Label != "Settings › Database › Removed pictures" {
		t.Errorf("%s: link %+v, want Settings › Database › Removed pictures", n.Kind, n.Link)
	}
}

func TestAnImportThatRemovedPicturesSaysSoWithALinkToTheList(t *testing.T) {
	srv, _ := pictureSite(t)
	db, p := created(t), newPictures(t)
	if _, err := ImportFile(context.Background(), db, p, outsideDoc(t, srv.URL), ImportOptions{FileName: "hops-export.json"}); err != nil {
		t.Fatalf("%v (%s)", err, technicalOf(err))
	}
	ns, err := ListNotices(context.Background(), db)
	if err != nil {
		t.Fatal(err)
	}
	n, count := reportOf(t, ns, ImportPicturesRemovedKind)
	if count != 1 {
		t.Fatalf("%d import notices", count)
	}
	wantRemovedPicturesLink(t, n)
}

func TestAnUpgradeThatRemovedPicturesSaysSoWithALinkToTheList(t *testing.T) {
	in := oldInstall(t, "v3.1.0", "configdoc/testdata/v3_showcase_export.json")
	mustExec(t, in.db, `UPDATE config SET data = json_set(data, '$.dashboards[0].tabs[0].root.children[0].iconUrl', '/icons/gone.png')`)
	in.mustUpgrade()
	ns, err := ListNotices(context.Background(), in.db)
	if err != nil {
		t.Fatal(err)
	}
	r, n := reportOf(t, ns, upgradeNoticeKind)
	if n != 1 {
		t.Fatalf("%d upgrade reports", n)
	}
	wantRemovedPicturesLink(t, r)
	for _, it := range r.Items {
		if it.Kind == ItemPicturesRemoved {
			t.Errorf("the fact is shown as a line: %+v", it)
		}
	}
	// Once its list is deleted on Removed pictures, the report no longer says it (the list is gone).
	rs, err := ListRemovals(context.Background(), in.db)
	if err != nil || len(rs) == 0 {
		t.Fatalf("lists %v, %v", rs, err)
	}
	for _, l := range rs {
		if err := DeleteRemoval(context.Background(), in.db, l.ID); err != nil {
			t.Fatal(err)
		}
	}
	ns, err = ListNotices(context.Background(), in.db)
	if err != nil {
		t.Fatal(err)
	}
	if r, _ := reportOf(t, ns, upgradeNoticeKind); r.PicturesRemoved || r.Link != nil {
		t.Errorf("after its lists were deleted the report still points at them: %+v, %+v", r.PicturesRemoved, r.Link)
	}
}

func TestAnUpgradeThatRemovedNothingDoesntSayPicturesWereRemoved(t *testing.T) {
	in := oldInstall(t, "v3.1.0", "configdoc/testdata/v3_showcase_export.json")
	in.mustUpgrade()
	ns, err := ListNotices(context.Background(), in.db)
	if err != nil {
		t.Fatal(err)
	}
	if rs, err := ListRemovals(context.Background(), in.db); err != nil || len(rs) != 0 {
		t.Fatalf("the showcase upgrade made removed-pictures lists (%v, %v): this test needs one that removes none", rs, err)
	}
	for _, n := range ns {
		if n.PicturesRemoved || n.Link != nil {
			t.Errorf("%s says pictures were removed: %+v", n.Kind, n.Link)
		}
	}
}

func TestAConvertedRestoreThatRemovedPicturesSaysSoWithALinkToTheList(t *testing.T) {
	f := stageOldBackup(t)
	applied, err := ApplyRestore(context.Background(), f.dir, "3.2.0", unreached)
	if err != nil || !applied.Applied() || applied.Converted == nil {
		t.Fatalf("ApplyRestore: %+v, %v", applied, err)
	}
	db := openLiveDB(t, f.dir)
	ns, err := ListNotices(context.Background(), db)
	if err != nil {
		t.Fatal(err)
	}
	r, n := reportOf(t, ns, RestoreReportKind)
	if n != 1 {
		t.Fatalf("%d restore reports", n)
	}
	wantRemovedPicturesLink(t, r)
}
