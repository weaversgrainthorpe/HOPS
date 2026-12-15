package api

import (
	"bytes"
	"crypto/sha256"
	"encoding/binary"
	"encoding/hex"
	"encoding/json"
	"github.com/weaversgrainthorpe/HOPS/internal/hopstime"
	"github.com/weaversgrainthorpe/HOPS/internal/store"
	"hash/crc32"
	"image"
	"image/color"
	"image/jpeg"
	"image/png"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/weaversgrainthorpe/HOPS/internal/database"
)

// A backup's pictures: the notice of pictures a restore couldn't find, the archive's pictures checked like uploads,
// and clean-up of unknown pictures. (A backup's download and upload with its pictures, on the tables: store
// TestABackupDownloadsWithItsPicturesAndComesBackWithItsOwnTime, TestAFileThatIsntAUsableBackupIsRefusedSayingWhich.)
// Synthetic data only.

func TestRestoreImagesNoticeIsShownAndDismissible(t *testing.T) {
	n := backupProblemNotice(store.BackupProblem{Kind: database.ProblemRestoreImages, At: hopstime.Stamp(time.Now()),
		Reason: "After the restore, 1 picture the restored data uses couldn't be found anywhere and will show as broken: icons/x.png"})
	if n.Sticky || !strings.Contains(n.Text, "icons/x.png") {
		t.Fatalf("notice %+v", n)
	}
	if kind, ok := dismissibleBackupNotice(n.ID); !ok || kind != database.ProblemRestoreImages {
		t.Fatal("not dismissible")
	}
	ir := backupProblemNotice(store.BackupProblem{Kind: database.ProblemAtticIndexRebuilt, At: hopstime.Stamp(time.Now()), Reason: "The attic index was missing; HOPS rebuilt it"})
	if kind, ok := dismissibleBackupNotice(ir.ID); ir.Sticky || !ok || kind != database.ProblemAtticIndexRebuilt || !strings.Contains(ir.Text, "rebuilt") {
		t.Fatalf("index-rebuilt notice %+v", ir)
	}
	for _, k := range []string{database.ProblemAtticBlocked, database.ProblemAtticDeleteFailed, database.ProblemAtticLarge} {
		n := backupProblemNotice(store.BackupProblem{Kind: k, At: hopstime.Stamp(time.Now()), Reason: "why it happened"})
		if !n.Sticky || !strings.Contains(strings.ToLower(n.Text), "why it happened") || strings.HasPrefix(n.Text, "A backup problem") {
			t.Errorf("%s: %+v", k, n)
		}
		if _, ok := dismissibleBackupNotice(n.ID); ok {
			t.Errorf("%s is dismissible", k)
		}
	}
}

func sha(b []byte) string { h := sha256.Sum256(b); return hex.EncodeToString(h[:]) }

func TestArchiveImagesAreProcessedLikeUploads(t *testing.T) {
	// An icon PNG is re-encoded at most 128×128, like an icon upload.
	big := image.NewRGBA(image.Rect(0, 0, 300, 200))
	big.Set(5, 5, color.RGBA{0, 0, 255, 255})
	var pb bytes.Buffer
	png.Encode(&pb, big)
	out, err := processArchiveImage("icons", "a.png", pb.Bytes())
	if err != nil {
		t.Fatal(err)
	}
	cfg, _, err := image.DecodeConfig(bytes.NewReader(out))
	if err != nil || cfg.Width != 128 {
		t.Fatalf("not resized: %+v %v", cfg, err)
	}
	// A background JPEG is decoded and kept as is (backgrounds aren't re-encoded on upload).
	var jb bytes.Buffer
	jpeg.Encode(&jb, big, nil)
	if out, err := processArchiveImage("backgrounds", "b.jpg", jb.Bytes()); err != nil || !bytes.Equal(out, jb.Bytes()) {
		t.Fatalf("background: %v", err)
	}
	// Refused: not an image, the wrong type for its name, a huge claimed size, an SVG background.
	// A tiny PNG whose header claims 65535×65535 (CRC fixed up).
	huge := append([]byte(nil), pngBytes(t)...)
	binary.BigEndian.PutUint32(huge[16:], 65535)
	binary.BigEndian.PutUint32(huge[20:], 65535)
	binary.BigEndian.PutUint32(huge[29:], crc32.ChecksumIEEE(huge[12:29]))
	for _, tc := range []struct {
		kind, name string
		data       []byte
		want       string
	}{
		{"icons", "a.png", []byte("not an image"), "isn't a picture HOPS can read"},
		{"backgrounds", "b.jpg", pb.Bytes(), "not what its name (.jpg) says"},
		{"backgrounds", "h.png", huge, "too large"},
		{"backgrounds", "s.svg", []byte("<svg/>"), "only icons"},
	} {
		if _, err := processArchiveImage(tc.kind, tc.name, tc.data); err == nil || !strings.Contains(err.Error(), tc.want) {
			t.Errorf("%s: %v, want %q", tc.name, err, tc.want)
		}
	}
	// An SVG icon is kept as is, like an SVG upload.
	if out, err := processArchiveImage("icons", "i.svg", []byte("<svg/>")); err != nil || string(out) != "<svg/>" {
		t.Fatalf("svg: %v", err)
	}
}

func TestCleanUpUnknownImagesAPI(t *testing.T) {
	dir := t.TempDir()
	_, router, db := setupTestRouterInDir(t, dir)
	c := newClient(t, router)
	// An attic version no name can be matched to (as after an index rebuild).
	if _, err := db.Exec(`INSERT OR REPLACE INTO config (id, data) VALUES (1, '{"schemaVersion":3,"dashboards":[{"id":"d","name":"D","iconUrl":"/icons/missing.png"}]}')`); err != nil {
		t.Fatal(err)
	}
	data := []byte("UNKNOWN")
	os.MkdirAll(filepath.Join(dir, "attic", "icons"), 0o755)
	os.WriteFile(filepath.Join(dir, "attic", "icons", sha(data)), data, 0o644)

	code, prev := c.do("GET", "/api/backups/attic-unknown", nil)
	if code != 200 {
		t.Fatalf("preview: %d %v", code, prev)
	}
	items := prev["items"].([]interface{})
	if len(items) != 1 || items[0].(map[string]interface{})["id"] != "icons/"+sha(data) {
		t.Fatalf("items %v", prev["items"])
	}
	if ws := prev["warnings"].([]interface{}); len(ws) == 0 || !strings.Contains(ws[0].(string), "icons/missing.png") {
		t.Fatalf("warnings %v", prev["warnings"])
	}
	// Confirmed: deleted. Without CSRF or signed in: refused.
	body := map[string]interface{}{"ids": []string{"icons/" + sha(data)}}
	raw, _ := json.Marshal(body)
	req := httptest.NewRequest("POST", "/api/backups/attic-unknown", bytes.NewReader(raw))
	req.Header.Set("Authorization", "Bearer "+c.token)
	rw := httptest.NewRecorder()
	router.ServeHTTP(rw, req)
	if rw.Code != http.StatusForbidden {
		t.Fatalf("without CSRF: %d", rw.Code)
	}
	code, resp := c.do("POST", "/api/backups/attic-unknown", body)
	if code != 200 || len(resp["deleted"].([]interface{})) != 1 {
		t.Fatalf("clean: %d %v", code, resp)
	}
	if _, err := os.Stat(filepath.Join(dir, "attic", "icons", sha(data))); !os.IsNotExist(err) {
		t.Fatal("not deleted")
	}
	if w := c.rawReq("DELETE", "/api/backups/attic-unknown", nil, ""); w.Code != http.StatusMethodNotAllowed {
		t.Fatalf("DELETE: %d", w.Code)
	}
}
