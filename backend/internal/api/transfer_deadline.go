package api

import (
	"errors"
	"log/slog"
	"net/http"
	"time"
)

// Big transfers (backup uploads and downloads, imports, exports, pictures)
// must not be cut off by the server's whole-request timeouts ("Longest time
// to receive an upload" / "Longest time to send a download" in Settings ›
// Global settings › Advanced): a 500 MB backup over Wi-Fi to a Pi Zero takes
// minutes. Those routes get their own deadline, sized to the file, through
// http.ResponseController; every other request keeps the global timeouts.

// minTransferBytesPerSec is the slowest link a big transfer is given time
// for: 64 KB/s, so a 500 MB backup gets a little over two hours.
const minTransferBytesPerSec = 64 << 10

// transferGrace is added to every transfer's time, for the work around it
// (checking an uploaded backup, building a download).
const transferGrace = 2 * time.Minute

// transferTime is how long a transfer of n bytes is given.
func transferTime(n int64) time.Duration {
	if n < 0 {
		n = 0
	}
	return transferGrace + time.Duration(n/minTransferBytesPerSec)*time.Second
}

// allowLongTransfer gives this request time to receive and send n bytes,
// in place of the server's global read and write timeouts. A writer that
// can't take a deadline (a test recorder) is fine; any other failure is
// logged, and the global timeouts then still apply.
func allowLongTransfer(w http.ResponseWriter, n int64) {
	rc := http.NewResponseController(w)
	until := time.Now().Add(transferTime(n))
	for what, set := range map[string]func(time.Time) error{"read": rc.SetReadDeadline, "write": rc.SetWriteDeadline} {
		if err := set(until); err != nil && !errors.Is(err, http.ErrNotSupported) {
			slog.Warn("could not give a big transfer more time; the server's own timeout still applies",
				"component", "api", "deadline", what, "error", err)
		}
	}
}
