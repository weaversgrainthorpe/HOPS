package main

import "github.com/weaversgrainthorpe/HOPS/internal/hopsfind"

// textf is hopsfind.Textf: every word from outside HOPS is shown as text.
func textf(format string, a ...any) string { return hopsfind.Textf(format, a...) }
