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
		return fmt.Errorf("%w: it would make more than %s tiles and folders on one dashboard (the limit for one dashboard)", ErrImportTooLarge, counted.Text(MaxImportPlacements))
	}
	return nil
}

// ErrImportTooLarge is wrapped by every CheckImportLimits refusal.
// Its words are the reader's (review 3.6c list r15, R15-4: never "entries"; counts in the one number style).
var ErrImportTooLarge = errors.New("the file is too big for HOPS to import")

// CheckImportLimits refuses a document deeper than MaxImportDepth or with
// more than MaxImportNodes values. JSON is scanned token by token (nothing is
// built); YAML is parsed to its node tree and walked with every alias
// expanded, so an alias bomb counts as the document it would expand to.
// A file that is neither valid JSON nor YAML passes: the import's own parse
// reports that. A SQLite file passes too (MaxHeimdallRows caps its read).
func CheckImportLimits(data []byte) error {
	// A SQLite file (Heimdall's database) is neither: its reader caps the rows it reads.
	if IsSQLite(data) {
		return nil
	}
	trimmed := bytes.TrimLeft(bytes.TrimPrefix(data, []byte("\xef\xbb\xbf")), " \t\r\n")
	if len(trimmed) > 0 && (trimmed[0] == '{' || trimmed[0] == '[') {
		ok, err := checkJSONLimits(data)
		if err != nil || ok {
			return err
		}
		// Not valid JSON: it may still be YAML in flow style.
	}
	return checkYAMLLimits(data)
}

// checkJSONLimits returns (true, nil) when data is a complete JSON value
// within the caps, (false, nil) when it isn't valid JSON, and an error when a
// cap is exceeded.
func checkJSONLimits(data []byte) (bool, error) {
	dec := json.NewDecoder(bytes.NewReader(data))
	depth, nodes := 0, 0
	for {
		tok, err := dec.Token()
		if err == io.EOF {
			return true, nil
		}
		if err != nil {
			return false, nil
		}
		if d, ok := tok.(json.Delim); ok {
			if d == '{' || d == '[' {
				depth++
				nodes++
				if depth > MaxImportDepth {
					return false, fmt.Errorf("%w: it is nested more than %d levels deep", ErrImportTooLarge, MaxImportDepth)
				}
			} else {
				depth--
			}
			continue
		}
		nodes++
		if nodes > MaxImportNodes {
			return false, fmt.Errorf("%w: it holds more than %s settings and values", ErrImportTooLarge, counted.Text(MaxImportNodes))
		}
	}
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
		return fmt.Errorf("%w: it is nested more than %d levels deep (or an alias refers to itself)", ErrImportTooLarge, MaxImportDepth)
	}
	w.nodes++
	if w.nodes > MaxImportNodes {
		return fmt.Errorf("%w: it holds more than %s settings and values once its repeated parts (YAML aliases) are written out", ErrImportTooLarge, counted.Text(MaxImportNodes))
	}
	// The text, counted each time an alias repeats it.
	w.bytes += len(n.Value)
	if w.bytes > w.maxBytes {
		return fmt.Errorf("%w: its text comes to more than %d MB once its aliases are expanded (%d MB more than the file itself)", ErrImportTooLarge, w.maxBytes>>20, MaxImportAliasExtraBytes>>20)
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

func checkYAMLLimits(data []byte) error {
	dec := yaml.NewDecoder(bytes.NewReader(data))
	w := &yamlWalker{maxBytes: expandedLimit(len(data))}
	for {
		var n yaml.Node
		if err := dec.Decode(&n); err != nil {
			if err == io.EOF {
				return nil
			}
			// yaml.v3's own depth limit is a refusal too; any other parse
			// error is left for the import's parse to report.
			if bytes.Contains([]byte(err.Error()), []byte("exceeded max depth")) {
				return fmt.Errorf("%w: it is nested more than %d levels deep", ErrImportTooLarge, MaxImportDepth)
			}
			return nil
		}
		if err := w.walk(&n, 0); err != nil {
			return err
		}
	}
}
