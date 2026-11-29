package mcpclient

import (
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"sync"
	"time"

	coreconn "github.com/AlexGalhardo/stuarty/core/connection"
)

var errLineTooLong = errors.New("mcpclient: a line is longer than the limit")

// ResolveCommand turns the command a person typed into the absolute path of a regular file: a bare name
// is looked up once, with the search path of the operating system, and the absolute path found is what a
// definition stores and shows (SDD-014 section 14.4). A relative path with a separator is refused.
// The path returned is one that startStdio accepts.
func ResolveCommand(cmd string) (string, error) {
	path := cmd

	// The colon is for Windows, where C:server is a path relative to the current folder of that drive.
	if !strings.ContainsAny(cmd, `/\:`) {
		found, err := exec.LookPath(cmd)
		if err != nil {
			return "", fail(KindStart, "not_found")
		}

		path = found
	}

	if err := checkProgram(path); err != nil {
		return "", err
	}

	return path, nil
}

// checkProgram checks the file a definition names, as core/connection cannot: the path is absolute on
// this system (on Windows /tools/server is not, and is read from the current drive), the file is a
// regular one, and what it resolves to is no more a shell, a launcher or a script than its name is, so a
// link or a short name is no way around the rule. The name is checked before anything is opened, because
// opening a network path already connects.
func checkProgram(path string) error {
	if coreconn.CheckCommand(path) != nil || !filepath.IsAbs(path) {
		return fail(KindStart, "not_allowed")
	}

	target, err := filepath.EvalSymlinks(path)
	if err != nil {
		return fail(KindStart, "not_a_file")
	}

	if coreconn.CheckCommand(target) != nil {
		return fail(KindStart, "not_allowed")
	}

	info, err := os.Stat(target)
	if err != nil || !info.Mode().IsRegular() {
		return fail(KindStart, "not_a_file")
	}

	return nil
}

// tail keeps the last n bytes written to it: the standard error of a server, for the person and never
// parsed.
type tail struct {
	mu  sync.Mutex
	n   int
	buf []byte
}

func (t *tail) Write(p []byte) (int, error) {
	t.mu.Lock()
	defer t.mu.Unlock()

	t.buf = append(t.buf, p...)
	if len(t.buf) > t.n {
		t.buf = t.buf[len(t.buf)-t.n:]
	}

	return len(p), nil
}

// inbound is a line read from the server, or the error that ended the reading.
type inbound struct {
	msg message
	err error
}

// drain is how long the output of a server is still read after the server exited and its tree was killed.
// Only a process that left the tree on purpose can hold the pipe open for longer.
const drain = time.Second

type stdioTransport struct {
	cmd    *exec.Cmd
	stdin  io.WriteCloser
	stderr *tail
	killer treeKiller
	dir    string
	lim    Limits

	msgs chan inbound
	done chan struct{} // closed when the tree is dead and the output was read
	stop chan struct{} // closed by close

	mu   sync.Mutex // one request at a time
	once sync.Once
}

// startStdio starts the process of a definition under the policy of SDD-007 section 6.13 and returns the
// transport. The caller owns the process and must close it.
func startStdio(def coreconn.MCPServer, lim Limits) (*stdioTransport, error) {
	if ferr := def.Check(); ferr != nil || def.Transport != coreconn.TransportStdio {
		return nil, fail(KindStart, "definition")
	}

	if err := checkProgram(def.Command); err != nil {
		return nil, err
	}

	dir, err := os.MkdirTemp("", "stuarty-mcp-")
	if err != nil {
		return nil, fail(KindStart, "workdir")
	}

	program, args := def.Command, def.Args
	// No context: the lifetime of the process is the session's, and its end is the kill of the tree.
	cmd := exec.CommandContext(context.Background(), program, args...)
	cmd.Env = def.BuildEnv(os.LookupEnv)
	cmd.Dir = dir
	// A process that left the tree can hold the standard error open; Wait does not wait for it for ever.
	cmd.WaitDelay = drain
	stderr := &tail{n: lim.StderrTail}
	cmd.Stderr = stderr
	prepare(cmd)

	stdin, err := cmd.StdinPipe()
	if err != nil {
		_ = os.RemoveAll(dir)

		return nil, fail(KindStart, "pipe")
	}

	// The output has a pipe of its own and not StdoutPipe, which Wait closes: the process is waited for at
	// once, and an answer it wrote just before it exited is still read.
	stdout, stdoutEnd, err := os.Pipe()
	if err != nil {
		_ = stdin.Close()
		_ = os.RemoveAll(dir)

		return nil, fail(KindStart, "pipe")
	}

	cmd.Stdout = stdoutEnd
	err = cmd.Start()
	_ = stdoutEnd.Close()

	if err != nil {
		_ = stdout.Close()
		_ = os.RemoveAll(dir)

		return nil, fail(KindStart, "exec")
	}

	killer, err := attach(cmd)
	if err != nil {
		_ = cmd.Process.Kill()
		_ = cmd.Wait()
		_ = stdout.Close()
		_ = os.RemoveAll(dir)

		return nil, fail(KindStart, "tree")
	}

	t := &stdioTransport{
		cmd: cmd, stdin: stdin, stderr: stderr, killer: killer, dir: dir, lim: lim,
		msgs: make(chan inbound), done: make(chan struct{}), stop: make(chan struct{}),
	}

	readDone := make(chan struct{})

	go func() {
		defer close(readDone)

		t.read(stdout)
	}()

	go func() {
		defer close(t.done)

		_ = cmd.Wait()

		// The server left, or crashed: what it started goes with it, now and not when the session is closed.
		killer.Kill()
		killer.Close()

		select {
		case <-readDone:
		case <-time.After(drain):
		}

		_ = stdout.Close()

		<-readDone
	}()

	return t, nil
}

// readLine reads one line, longer than max bytes being an error.
func readLine(r *bufio.Reader, maxLen int) ([]byte, error) {
	var line []byte

	for {
		chunk, err := r.ReadSlice('\n')
		line = append(line, chunk...)

		if len(line) > maxLen+2 {
			return nil, errLineTooLong
		}

		switch {
		case err == nil:
			return bytes.TrimRight(line, "\r\n"), nil
		case errors.Is(err, bufio.ErrBufferFull):
			continue
		default:
			return nil, err
		}
	}
}

// read pumps the lines of the standard output into msgs until the process closes it. A line that is not
// a JSON message ends the reading: the server broke the protocol.
func (t *stdioTransport) read(r io.Reader) {
	br := bufio.NewReaderSize(r, 64<<10)

	send := func(in inbound) bool {
		select {
		case t.msgs <- in:
			return true
		case <-t.stop:
			return false
		}
	}

	for {
		line, err := readLine(br, t.lim.MaxLine)
		if err != nil {
			send(inbound{err: err})

			return
		}

		if len(bytes.TrimSpace(line)) == 0 {
			continue
		}

		m, err := parseMessage(line)
		if err != nil {
			send(inbound{err: fail(KindProtocol, "not_json")})

			return
		}

		if !send(inbound{msg: m}) {
			return
		}
	}
}

func (t *stdioTransport) write(ctx context.Context, line []byte) error {
	line = append(line, '\n')
	errc := make(chan error, 1)

	go func() {
		_, err := t.stdin.Write(line)
		errc <- err
	}()

	select {
	case err := <-errc:
		if err != nil {
			return fail(KindUnavailable, "write")
		}

		return nil
	case <-ctx.Done():
		return ended(ctx, "write")
	case <-t.done:
		return fail(KindUnavailable, "exited")
	}
}

func (t *stdioTransport) request(ctx context.Context, id int64, method string, params any) (json.RawMessage, error) {
	t.mu.Lock()
	defer t.mu.Unlock()

	line, err := requestLine(id, method, params)
	if err != nil {
		return nil, fail(KindProtocol, "encode")
	}

	if len(line) > t.lim.MaxLine {
		return nil, fail(KindTooLarge, "request")
	}

	if err := t.write(ctx, line); err != nil {
		return nil, err
	}

	noise := 0

	for {
		select {
		case in := <-t.msgs:
			if in.err != nil {
				return nil, readFailure(in.err)
			}

			switch m := in.msg; {
			case m.answers(id):
				return m.outcome()
			case m.isServerRequest():
				if err := t.write(ctx, replyTo(&m)); err != nil {
					return nil, err
				}
			}

			noise++
			if noise > t.lim.MaxNoise {
				return nil, fail(KindProtocol, "noise")
			}
		case <-ctx.Done():
			// Tell the server it was given up on, then leave: the session closes the process.
			if cancel, err := cancelLine(id, method); err == nil {
				short, stop := context.WithTimeout(context.WithoutCancel(ctx), 200*time.Millisecond)
				_ = t.write(short, cancel)

				stop()
			}

			return nil, ended(ctx, method)
		case <-t.done:
			return nil, fail(KindUnavailable, "exited")
		}
	}
}

// ended is the error of a request whose context is done: the cancel of the caller, or the time limit.
func ended(ctx context.Context, reason string) error {
	if errors.Is(ctx.Err(), context.Canceled) {
		return context.Canceled
	}

	return fail(KindTimeout, reason)
}

func readFailure(err error) error {
	if e, ok := errors.AsType[*Error](err); ok {
		return e
	}

	if errors.Is(err, errLineTooLong) {
		return fail(KindTooLarge, "line")
	}

	return fail(KindUnavailable, "exited")
}

func (t *stdioTransport) notify(ctx context.Context, method string, params any) error {
	t.mu.Lock()
	defer t.mu.Unlock()

	line, err := notificationLine(method, params)
	if err != nil {
		return fail(KindProtocol, "encode")
	}

	return t.write(ctx, line)
}

func (*stdioTransport) negotiated(string) {}

func (*stdioTransport) reset() {}

// close ends the process: the standard input is closed, the server has Grace to leave, then the whole
// tree is killed, the process is waited for and the working folder removed. It may run during a request,
// which then ends.
func (t *stdioTransport) close() {
	t.once.Do(func() {
		close(t.stop)

		_ = t.stdin.Close()

		select {
		case <-t.done:
		case <-time.After(t.lim.Grace):
		}

		// The tree of a server that left is dead already: done is closed after it was killed.
		t.killer.Kill()

		select {
		case <-t.done:
		case <-time.After(5 * time.Second):
		}

		// Windows keeps the working folder of a process for a moment after it was killed.
		for range 20 {
			if os.RemoveAll(t.dir) == nil {
				return
			}

			<-time.After(50 * time.Millisecond)
		}
	})
}

// stderrTail is what the process wrote to its standard error, for the person; never parsed.
func (t *stdioTransport) stderrTail() string {
	t.stderr.mu.Lock()
	defer t.stderr.mu.Unlock()

	return string(t.stderr.buf)
}
