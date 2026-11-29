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
	"sync"
	"time"

	coreconn "github.com/AlexGalhardo/stuarty/core/connection"
)

var errLineTooLong = errors.New("mcpclient: a line is longer than the limit")

// ResolveCommand turns the command a person typed into the absolute path of a regular file: a bare name
// is looked up once, with the search path of the operating system, and the absolute path found is what a
// definition stores and shows (SDD-014 section 14.4). A relative path with a separator is refused.
func ResolveCommand(cmd string) (string, error) {
	path := cmd

	if !containsSeparator(cmd) {
		found, err := exec.LookPath(cmd)
		if err != nil {
			return "", fail(KindStart, "not_found")
		}

		path = found
	}

	if !coreconn.AbsolutePath(path) && !filepath.IsAbs(path) {
		abs, err := filepath.Abs(path)
		if err != nil || containsSeparator(cmd) {
			return "", fail(KindStart, "not_absolute")
		}

		path = abs
	}

	info, err := os.Stat(path)
	if err != nil || !info.Mode().IsRegular() {
		return "", fail(KindStart, "not_a_file")
	}

	return path, nil
}

func containsSeparator(s string) bool {
	for _, r := range s {
		if r == '/' || r == '\\' {
			return true
		}
	}

	return false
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

type stdioTransport struct {
	cmd    *exec.Cmd
	stdin  io.WriteCloser
	killer treeKiller
	dir    string
	lim    Limits

	msgs chan inbound
	done chan struct{} // closed when the process has been waited for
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

	info, err := os.Stat(def.Command)
	if err != nil || !info.Mode().IsRegular() {
		return nil, fail(KindStart, "not_a_file")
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
	cmd.WaitDelay = time.Second
	cmd.Stderr = &tail{n: lim.StderrTail}
	prepare(cmd)

	stdin, err := cmd.StdinPipe()
	if err != nil {
		_ = os.RemoveAll(dir)

		return nil, fail(KindStart, "pipe")
	}

	stdout, err := cmd.StdoutPipe()
	if err != nil {
		_ = os.RemoveAll(dir)

		return nil, fail(KindStart, "pipe")
	}

	if err := cmd.Start(); err != nil {
		_ = os.RemoveAll(dir)

		return nil, fail(KindStart, "exec")
	}

	killer, err := attach(cmd)
	if err != nil {
		_ = cmd.Process.Kill()
		_ = cmd.Wait()
		_ = os.RemoveAll(dir)

		return nil, fail(KindStart, "tree")
	}

	t := &stdioTransport{
		cmd: cmd, stdin: stdin, killer: killer, dir: dir, lim: lim,
		msgs: make(chan inbound), done: make(chan struct{}), stop: make(chan struct{}),
	}

	// The pipe is read to its end before the process is waited for: Wait closes the pipe, and an answer
	// the server wrote just before it exited would be lost.
	readDone := make(chan struct{})

	go func() {
		defer close(readDone)

		t.read(stdout)
	}()

	go func() {
		<-readDone

		_ = cmd.Wait()

		close(t.done)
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

		var m message
		if json.Unmarshal(line, &m) != nil || m.JSONRPC != "2.0" {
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
		return fail(KindTimeout, "write")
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
				_ = t.write(ctx, refuseServerRequest(m.ID))
			}

			noise++
			if noise > t.lim.MaxNoise {
				return nil, fail(KindProtocol, "noise")
			}
		case <-ctx.Done():
			// Tell the server it was given up on, then leave: the session closes the process.
			if cancel, err := notificationLine(
				"notifications/cancelled",
				map[string]any{"requestId": id, "reason": "timeout"},
			); err == nil {
				short, stop := context.WithTimeout(context.WithoutCancel(ctx), 200*time.Millisecond)
				_ = t.write(short, cancel)

				stop()
			}

			return nil, fail(KindTimeout, method)
		case <-t.done:
			return nil, fail(KindUnavailable, "exited")
		}
	}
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
// tree is killed, the process is waited for and the working folder removed.
func (t *stdioTransport) close() {
	t.once.Do(func() {
		close(t.stop)

		_ = t.stdin.Close()

		select {
		case <-t.done:
		case <-time.After(t.lim.Grace):
		}

		// A child of the server may outlive it: the tree is killed whether or not the server left.
		t.killer.Kill()

		select {
		case <-t.done:
		case <-time.After(5 * time.Second):
		}

		t.killer.Close()

		_ = os.RemoveAll(t.dir)
	})
}

// stderrTail is what the process wrote to its standard error, for the person; never parsed.
func (t *stdioTransport) stderrTail() string {
	if w, ok := t.cmd.Stderr.(*tail); ok {
		w.mu.Lock()
		defer w.mu.Unlock()

		return string(w.buf)
	}

	return ""
}
