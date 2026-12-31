package api

import (
	"strings"
)

// importKinds names each format, THE one name for the kind of file: the Import dialog's preview says it, and the
// import's result leads with it (importFrom; review 3.6c list r9, R9-4). A bare {"dashboards": …} file is HOPS 2's
// export; a 3.0 or 3.1 export is the hops-export envelope, which has no top-level "dashboards"; an export of this
// HOPS ("format": "hops", store.Export) is named by the release that writes it, so the reader tells it from an older
// HOPS 3's (the file doesn't say its release: look at this name again when a release after 3.2.0 writes the same form).
var importKinds = map[string]string{
	"hops-own": "A HOPS 3.2.0 export", "hops-v3": "A HOPS 3.0.0, 3.0.1 or 3.1.0 export", "hops": "A HOPS 2 export",
	"homer": "A Homer file", "dashy": "A Dashy file",
	"heimdall": "A Heimdall export", "heimdall-sqlite": "A Heimdall database (app.sqlite)",
}

// importFrom is the import result's lead before what it did: "From a HOPS 3.2.0 export: ".
func importFrom(format string) string {
	kind := importKinds[format]
	if kind == "" {
		kind = "A file"
	}
	return "From " + strings.ToLower(kind[:1]) + kind[1:] + ": "
}
