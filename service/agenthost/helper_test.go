package agenthost

import (
	"context"
	"os"
	"os/exec"
	"strconv"
	"time"
)

// The test binary is also a program of its own: started with helperRoleEnv it does not run the tests
// but plays a role, so that a test can start a program whose first instruction is a child of its own.
const (
	helperRoleEnv    = "STUARTY_AGENTHOST_TEST_ROLE"
	helperPidfileEnv = "STUARTY_AGENTHOST_TEST_PIDFILE"
	roleFirstChild   = "first-child"
	roleSleep        = "sleep"
)

func helperMain(role string) int {
	switch role {
	case roleFirstChild:
		// The very first thing it does: start a child that sleeps, and say who it is.
		exe, err := os.Executable()
		if err != nil {
			return 2
		}

		c := exec.CommandContext(context.Background(), exe)
		c.Env = []string{helperRoleEnv + "=" + roleSleep}

		if err := c.Start(); err != nil {
			return 3
		}

		if path := os.Getenv(helperPidfileEnv); path != "" {
			tmp := path + ".tmp"
			if os.WriteFile(tmp, []byte(strconv.Itoa(c.Process.Pid)), 0o600) != nil || os.Rename(tmp, path) != nil {
				return 4
			}
		}

		<-time.After(10 * time.Minute)
	case roleSleep:
		<-time.After(10 * time.Minute)
	}

	return 0
}
