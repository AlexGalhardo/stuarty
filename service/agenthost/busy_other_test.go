//go:build !windows

package agenthost

// isBusy reports whether the error says another program holds the file. Only Windows refuses a read
// for that reason.
func isBusy(error) bool { return false }
