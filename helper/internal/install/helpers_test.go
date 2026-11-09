package install

import (
	"net"
	"strconv"
	"strings"
)

type nettcp = net.TCPAddr

func itoa(i int) string            { return strconv.Itoa(i) }
func strconvQuote(s string) string { return strconv.Quote(s) }

func contains(s, sub string) bool { return strings.Contains(s, sub) }
