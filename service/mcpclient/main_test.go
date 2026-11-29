package mcpclient

import (
	"os"
	"testing"
)

// TestMain lets the test binary play the fake MCP server: a definition whose command is this binary and
// whose environment names a mode is served by fakeMain and never reaches the tests.
func TestMain(m *testing.M) {
	if fakeMain() {
		os.Exit(0)
	}

	os.Exit(m.Run())
}
