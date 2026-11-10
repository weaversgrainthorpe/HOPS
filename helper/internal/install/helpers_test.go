package install

import (
	"runtime"
	"strings"
)

func contains(s, sub string) bool { return strings.Contains(s, sub) }

// unixModes is whether files here keep Unix permissions: Windows files
// don't, so a test run there skips its permission checks.
var unixModes = runtime.GOOS != "windows"
