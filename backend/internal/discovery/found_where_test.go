package discovery

import (
	"context"
	"strings"
	"testing"

	"github.com/weaversgrainthorpe/HOPS/internal/scanfacts"
)

// Task 9.11, A11-03: an app that sits at a port's own address or in a folder of it is offered at the page it was found
// on, so its tile never opens a page that isn't there. The pages are made up; only the rule is tested.
func TestAnAppIsOfferedWhereItWasFound(t *testing.T) {
	other := fxResp{body: html("Start page", "nothing here")}
	page := func(name string) fxResp { return fxResp{body: html(name, "")} }
	apps := []struct {
		id, name, folder string
		port             int
	}{
		{"core/pgadmin", "pgAdmin 4", "/pgadmin4/", 5050},
		{"core/phpmyadmin", "phpMyAdmin", "/phpmyadmin/", 8080},
		{"core/adminer", "Adminer", "/adminer/", 8080},
		{"core/guacamole", "Apache Guacamole", "/guacamole/", 8080},
		{"core/viewpower", "ViewPower", "/ViewPower/", 15178},
	}
	for _, a := range apps {
		mark := page(a.name)
		links := fxResp{body: html("Start page", `<a href="`+a.folder+`">`+a.name+`</a>`)}
		if a.id == "core/viewpower" {
			mark = fxResp{body: html("x", `<img src="/ViewPower/images/waiting.gif">`)}
		}
		for _, c := range []struct {
			what string
			f    fixture
			want string
		}{
			{"at its own address", fixture{root: mark}, "/"},
			{"where its own address leads", fixture{root: fxResp{status: 302, headers: map[string]string{"Location": "/start"}},
				paths: map[string]fxResp{"/start": mark}}, "/"},
			{"in its folder", fixture{root: other, paths: map[string]fxResp{a.folder: mark}}, a.folder},
			// A start page that names it is not its page (Task 9.10, R11-2).
			{"in its folder, linked to from a start page", fixture{root: links, paths: map[string]fxResp{a.folder: mark}}, a.folder},
		} {
			c.f.port = a.port
			_, hits := firing(t, c.f)
			hit, ok := hits[a.id]
			if want := constructURL("http", fxHost, a.port); !ok || strings.TrimPrefix(hit.SuggestedURL, want) != c.want {
				t.Errorf("%s found %s: %q (found %v), want …%s", a.name, c.what, hit.SuggestedURL, ok, c.want)
			}
		}
	}
	// Found on a page of its own beside the folder: that page.
	_, hits := firing(t, fixture{port: 8080, root: other, paths: map[string]fxResp{"/adminer.php": page("Adminer")}})
	if got := hits["core/adminer"].SuggestedURL; !strings.HasSuffix(got, ":8080/adminer.php") {
		t.Errorf("adminer.php: %q", got)
	}
	// Found inside its folder: the folder.
	_, hits = firing(t, fixture{port: 5050, root: other, paths: map[string]fxResp{"/pgadmin4/login": page("pgAdmin 4")}})
	if got := hits["core/pgadmin"].SuggestedURL; !strings.HasSuffix(got, ":5050/pgadmin4/") {
		t.Errorf("/pgadmin4/login: %q", got)
	}
}

// Your changed copy of such a built-in does the same while its Page to open is the built-in's; a page you typed is the
// one its tiles open.
func TestAChangedCopyIsOfferedWhereItWasFound(t *testing.T) {
	for _, c := range []struct{ urlPath, want string }{{"/pgadmin4/", "/"}, {"/mine/", "/mine/"}} {
		det, err := compileDetector(scanfacts.Detector{BuiltinKey: "core/pgadmin", Name: "My pgAdmin", URLPath: c.urlPath, Confidence: "high",
			Ports: []int{5050}, Rules: map[string][]string{scanfacts.RuleTitleContains: {"pgAdmin"}}})
		if err != nil {
			t.Fatal(err)
		}
		hits := det.Run(context.Background(), probeFor(fixture{port: 5050, root: fxResp{body: html("pgAdmin 4", "")}}))
		if len(hits) != 1 || !strings.HasSuffix(hits[0].SuggestedURL, ":5050"+c.want) {
			t.Errorf("Page to open %s: %+v, want …%s", c.urlPath, hits, c.want)
		}
	}
}
