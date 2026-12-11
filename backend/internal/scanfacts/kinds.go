package scanfacts

// Kinds the engine writes and the store's lists hold (store/discovery_lists.go uses these, never a copy).

// Where a scan's addresses came from (NewScan.Source).
const (
	SourceNetwork = "network"
	SourceFile    = "file"
)

// Why a scan failed (ScanEnd.Failure; store.ScanFailures), each worded when shown (store's scanFailureWords).
const (
	FailInvalidTargets = "invalid-targets" // its addresses aren't ones HOPS can scan
	FailShutdown       = "shutdown"        // HOPS shut down while it ran
	FailTimeLimit      = "time-limit"      // it reached Settings › Discovery's time limit (ScanEnd.TimeLimitMinutes)
	FailRestarted      = "restarted"       // HOPS restarted while it ran
	FailStopped        = "stopped"         // HOPS stopped working on it (no worker left)
)
