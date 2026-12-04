//go:build !windows

package nativebridge

import (
	"context"
	"errors"
	"os/exec"
	"runtime"
	"strings"
)

func pickFilesOS(title, _ string, multi bool) ([]string, error) {
	ctx := context.Background()
	switch runtime.GOOS {
	case "darwin":
		script := `POSIX path of (choose file with prompt "` + strings.ReplaceAll(title, `"`, `'`) + `")`
		if multi {
			script = `set fs to choose file with prompt "` + strings.ReplaceAll(
				title,
				`"`,
				`'`,
			) + `" with multiple selections allowed
set out to ""
repeat with f in fs
	set out to out & POSIX path of f & linefeed
end repeat
return out`
		}
		out, err := exec.CommandContext(ctx, "osascript", "-e", script).Output()
		if err != nil {
			return []string{}, nil
		}
		return splitLines(string(out)), nil
	default:
		args := []string{"--file-selection", "--title", title}
		if multi {
			args = append(args, "--multiple", "--separator", "\n")
		}
		out, err := exec.CommandContext(ctx, "zenity", args...).Output()
		if err != nil {
			if errors.Is(err, exec.ErrNotFound) {
				return nil, err
			}
			return []string{}, nil
		}
		return splitLines(string(out)), nil
	}
}

func splitLines(raw string) []string {
	var out []string
	for line := range strings.SplitSeq(strings.TrimSpace(raw), "\n") {
		line = strings.TrimSpace(line)
		if line != "" {
			out = append(out, line)
		}
	}
	return out
}
