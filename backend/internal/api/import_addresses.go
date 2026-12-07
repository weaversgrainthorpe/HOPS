package api

import (
	"errors"
	"fmt"
	"log/slog"
	"reflect"
	"strconv"
	"strings"

	"github.com/weaversgrainthorpe/HOPS/internal/configdoc"
	"github.com/weaversgrainthorpe/HOPS/internal/converters"
	"github.com/weaversgrainthorpe/HOPS/internal/counted"
	"github.com/weaversgrainthorpe/HOPS/internal/plainerr"
)

// Task 151: one tile whose address HOPS can't open never refuses the whole file. Homer, Dashy and
// Heimdall's converters leave such an item out themselves (converters.TileAddressProblem); a HOPS
// file (an export, or a HOPS 2 config) is checked here, by the same rule the save checks use
// (configdoc.ValidTileURL), before those checks run. A tile with no address at all is a HOPS tile
// that opens nothing, as a save allows, so it is kept.

// addressLeftOut is one tile, or one tile's away address, left out of an import.
type addressLeftOut struct {
	dashboard, tile, why string
}

// badAddress is why a stored address can't be kept, or "" when it can (absent and blank are kept).
func badAddress(raw any, blankOK bool) string {
	if raw == nil {
		return ""
	}
	s, ok := raw.(string)
	if !ok {
		return "its address isn't text"
	}
	if strings.TrimSpace(s) == "" {
		if blankOK {
			return ""
		}
		return "it has no address"
	}
	if configdoc.ValidTileURL(s) {
		return ""
	}
	return converters.TileAddressProblem(s)
}

// awayProblem is why a stored away address can't be kept, or "" when it can. Unlike the main
// address, a present away address must not be blank (configdoc's checkAwayURLs).
func awayProblem(raw any) string {
	s, ok := raw.(string)
	switch {
	case !ok:
		return "its away address isn't text"
	case strings.TrimSpace(s) == "":
		return "its away address is blank"
	case configdoc.ValidTileURL(s):
		return ""
	}
	return strings.Replace(converters.TileAddressProblem(s), "its address", "its away address", 1)
}

// checkTile decides one tile: left out (its main address can't be opened), or kept with any away
// address HOPS can't open dropped. Both are listed.
func checkTile(dash string, n configdoc.Obj, tiles, away *[]addressLeftOut) (keep bool) {
	name, _ := n["name"].(string)
	if why := badAddress(n["url"], true); why != "" {
		*tiles = append(*tiles, addressLeftOut{dash, name, why})
		return false
	}
	if raw, has := n[configdoc.AwayURLKey]; has {
		if why := awayProblem(raw); why != "" {
			delete(n, configdoc.AwayURLKey)
			*away = append(*away, addressLeftOut{dash, name, why})
		}
	}
	return true
}

// leaveOutBadTilesV2 removes, from one HOPS 2 dashboard, each tile whose address HOPS can't open,
// and each away address it can't open (the tile itself is kept), and lists them; left is how many
// tiles remain.
func leaveOutBadTilesV2(d configdoc.Obj) (tiles, away []addressLeftOut, left int) {
	dash := dashboardLabel(d)
	tabs, _ := d["tabs"].([]any)
	for _, t := range tabs {
		tab, _ := t.(configdoc.Obj)
		groups, _ := tab["groups"].([]any)
		for _, g := range groups {
			group, _ := g.(configdoc.Obj)
			entries, ok := group["entries"].([]any)
			if !ok {
				continue
			}
			kept := entries[:0:0]
			for _, e := range entries {
				if entry, _ := e.(configdoc.Obj); entry != nil && !checkTile(dash, entry, &tiles, &away) {
					continue
				}
				kept = append(kept, e)
			}
			left += len(kept)
			if len(kept) != len(entries) {
				group["entries"] = kept
			}
		}
	}
	return tiles, away, left
}

// leaveOutBadTilesV3 removes, from one HOPS 3 dashboard, each tile whose address HOPS can't open,
// and each away address it can't open (the tile itself is kept), and lists them; left is how many
// tiles remain.
func leaveOutBadTilesV3(d configdoc.Obj) (tiles, away []addressLeftOut, left int) {
	dash := dashboardLabel(d)
	type removal struct {
		container configdoc.Obj
		node      configdoc.Obj
	}
	var gone []removal
	configdoc.Walk(configdoc.Obj{"dashboards": []any{d}}, func(_, tab configdoc.Obj, path []configdoc.Obj, n configdoc.Obj) bool {
		if n["kind"] != "tile" {
			return true
		}
		if checkTile(dash, n, &tiles, &away) {
			left++
			return true
		}
		container, _ := tab["root"].(configdoc.Obj)
		if len(path) > 0 {
			container, _ = path[len(path)-1]["content"].(configdoc.Obj)
		}
		gone = append(gone, removal{container, n})
		return true
	})
	for _, r := range gone {
		if r.container == nil {
			continue
		}
		children, _ := r.container["children"].([]any)
		kept := children[:0:0]
		for _, c := range children {
			if cm, _ := c.(configdoc.Obj); cm == nil || !sameObj(cm, r.node) {
				kept = append(kept, c)
			}
		}
		r.container["children"] = kept
	}
	return tiles, away, left
}

// noTileLeft is the refusal of a HOPS file's dashboard whose every tile was left out for its
// address (as a converted file in that state is refused: there is nothing to import from it), or
// "" when it has tiles left or none was left out.
func noTileLeft(dashboard string, tiles []addressLeftOut, left int) string {
	if left > 0 || len(tiles) == 0 {
		return ""
	}
	line := addressLines(tiles, nil, 1)[0]
	return fmt.Sprintf("Not imported: the dashboard %q has no tile with an address HOPS can open, so there is nothing to import from it. %s Nothing was imported.", dashboard, strings.TrimPrefix(line, "Not brought in: "))
}

// sameObj reports whether a and b are the same map (not equal contents: the very one).
func sameObj(a, b configdoc.Obj) bool {
	return reflect.ValueOf(a).Pointer() == reflect.ValueOf(b).Pointer()
}

// addressLines are the result's lines for the tiles and away addresses left out, or none. The
// dashboard is named only when the file has more than one.
func addressLines(tiles, away []addressLeftOut, dashboards int) []string {
	label := func(l addressLeftOut) string {
		// The name in double quotes, "Untitled" for none (review 3.6c list r13, R13-4).
		name := strconv.Quote(untitled(l.tile))
		if dashboards > 1 {
			name = fmt.Sprintf("%s (on %q)", name, l.dashboard)
		}
		return name + ": " + l.why
	}
	list := func(ls []addressLeftOut) string {
		const max = 8
		var parts []string
		for _, l := range ls[:min(len(ls), max)] {
			parts = append(parts, label(l))
		}
		s := strings.Join(parts, "; ")
		if len(ls) > max {
			s += "; and " + counted.Text(len(ls)-max) + " more"
		}
		return s
	}
	var out []string
	if len(tiles) > 0 {
		out = append(out, fmt.Sprintf("Not brought in: %s with an address HOPS can't open: %s. To add one, make a tile in edit mode and give it an address HOPS can open.", countTiles(len(tiles)), list(tiles)))
	}
	if len(away) > 0 {
		out = append(out, fmt.Sprintf("Not brought in: the away address of %s, because HOPS can't open it (each tile is brought in with its main address): %s. To set one, open the tile's dialog in edit mode and use Away address.", countTiles(len(away)), list(away)))
	}
	return out
}

func countTiles(n int) string { return counted.Words(n, "tile", "tiles") }

// importCheckProblem is why an import was refused by HOPS's own checks, in plain words, never with
// "configdoc" or "verification failed" in it. Problems the checks give in plain words are shown as
// they are. HOPS's own check's other problems (ids, keys, placements) never reach the screen (review 3.6c list r17,
// R17-2; R29, R4): for a HOPS file (ownFile) they are settings HOPS itself never writes, so the file was changed by
// hand or damaged, and where each one is goes to the log; for a converted file (Homer, Dashy, Heimdall) the ids are
// ones HOPS made up while converting and a failure there is HOPS's own fault, so the findings go to the log
// (Settings › Logs) only.
func importCheckProblem(dashboard string, err error, ownFile bool) string {
	var ve *configdoc.VerifyError
	isVE := errors.As(err, &ve)
	if isVE && ve.PlainWords() {
		return strings.Join(ve.Problems, "; ")
	}
	if ownFile {
		if isVE {
			slog.Warn("import refused: a dashboard in the file fails HOPS's own check", "component", "import", "dashboard", dashboard, "problems", strings.Join(ve.Problems, "; "))
			return "it has settings HOPS can't use, which HOPS itself never writes, so the file may have been changed by hand. Export the dashboard again from the HOPS it came from and import the new file. Where each problem is in the file is in Settings › Logs"
		}
		return strings.ReplaceAll(err.Error(), "configdoc: ", "")
	}
	slog.Warn("import refused by the checks", "component", "import", "dashboard", dashboard, "error", err)
	return "HOPS's own check of the converted dashboard found a problem HOPS can't put right. This is a fault in HOPS, not in your file: please report it in " + plainerr.ReportWhere + ". The details are in Settings › Logs"
}
