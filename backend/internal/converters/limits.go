package converters

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io"

	"github.com/weaversgrainthorpe/HOPS/internal/configdoc"
	"github.com/weaversgrainthorpe/HOPS/internal/counted"

	"gopkg.in/yaml.v3"
)

// Imported documents are untrusted: before any import
// decodes a file into Go values, its shape is checked against these caps so a
// deeply nested file, one with millions of tiny values, or a YAML alias bomb
// ("billion laughs") is refused with a clear reason instead of exhausting a
// Pi Zero's memory or stack. The largest real export seen is depth 21 and a
// few thousand values, so both caps leave plenty of room.
const (
	MaxImportDepth = 64
	MaxImportNodes = 250_000
	// MaxImportAliasExtraBytes is how much a YAML file's aliases may add to its text once expanded
	// (review C3: a 5 MB string repeated by aliases; review M8: a cap of a fixed 64 MB still let a
	// 4 MB file cost 200 MB before it was refused). A file's text may come to its own size plus this
	// (expandedLimit): a file without aliases always passes, and aliases add only a little. Counted
	// while walking, never by expanding anything, and the same for every import that reads YAML
	// (Homer, Dashy and HOPS's own YAML export all pass CheckImportLimits before they are decoded).
	MaxImportAliasExtraBytes = 8 << 20
)

// The output caps (Task 144, review C1): what one imported dashboard may hold, counted BEFORE a
// converter copies anything (an app in many Heimdall tags is a tile in each tag's folder, so a small
// file could otherwise become millions of tiles). The same number HOPS allows one saved dashboard
// (configdoc.MaxDashboardNodes: tiles and folders), so anything under it is also importable; and a
// Heimdall app's tags, far beyond the handful Heimdall shows.
const (
	MaxImportPlacements = configdoc.MaxDashboardNodes
	MaxImportTagsPerApp = 100
)

// placementsProblem refuses a converted dashboard of more than MaxImportPlacements tiles and folders
// (header links and notes included), wrapping ErrImportTooLarge, or nil.
func placementsProblem(tiles, folders int) error {
	if tiles+folders > MaxImportPlacements {
		return tooBig(TooBigSize, "it would make more than %s tiles and folders on one dashboard (the limit for one dashboard)", counted.Text(MaxImportPlacements))
	}
	return nil
}

// ErrImportTooLarge is wrapped by every CheckImportLimits refusal.
// Its words are the reader's (review 3.6c list r15, R15-4: never "entries"; counts in the one number style), and true of
// a file refused for its depth as of one refused for its size (review 3.6c list r16, R16-1: never "too big" for a small,
// deeply nested file).
var ErrImportTooLarge = errors.New("the file is more than HOPS can import")

// TooBigKind is which of the import's limits a file is over, so the refusal can end with what to do about that limit
// (review 3.6c list r17, R17-1: splitting a file is no help for one nested too deep, or for a Heimdall app in too many
// tags). The api words the ending from it, in one place.
type TooBigKind int

const (
	// TooBigSize: too many settings and values, tiles and folders, or bytes (the one ending: split the file, or move a
	// whole setup with Settings › Backups).
	TooBigSize TooBigKind = iota
	// TooBigDepth: nested deeper than any dashboard file, or a YAML alias that refers to itself.
	TooBigDepth
	// TooBigAppTags: a Heimdall app in more tags than HOPS takes for one app (its export or its database).
	TooBigAppTags
	// TooBigHeimdallRows: Heimdall's database holds more apps and tags than HOPS reads.
	TooBigHeimdallRows
	// TooBigHeimdallTagLinks: the apps in Heimdall's database are in tags more times than HOPS reads.
	TooBigHeimdallTagLinks
)

// tooBigError is a refusal wrapping ErrImportTooLarge that says which limit it was.
type tooBigError struct {
	kind TooBigKind
	err  error
}

func (e *tooBigError) Error() string { return e.err.Error() }
func (e *tooBigError) Unwrap() error { return e.err }

// tooBig is the refusal of a file over the limit kind, its words ErrImportTooLarge's followed by why.
func tooBig(kind TooBigKind, format string, args ...any) error {
	return &tooBigError{kind: kind, err: fmt.Errorf("%w: "+format, append([]any{ErrImportTooLarge}, args...)...)}
}

// TooBigKindOf is which limit err (wrapping ErrImportTooLarge) is about; TooBigSize when it doesn't say.
func TooBigKindOf(err error) TooBigKind {
	var tb *tooBigError
	if errors.As(err, &tb) {
		return tb.kind
	}
	return TooBigSize
}

// CheckImportLimits refuses a document deeper than MaxImportDepth or with
// more than MaxImportNodes values. JSON is scanned token by token (nothing is
// built); YAML is parsed to its node tree and walked with every alias
// expanded, so an alias bomb counts as the document it would expand to.
// A file that is neither valid JSON nor YAML passes: the import's own parse
// reports that. A SQLite file passes too (MaxHeimdallRows caps its read).
func CheckImportLimits(data []byte) error {
	_, err := ReadImport(data)
	return err
}

// ImportFile is an import file read once (review 3.6c list r16, R16-5): its caps checked, and its YAML parsed a single
// time, so the format detection and the Homer and Dashy converters decode every view they need from that one tree. A
// 16 MB file read three or four times was most of an import's time on a Pi Zero.
type ImportFile struct {
	data    []byte
	sqlite  bool
	read    bool       // the YAML was parsed (doc and yamlErr hold what that found)
	doc     *yaml.Node // the first YAML document's tree; nil when the file has none
	yamlErr error      // why the file isn't YAML, when it isn't
}

// ReadImport checks data against the import's caps (CheckImportLimits' rules) and keeps what that read found: for a
// YAML file, the first document's tree. A file over a cap is refused with an error wrapping ErrImportTooLarge.
func ReadImport(data []byte) (*ImportFile, error) {
	data = bytes.TrimPrefix(data, []byte("\xef\xbb\xbf")) // the byte order mark some editors write: no reader after this meets it
	f := &ImportFile{data: data}
	// A SQLite file (Heimdall's database) is neither: its reader caps the rows it reads.
	if IsSQLite(data) {
		f.sqlite = true
		return f, nil
	}
	trimmed := bytes.TrimLeft(data, " \t\r\n")
	if len(trimmed) > 0 && (trimmed[0] == '{' || trimmed[0] == '[') {
		ok, err := checkJSONLimits(data)
		if err != nil {
			return nil, err
		}
		if ok {
			return f, nil // its YAML tree is parsed only if a converter asks for it
		}
		// Not valid JSON: it may still be YAML in flow style.
	}
	doc, parseErr, err := checkYAMLLimits(data)
	if err != nil {
		return nil, err
	}
	f.read, f.doc, f.yamlErr = true, doc, parseErr
	return f, nil
}

// yamlDoc is the file's first YAML document, parsed at most once.
func (f *ImportFile) yamlDoc() (*yaml.Node, error) {
	if !f.read {
		f.read = true
		var n yaml.Node
		if err := yaml.Unmarshal(f.data, &n); err != nil {
			f.yamlErr = err
		} else if n.Kind != 0 {
			f.doc = &n
		}
	}
	return f.doc, f.yamlErr
}

// decode fills v from the file's first YAML document, as yaml.Unmarshal(data, v) would: an error when the file isn't
// YAML, v left as it is when the file holds nothing.
func (f *ImportFile) decode(v any) error {
	doc, err := f.yamlDoc()
	if err != nil || doc == nil {
		return err
	}
	return doc.Decode(v)
}

// checkJSONLimits returns (true, nil) when data is a complete JSON value
// within the caps, (false, nil) when it isn't valid JSON, and an error when a
// cap is exceeded. It reads data where it is and makes nothing (pen test F3/C3,
// Task 5.A5b: a token reader copied the file into its own buffer and made each
// text a string, so one 45 MB text cost about four times the file): json.Valid
// checks it, then a count of the bytes that start each value and key.
func checkJSONLimits(data []byte) (bool, error) {
	if !json.Valid(data) {
		return false, nil
	}
	depth, nodes := 0, 0
	count := func() error {
		nodes++
		if nodes > MaxImportNodes {
			return tooBig(TooBigSize, "it holds more than %s settings and values", counted.Text(MaxImportNodes))
		}
		return nil
	}
	for i := 0; i < len(data); i++ {
		switch c := data[i]; {
		case c == '{' || c == '[':
			depth++
			if depth > MaxImportDepth {
				return false, tooBig(TooBigDepth, "it is nested more than %d levels deep", MaxImportDepth)
			}
			if err := count(); err != nil {
				return false, err
			}
		case c == '}' || c == ']':
			depth--
		case c == '"': // a key or a text: to its closing quote (valid JSON, so there is one)
			if err := count(); err != nil {
				return false, err
			}
			for i++; data[i] != '"'; i++ {
				if data[i] == '\\' {
					i++
				}
			}
		case c == '-' || c >= '0' && c <= '9' || c == 't' || c == 'f' || c == 'n': // a number, true, false or null
			if err := count(); err != nil {
				return false, err
			}
			for i+1 < len(data) && !isJSONStop(data[i+1]) {
				i++
			}
		}
	}
	return true, nil
}

// isJSONStop: c ends a number or a literal in valid JSON.
func isJSONStop(c byte) bool {
	switch c {
	case ',', ']', '}', ' ', '\t', '\n', '\r':
		return true
	}
	return false
}

// MaxYAMLStarts is the most places a YAML file may have where a value can start (yamlStarts), so its tree, built
// before its values can be counted (checkYAMLLimits), stays within what the value cap allows: a file has at most
// twice as many values as places, plus its document, so at most MaxImportNodes. A real dashboard file has a few
// thousand.
const MaxYAMLStarts = MaxImportNodes / 2

// yamlStarts counts the bytes before which a YAML value can start: line breaks, and the ',', ':', '-', '?', '[' and
// '{' that separate or open values (text included, as nothing is parsed: it only ever counts more than there are).
// Every value but a document and its first starts after one of them, and each starts at most two (a mapping and its
// first key start at the same place).
func yamlStarts(data []byte) int {
	n := 0
	for _, c := range data {
		switch c {
		case '\n', ',', ':', '-', '?', '[', '{':
			n++
		}
	}
	return n
}

// expandedLimit is the most text a YAML file of size bytes may come to once its aliases are
// expanded.
func expandedLimit(size int) int { return size + MaxImportAliasExtraBytes }

type yamlWalker struct{ nodes, bytes, maxBytes int }

func (w *yamlWalker) walk(n *yaml.Node, depth int) error {
	if n == nil {
		return nil
	}
	if depth > MaxImportDepth {
		return tooBig(TooBigDepth, "it is nested more than %d levels deep, or one of its repeated parts (YAML aliases) refers to itself", MaxImportDepth)
	}
	w.nodes++
	if w.nodes > MaxImportNodes {
		return tooBig(TooBigSize, "it holds more than %s settings and values once its repeated parts (YAML aliases) are written out", counted.Text(MaxImportNodes))
	}
	// The text, counted each time an alias repeats it.
	w.bytes += len(n.Value)
	if w.bytes > w.maxBytes {
		return tooBig(TooBigSize, "its text comes to more than %d MB once its repeated parts (YAML aliases) are written out (%d MB more than the file itself)", w.maxBytes>>20, MaxImportAliasExtraBytes>>20)
	}
	if n.Kind == yaml.AliasNode {
		// Counted as what it expands to: this is what stops an alias bomb.
		return w.walk(n.Alias, depth+1)
	}
	next := depth
	if n.Kind == yaml.MappingNode || n.Kind == yaml.SequenceNode {
		next = depth + 1
	}
	for _, c := range n.Content {
		if err := w.walk(c, next); err != nil {
			return err
		}
	}
	return nil
}

// checkYAMLLimits walks every document of data against the caps (err, wrapping ErrImportTooLarge) and returns the first
// document's tree, nil when there is none. parseErr is why the first document isn't YAML: left for the import's parse
// to report, as a later document's parse error is left (yaml.Unmarshal reads only the first).
func checkYAMLLimits(data []byte) (first *yaml.Node, parseErr, err error) {
	// The parser builds a document's whole tree, about 190 bytes for each value, before it can be walked (pen test
	// F3: a 5 MB list of 2.6 million values took 450 MB), so the values are first counted from above, for nothing.
	if yamlStarts(data) > MaxYAMLStarts {
		return nil, nil, tooBig(TooBigSize, "it is too long: it has more than %s lines and values, more than any dashboard file has",
			counted.Text(MaxYAMLStarts))
	}
	dec := yaml.NewDecoder(bytes.NewReader(data))
	w := &yamlWalker{maxBytes: expandedLimit(len(data))}
	for docs := 0; ; docs++ {
		var n yaml.Node
		if derr := dec.Decode(&n); derr != nil {
			if derr == io.EOF {
				return first, nil, nil
			}
			// yaml.v3's own depth limit is a refusal too; any other parse
			// error is left for the import's parse to report.
			if bytes.Contains([]byte(derr.Error()), []byte("exceeded max depth")) {
				return nil, nil, tooBig(TooBigDepth, "it is nested more than %d levels deep", MaxImportDepth)
			}
			if docs == 0 {
				parseErr = derr
			}
			return first, parseErr, nil
		}
		if werr := w.walk(&n, 0); werr != nil {
			return nil, nil, werr
		}
		if docs == 0 {
			first = &n
		}
	}
}
