package discovery

import (
	"database/sql"
	"errors"
	"strings"
	"testing"
)

func TestValidatePattern(t *testing.T) {
	cases := []struct {
		name, p, wantErr string
	}{
		{"empty", "", "matches the empty string"},
		{"dotstar", ".*", "matches the empty string"},
		{"optional", "a?", "matches the empty string"},
		{"badsyntax", "(", "does not compile"},
		{"short", "abc", "is too short (min 4 chars)"},
		{"ok", "pi-?hole", ""},
		{"200", strings.Repeat("a", 200), ""},
		{"201", strings.Repeat("a", 201), "too long (max 200)"},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			err := ValidatePattern(c.p)
			if c.wantErr == "" {
				if err != nil {
					t.Fatalf("want ok, got %v", err)
				}
				return
			}
			if err == nil || !strings.Contains(err.Error(), c.wantErr) {
				t.Fatalf("want error containing %q, got %v", c.wantErr, err)
			}
		})
	}
}

func baseUD() *UserDetector {
	return &UserDetector{ID: "user/x", Name: "X", Ports: []int{80}}
}

func TestValidateDetectorCertOnlyIsValid(t *testing.T) {
	d := baseUD()
	d.CertNames = []string{"pihole.local"}
	if err := ValidateUserDetector(d); err != nil {
		t.Fatal(err)
	}
}

func TestValidateDetectorPatternOnlyIsValid(t *testing.T) {
	d := baseUD()
	d.BodyPatterns = []string{"pi-?hole"}
	if err := ValidateUserDetector(d); err != nil {
		t.Fatal(err)
	}
}

func TestValidateDetectorNoSignatureMessage(t *testing.T) {
	err := ValidateUserDetector(baseUD())
	if err == nil || !strings.Contains(err.Error(), "pattern / certificate name") {
		t.Fatalf("got %v", err)
	}
}

func TestValidateDetectorRefusesBadHeaderPattern(t *testing.T) {
	d := baseUD()
	d.HeaderPatterns = []string{"server"}
	if err := ValidateUserDetector(d); err == nil {
		t.Fatal("bare key must be refused")
	}
	d.HeaderPatterns = []string{"server: ^FTL"}
	if err := ValidateUserDetector(d); err != nil {
		t.Fatal(err)
	}
	d.HeaderPatterns = []string{"server: ^F"}
	if err := ValidateUserDetector(d); err == nil {
		t.Fatal("short header regexp must be refused")
	}
}

func TestValidateDetectorRefusesShortCertName(t *testing.T) {
	d := baseUD()
	d.CertNames = []string{"ab"}
	err := ValidateUserDetector(d)
	if err == nil || !strings.Contains(err.Error(), "too short") {
		t.Fatalf("got %v", err)
	}
}

func TestValidateDetectorRefusesBadCertPattern(t *testing.T) {
	d := baseUD()
	d.CertPatterns = []string{".*"}
	if err := ValidateUserDetector(d); err == nil {
		t.Fatal("want refusal")
	}
}

func TestValidateDetectorTooManyPatterns(t *testing.T) {
	lists := map[string]func(d *UserDetector, v []string){
		"body":   func(d *UserDetector, v []string) { d.BodyPatterns = v },
		"title":  func(d *UserDetector, v []string) { d.TitlePatterns = v },
		"header": func(d *UserDetector, v []string) { d.HeaderPatterns = v },
		"names":  func(d *UserDetector, v []string) { d.CertNames = v },
		"certre": func(d *UserDetector, v []string) { d.CertPatterns = v },
	}
	for name, set := range lists {
		mk := func(n int) []string {
			var v []string
			for i := 0; i < n; i++ {
				e := "abcd"
				if name == "header" {
					e = "server: abcd"
				}
				v = append(v, e)
			}
			return v
		}
		d := baseUD()
		set(d, mk(20))
		if err := ValidateUserDetector(d); err != nil {
			t.Fatalf("%s: 20 should pass: %v", name, err)
		}
		set(d, mk(21))
		err := ValidateUserDetector(d)
		if err == nil || !strings.Contains(err.Error(), "too many") {
			t.Fatalf("%s: 21 got %v", name, err)
		}
	}
}

func TestToDetectorCompilesPatternsAndReportsBadOnes(t *testing.T) {
	d := baseUD()
	d.BodyPatterns = []string{"pi-?hole"}
	det, err := d.ToDetector()
	if err != nil || det == nil {
		t.Fatalf("got %v %v", det, err)
	}
	d.BodyPatterns = []string{"("}
	if _, err := d.ToDetector(); err == nil {
		t.Fatal("bad stored pattern must be reported")
	}
}

func TestValidationFailuresAreTypedStorageFailuresAreNot(t *testing.T) {
	long := baseUD()
	long.Name = strings.Repeat("n", 201)
	long.BodyContains = []string{"signature"}
	emptyKey := baseUD()
	emptyKey.HeaderKeys = []string{""}
	pat := baseUD()
	pat.BodyPatterns = []string{"("}
	for name, d := range map[string]*UserDetector{"name too long": long, "empty header key": emptyKey, "bad pattern": pat} {
		err := ValidateUserDetector(d)
		var ve *ValidationError
		if !errors.As(err, &ve) {
			t.Errorf("%s: %v is not a *ValidationError", name, err)
		}
	}
	if err := ValidatePattern("("); err == nil {
		t.Error("ValidatePattern accepted (")
	} else if !errors.As(err, new(*ValidationError)) {
		t.Errorf("ValidatePattern error not typed: %v", err)
	}
	if errors.As(sql.ErrConnDone, new(*ValidationError)) {
		t.Error("storage error classified as validation")
	}
}
