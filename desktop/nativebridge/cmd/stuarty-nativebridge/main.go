// Command stuarty-nativebridge runs the private Go helper for the native UI.
package main

import (
	"context"
	"fmt"
	"os"

	"github.com/AlexGalhardo/stuarty/desktop/nativebridge"
)

func main() {
	in, err := os.Stdin.Stat()
	if err != nil || in.Mode()&os.ModeNamedPipe == 0 {
		fmt.Fprintln(os.Stderr, "Stuarty native bridge expects an inherited input pipe.")
		os.Exit(1)
	}
	out, err := os.Stdout.Stat()
	if err != nil || out.Mode()&os.ModeNamedPipe == 0 {
		fmt.Fprintln(os.Stderr, "Stuarty native bridge expects an inherited output pipe.")
		os.Exit(1)
	}
	if err := nativebridge.Serve(context.Background(), os.Stdin, os.Stdout, os.Getenv); err != nil {
		fmt.Fprintln(os.Stderr, "Stuarty native bridge ended unexpectedly.")
		os.Exit(1)
	}
}
