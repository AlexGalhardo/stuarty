package agenthost

import (
	"bufio"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"testing"
	"time"
)

// wire is a connection whose agent is the test: it reads the requests and writes the answers.
type wire struct {
	conn     *Conn
	requests *bufio.Reader
	answers  *io.PipeWriter
}

func newWire(t *testing.T) *wire {
	t.Helper()

	reqR, reqW := io.Pipe()
	ansR, ansW := io.Pipe()
	w := &wire{conn: NewConn(ansR, reqW, &spy{}), requests: bufio.NewReader(reqR), answers: ansW}

	t.Cleanup(func() {
		w.conn.Close()
		_ = reqR.Close()
		_ = ansW.Close()
	})

	return w
}

// call makes a request in the background and returns once the agent has read it: its id and its outcome.
func (w *wire) call(ctx context.Context, t *testing.T, result any) (int64, <-chan error) {
	t.Helper()

	done := make(chan error, 1)

	go func() { done <- w.conn.Call(ctx, "x", map[string]any{}, result) }()

	sent := make(chan []byte, 1)

	go func() {
		line, _ := w.requests.ReadBytes('\n')
		sent <- line
	}()

	select {
	case line := <-sent:
		var req struct {
			ID int64 `json:"id"`
		}
		if err := json.Unmarshal(line, &req); err != nil {
			t.Fatal(err)
		}

		return req.ID, done
	case err := <-done:
		t.Fatalf("the call ended before it was sent: %v", err)
	case <-time.After(20 * time.Second):
		t.Fatal("the call was not sent")
	}

	return 0, nil
}

func (w *wire) answer(t *testing.T, id int64) {
	t.Helper()

	if _, err := fmt.Fprintf(w.answers, `{"jsonrpc":"2.0","id":%d,"result":{"n":%d}}`+"\n", id, id); err != nil {
		t.Fatal(err)
	}
}

func outcome(t *testing.T, done <-chan error) error {
	t.Helper()

	select {
	case err := <-done:
		return err
	case <-time.After(20 * time.Second):
		t.Fatal("the call did not end")

		return nil
	}
}

// The answer to a request whose caller stopped waiting is late, not wrong: the connection goes on. A second answer
// to the same request is wrong, as it is for any request.
func TestProtocolLateAnswerOfACancelledCall(t *testing.T) {
	t.Parallel()

	w := newWire(t)

	c, cancel := context.WithCancel(context.Background())
	defer cancel()

	late, done := w.call(c, t, nil)

	cancel()

	if err := outcome(t, done); !errors.Is(err, context.Canceled) {
		t.Fatalf("the cancelled call = %v", err)
	}

	w.answer(t, late)

	var res struct {
		N int64 `json:"n"`
	}

	// The answers are read in order: when this one arrives, the late one was handled.
	id, done := w.call(ctx(t), t, &res)
	w.answer(t, id)

	if err := outcome(t, done); err != nil || res.N != id {
		t.Fatalf("the call after the late answer = %d, %v; the connection says %v", res.N, err, w.conn.Err())
	}

	w.answer(t, late)

	select {
	case <-w.conn.Done():
	case <-time.After(20 * time.Second):
		t.Fatal("a second answer to one request did not end the connection")
	}

	if err := w.conn.Err(); !errors.Is(err, ErrProtocol) {
		t.Errorf("Err = %v", err)
	}
}

// An agent that never answers what was cancelled does not grow the connection without end: the oldest are forgotten.
func TestProtocolCancelledCallsAreBounded(t *testing.T) {
	t.Parallel()

	pr, pw := io.Pipe()
	conn := NewConn(pr, io.Discard, &spy{})

	t.Cleanup(func() { conn.Close(); _ = pw.Close() })

	ended, cancel := context.WithCancel(context.Background())
	cancel()

	const calls = maxCancelledCalls + 50

	for range calls {
		if err := conn.Call(ended, "x", map[string]any{}, nil); !errors.Is(err, context.Canceled) {
			t.Fatalf("Call = %v", err)
		}
	}

	conn.mu.Lock()
	defer conn.mu.Unlock()

	if len(conn.pending) != 0 || len(conn.cancelled) != maxCancelledCalls {
		t.Fatalf(
			"%d calls pending and %d cancelled, want 0 and %d",
			len(conn.pending),
			len(conn.cancelled),
			maxCancelledCalls,
		)
	}

	for id := int64(calls - maxCancelledCalls + 1); id <= calls; id++ {
		if _, ok := conn.cancelled[id]; !ok {
			t.Fatalf("the recent call %d was forgotten", id)
		}
	}
}

// Parameters that cannot be encoded are never sent, so nothing may wait for their answer.
func TestProtocolCallThatCannotBeEncodedLeavesNothingPending(t *testing.T) {
	t.Parallel()

	w := newWire(t)

	var unsupported *json.UnsupportedTypeError
	if err := w.conn.Call(ctx(t), "x", make(chan int), nil); !errors.As(err, &unsupported) {
		t.Fatalf("Call = %v", err)
	}

	w.conn.mu.Lock()
	n := len(w.conn.pending)
	w.conn.mu.Unlock()

	if n != 0 {
		t.Errorf("%d calls wait for an answer that cannot come", n)
	}
}
