//go:build windows

package runner

import (
	"unicode/utf16"

	"golang.org/x/sys/windows"
)

// oemCodePage is Windows' CP_OEMCP: the character set its consoles start
// with (850 in the UK), which a script's hidden console has.
const oemCodePage = 1

// consoleText reads s, text in the console's character set.
func consoleText(s string) (string, error) {
	if s == "" {
		return "", nil
	}
	b := []byte(s)
	n, err := windows.MultiByteToWideChar(oemCodePage, 0, &b[0], int32(len(b)), nil, 0)
	if err != nil {
		return "", err
	}
	u := make([]uint16, n)
	if _, err := windows.MultiByteToWideChar(oemCodePage, 0, &b[0], int32(len(b)), &u[0], n); err != nil {
		return "", err
	}
	return string(utf16.Decode(u)), nil
}
