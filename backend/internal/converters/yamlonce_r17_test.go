package converters

import (
	"fmt"
	"strings"
	"testing"

	"gopkg.in/yaml.v3"
)

// Review 3.6c list r16, R16-5 (a flaky test's real cause, and what the admin waits for on a Pi Zero): an import reads
// the YAML of a Homer or Dashy file once, and every view of it (the limits check, the converter's typed view, its plain
// maps, the format detection) comes from that one read. Measured by allocations, which don't depend on the machine's
// load: a second read of the file costs as much again as the first, so converting with more than one read is over
// the limit below.

// yamlOnceFile is a Homer (or, with dashy, a Dashy) file of n tiles.
func yamlOnceFile(n int, dashy bool) []byte {
	var b strings.Builder
	if dashy {
		b.WriteString("pageInfo: {title: t}\nsections:\n  - name: G\n    items:\n")
	} else {
		b.WriteString("title: t\nservices:\n  - name: G\n    items:\n")
	}
	for i := 0; i < n; i++ {
		if dashy {
			fmt.Fprintf(&b, "      - title: tile%d\n        url: https://a.example/%d\n        description: tile number %d\n", i, i, i)
		} else {
			fmt.Fprintf(&b, "      - name: tile%d\n        url: https://a.example/%d\n        subtitle: tile number %d\n", i, i, i)
		}
	}
	return []byte(b.String())
}

// oneRead is what a single read of data costs: its YAML parsed to a tree once.
func oneRead(t *testing.T, data []byte) float64 {
	t.Helper()
	return testing.AllocsPerRun(2, func() {
		var n yaml.Node
		if err := yaml.Unmarshal(data, &n); err != nil {
			t.Fatal(err)
		}
	})
}

// readAndDecode is the least a conversion can do: one read, then each view decoded from its tree.
func readAndDecode(t *testing.T, data []byte, views ...func() any) float64 {
	t.Helper()
	return testing.AllocsPerRun(2, func() {
		var n yaml.Node
		if err := yaml.Unmarshal(data, &n); err != nil {
			t.Fatal(err)
		}
		for _, v := range views {
			if err := n.Decode(v()); err != nil {
				t.Fatal(err)
			}
		}
	})
}

func TestConvertersReadTheYAMLOnce(t *testing.T) {
	plain := func() any { return &map[string]any{} }
	for _, c := range []struct {
		name  string
		dashy bool
		conv  func([]byte) ([]byte, []Note, error)
		typed func() any
	}{
		{"Homer", false, ConvertFromHomer, func() any { return &HomerConfig{} }},
		{"Dashy", true, ConvertFromDashy, func() any { return &DashyConfig{} }},
	} {
		data := yamlOnceFile(2000, c.dashy)
		read := oneRead(t, data)
		least := readAndDecode(t, data, c.typed, plain)
		got := testing.AllocsPerRun(2, func() {
			if _, _, err := c.conv(data); err != nil {
				t.Fatal(err)
			}
		})
		// Building the tiles costs far less than reading the file again would.
		t.Logf("%s: one read of the file %.0f allocations; one read and both views %.0f; the whole conversion %.0f (%.2f reads over the least)",
			c.name, read, least, got, (got-least)/read)
		if got > least+read/2 {
			t.Errorf("%s: converting took %.0f allocations, %.0f over one read and both views (%.0f), more than half a read of the file (%.0f): the YAML is read more than once",
				c.name, got, got-least, least, read)
		}
	}
}

func TestDetectFormatReadsTheYAMLOnce(t *testing.T) {
	data := yamlOnceFile(2000, false)
	read := oneRead(t, data)
	least := readAndDecode(t, data, func() any { return &map[string]any{} })
	got := testing.AllocsPerRun(2, func() {
		if f, err := DetectFormat(data); err != nil || f != "homer" {
			t.Fatalf("got %q %v", f, err)
		}
	})
	t.Logf("detect: one read %.0f allocations; one read and its plain view %.0f; detection %.0f (%.2f reads over the least)", read, least, got, (got-least)/read)
	if got > least+read/2 {
		t.Errorf("detecting the format took %.0f allocations, %.0f over one read and its plain view (%.0f), more than half a read of the file (%.0f)", got, got-least, least, read)
	}
}

// The import's own path (ReadImport, then Format, then the converter) reads the file once too.
func TestImportPathReadsTheYAMLOnce(t *testing.T) {
	data := yamlOnceFile(2000, false)
	read := oneRead(t, data)
	least := readAndDecode(t, data, func() any { return &map[string]any{} }, func() any { return &HomerConfig{} }, func() any { return &map[string]any{} })
	got := testing.AllocsPerRun(2, func() {
		f, err := ReadImport(data)
		if err != nil {
			t.Fatal(err)
		}
		if format, err := f.Format(); err != nil || format != "homer" {
			t.Fatalf("got %q %v", format, err)
		}
		if _, _, err := f.Homer(); err != nil {
			t.Fatal(err)
		}
	})
	t.Logf("import path: one read %.0f allocations; one read and its three views %.0f; the path %.0f (%.2f reads over the least)", read, least, got, (got-least)/read)
	if got > least+read/2 {
		t.Errorf("the import path took %.0f allocations, %.0f over one read and its three views (%.0f), more than half a read of the file (%.0f)", got, got-least, least, read)
	}
}
