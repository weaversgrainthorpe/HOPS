//go:build !windows && !darwin

package hopsfind

// askMacProcess is only asked on a Mac (datafind_darwin.go): Default reads /proc on Linux.
func askMacProcess(int) (MacProcess, bool) { return MacProcess{}, false }

// askMacArguments is only asked on a Mac too.
func askMacArguments(int) ([]byte, error) { return nil, nil }
