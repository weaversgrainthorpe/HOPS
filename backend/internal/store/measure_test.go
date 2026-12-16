package store

import (
	"database/sql"
	"fmt"
	"os"
	"testing"
)

// The measurements of design §6 (plan phase 1.3): a generated install of 50 dashboards and 3,000
// tiles and folders, its database size, and the time and memory of Assemble and Save for a 200-item
// and a 5,000-item dashboard. Run with:
//   go test ./internal/store/ -run '^$' -bench . -benchmem
// They are benchmarks, so the ordinary test run doesn't spend time on them.

// bigDashboard is a dashboard of about n tiles and folders: tabs of folders of tiles, with looks,
// status checks, notes, icons (built-in and yours) and backgrounds, as a large home lab might have.
func bigDashboard(id string, n int, yoursIcons, yoursBackgrounds int) *Dashboard {
	d := &Dashboard{ID: id, Name: "Dashboard " + id, Path: "/" + id,
		Background: &Background{Kind: BackgroundPicture, Picture: "preset:tech-lines.jpg", Fit: "cover"}}
	count := 0
	for ti := 0; count < n; ti++ {
		t := &Tab{ID: fmt.Sprintf("%s-t%d", id, ti), Name: fmt.Sprintf("Tab %d", ti), Look: Look{Icon: "mdi:home"}, Items: []*Item{}}
		if ti%2 == 0 {
			t.Background = &Background{Kind: BackgroundColour, Color: "#203040"}
		}
		for fi := 0; fi < 10 && count < n; fi++ {
			f := &Item{ID: fmt.Sprintf("%s-t%d-f%d", id, ti, fi), Kind: KindFolder, Name: fmt.Sprintf("Folder %d", fi),
				Placement: &Placement{X: 0, Y: fi * 20, W: 40, H: 20}, Look: Look{Icon: "mdi:folder", Color: "#335533"},
				Folder: &Folder{Open: true, ShowTitle: true, ContentSize: "small", Shape: "simple-tab", Items: []*Item{}}}
			count++
			for k := 0; k < 49 && count < n; k++ {
				it := &Item{ID: fmt.Sprintf("%s-t%d-f%d-%d", id, ti, fi, k), Name: fmt.Sprintf("Service %d", k),
					Description: "A service on the home network", Look: Look{Opacity: f64(0.9), TextColor: "light"}}
				switch {
				case yoursIcons > 0 && k%3 == 0:
					it.Icon = YoursRef(int64(1 + (count % yoursIcons)))
				case k%3 == 1:
					it.Icon = fmt.Sprintf("app:app%d", count%200)
				default:
					it.Icon = "mdi:server"
				}
				if k%10 == 9 {
					it.Kind, it.Note = KindNote, &Note{Shape: "pinned", Pin: "round", PinAt: "left", Droop: true}
				} else {
					it.Kind, it.Link = KindLink, &Link{URL: fmt.Sprintf("https://service%d.example.lan:8080/", count),
						StatusCheck: k%2 == 0}
					if k%4 == 0 {
						it.Link.UpCodes = []CodeRange{{200, 299}, {401, 401}}
					}
				}
				f.Folder.Items = append(f.Folder.Items, it)
				count++
			}
			if fi == 0 && yoursBackgrounds > 0 {
				f.Folder.Background = &Background{Kind: BackgroundSlideshow, Interval: iptr(30),
					Images: []string{YoursRef(int64(1 + ti%yoursBackgrounds)), "preset:abstract-network.jpg"}}
			}
			t.Items = append(t.Items, f)
		}
		d.Tabs = append(d.Tabs, t)
	}
	return d
}

// install makes the generated install: 500 icons and 100 backgrounds of yours, 50 dashboards of 60
// tiles and folders (3,000), and the extra dashboards the benchmarks read and save.
func install(b *testing.B, extra ...*Dashboard) *sql.DB {
	b.Helper()
	db, err := sql.Open("sqlite", "file:"+b.TempDir()+"/store.db?_pragma=foreign_keys(1)&_pragma=journal_mode(WAL)&_pragma=synchronous(NORMAL)&_pragma=busy_timeout(5000)")
	if err != nil {
		b.Fatal(err)
	}
	db.SetMaxOpenConns(1) // one connection, as HOPS keeps it (sqlitefile.Open), so a test can't pass on a second
	b.Cleanup(func() { _ = db.Close() })
	if err := Create(bg, db); err != nil {
		b.Fatal(err)
	}
	tx, err := db.Begin()
	if err != nil {
		b.Fatal(err)
	}
	for _, q := range []string{`INSERT INTO icon_categories (id, name, position) VALUES (1, 'Mine', 0)`,
		`INSERT INTO background_categories (id, name, position) VALUES (1, 'Mine', 0)`} {
		if _, err := tx.Exec(q); err != nil {
			b.Fatal(err)
		}
	}
	for i := 1; i <= 600; i++ {
		sha := fmt.Sprintf("%064x", i)
		if _, err := tx.Exec(`INSERT INTO picture_files (sha256, media_type, bytes, added_at) VALUES (?, 'image/png', 15000, 1)`, sha); err != nil {
			b.Fatal(err)
		}
		table := "icons"
		if i > 500 {
			table = "backgrounds"
		}
		if _, err := tx.Exec(`INSERT INTO `+table+` (picture_sha256, name, category_id, added_by, added_at) VALUES (?, ?, 1, 'upload', 1)`, sha, fmt.Sprintf("Picture %d", i)); err != nil {
			b.Fatal(err)
		}
	}
	if err := tx.Commit(); err != nil {
		b.Fatal(err)
	}
	for i := range 50 {
		if _, err := SaveDashboard(bg, db, bigDashboard(fmt.Sprintf("d%d", i), 60, 500, 100), 0); err != nil {
			b.Fatal(err)
		}
	}
	for _, d := range extra {
		if _, err := SaveDashboard(bg, db, d, 0); err != nil {
			b.Fatal(err)
		}
	}
	return db
}

func fileSize(b *testing.B, db *sql.DB) int64 {
	b.Helper()
	if _, err := db.Exec(`PRAGMA wal_checkpoint(TRUNCATE)`); err != nil {
		b.Fatal(err)
	}
	var file string
	if err := db.QueryRow(`SELECT file FROM pragma_database_list WHERE name = 'main'`).Scan(&file); err != nil {
		b.Fatal(err)
	}
	st, err := os.Stat(file)
	if err != nil {
		b.Fatal(err)
	}
	return st.Size()
}

// BenchmarkInstallSize: the database size of the generated install (50 dashboards, 3,000 items).
func BenchmarkInstallSize(b *testing.B) {
	for b.Loop() {
		db := install(b)
		var items, tabs int
		if err := db.QueryRow(`SELECT (SELECT count(*) FROM items), (SELECT count(*) FROM tabs)`).Scan(&items, &tabs); err != nil {
			b.Fatal(err)
		}
		b.ReportMetric(float64(fileSize(b, db))/1e6, "MB")
		b.ReportMetric(float64(items), "items")
		b.ReportMetric(float64(tabs), "tabs")
	}
}

func benchAssemble(b *testing.B, n int) {
	d := bigDashboard("big", n, 500, 100)
	db := install(b, d)
	b.ResetTimer()
	for b.Loop() {
		if _, err := Assemble(bg, db, "big"); err != nil {
			b.Fatal(err)
		}
	}
}

func BenchmarkAssemble200(b *testing.B)  { benchAssemble(b, 200) }
func BenchmarkAssemble5000(b *testing.B) { benchAssemble(b, 5000) }

// benchSave saves the n-item dashboard again with one tile renamed (the common edit): the save reads
// the stored copy, compares, writes two rows and reads the answer back.
func benchSave(b *testing.B, n int) {
	d := bigDashboard("big", n, 500, 100)
	db := install(b, d)
	rev := int64(1)
	it := d.Tabs[0].Items[0].Folder.Items[1]
	b.ResetTimer()
	for b.Loop() {
		it.Name = fmt.Sprintf("Renamed %d", rev)
		if _, err := SaveDashboard(bg, db, d, rev); err != nil {
			b.Fatal(err)
		}
		rev++
	}
}

func BenchmarkSave200(b *testing.B)  { benchSave(b, 200) }
func BenchmarkSave5000(b *testing.B) { benchSave(b, 5000) }

// benchCreate saves a new n-item dashboard (every row written).
func benchCreate(b *testing.B, n int) {
	db := install(b)
	i := 0
	b.ResetTimer()
	for b.Loop() {
		i++
		if _, err := SaveDashboard(bg, db, bigDashboard(fmt.Sprintf("new%d", i), n, 500, 100), 0); err != nil {
			b.Fatal(err)
		}
	}
}

func BenchmarkCreate200(b *testing.B)  { benchCreate(b, 200) }
func BenchmarkCreate5000(b *testing.B) { benchCreate(b, 5000) }
