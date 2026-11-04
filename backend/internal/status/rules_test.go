package status

import (
	"testing"

	"github.com/weaversgrainthorpe/HOPS/internal/configdoc"
)

func TestJudgeRules(t *testing.T) {
	list, err := configdoc.ParseUpCodes("200-299, 404")
	if err != nil {
		t.Fatal(err)
	}
	cases := []struct {
		name   string
		list   []configdoc.CodeRange
		code   int
		status string
		detail string
	}{
		{"nil 200", nil, 200, "up", ""},
		{"nil 401", nil, 401, "up", "HTTP 401 (asks for login)"},
		{"nil 404", nil, 404, "error", "HTTP 404"},
		{"nil 503", nil, 503, "down", "HTTP 503"},
		{"list 404", list, 404, "up", ""},
		{"list 401", list, 401, "error", "unexpected answer 401"},
		{"list 301", list, 301, "down", "unexpected answer 301"},
		{"list 503", list, 503, "down", "unexpected answer 503"},
		{"list 204", list, 204, "up", ""},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			s, d := judgeRules(c.code, c.list)
			if s != c.status || d != c.detail {
				t.Errorf("got %q/%q, want %q/%q", s, d, c.status, c.detail)
			}
		})
	}
}

func TestContainsFold(t *testing.T) {
	if !containsFold([]byte("<h1>Welcome</H1>"), "welcome") {
		t.Error("case-insensitive match failed")
	}
	if !containsFold([]byte("\xff\xfeOK"), "ok") {
		t.Error("invalid bytes should be ignored")
	}
	if containsFold([]byte("nothing"), "welcome") {
		t.Error("false positive")
	}
}
