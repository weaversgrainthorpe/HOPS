package install

import (
	"net"
	"strconv"
)

type nettcp = net.TCPAddr

func itoa(i int) string            { return strconv.Itoa(i) }
func strconvQuote(s string) string { return strconv.Quote(s) }
