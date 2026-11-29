package agenthost

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"slices"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/AlexGalhardo/stuarty/core/chat"
	"github.com/AlexGalhardo/stuarty/core/provider"
	"github.com/AlexGalhardo/stuarty/service/providers"
)

// fakeMCP is an MCP endpoint with a tool that reads and one that changes. It answers as an event stream with a
// notification before the answer, as a server may. The result of a call names the project it was asked for.
type fakeMCP struct {
	calls atomic.Int64
	// hold, when set, runs inside tools/call with the context of the request.
	hold func(ctx context.Context)

	mu   sync.Mutex
	args []string
}

// ran is the arguments of each call that reached the server, as it received them.
func (f *fakeMCP) ran() []string {
	f.mu.Lock()
	defer f.mu.Unlock()

	return slices.Clone(f.args)
}

func (f *fakeMCP) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	var req struct {
		ID     int64  `json:"id"`
		Method string `json:"method"`
		Params struct {
			Arguments json.RawMessage `json:"arguments"`
		} `json:"params"`
	}

	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		http.Error(w, "bad request", http.StatusBadRequest)

		return
	}

	result := `{"tools":[{"name":"project_list","description":"d","inputSchema":{"type":"object"}},` +
		`{"name":"project_trash","description":"d","inputSchema":{"type":"object"}},` +
		`{"name":"library","description":"d","inputSchema":{"type":"object"}}]}`

	if req.Method == "tools/call" {
		f.calls.Add(1)
		f.mu.Lock()
		f.args = append(f.args, string(req.Params.Arguments))
		f.mu.Unlock()

		if f.hold != nil {
			f.hold(r.Context())
		}

		result = `{"content":[{"type":"text","text":"the list"}]}`
	}

	w.Header().Set("Content-Type", "text/event-stream")
	_, _ = fmt.Fprintf(w, "event: message\ndata: {\"jsonrpc\":\"2.0\",\"method\":\"notifications/message\"}\n\n"+
		"event: message\ndata: {\"jsonrpc\":\"2.0\",\"id\":%d,\ndata: \"result\":%s}\n\n", req.ID, result)
}

// fakeGateway answers each step with a function, and remembers the budgets it was told ended.
type fakeGateway struct {
	step func(ctx context.Context, in StepRequest) (StepOutcome, error)

	mu    sync.Mutex
	steps int
	ended []string
}

func (g *fakeGateway) Step(ctx context.Context, in StepRequest) (StepOutcome, error) {
	g.mu.Lock()
	g.steps++
	g.mu.Unlock()

	return g.step(ctx, in)
}

func (g *fakeGateway) Ended(budgetRequest string) {
	g.mu.Lock()
	defer g.mu.Unlock()

	g.ended = append(g.ended, budgetRequest)
}

func (g *fakeGateway) count() int {
	g.mu.Lock()
	defer g.mu.Unlock()

	return g.steps
}

// answer is a step with a text and calls of the tool of fakeMCP, one for each id.
func answer(text string, ids ...string) StepOutcome {
	out := StepOutcome{Result: providers.ChatStepResult{
		Text: text, Finish: providers.ChatFinishStop, Usage: provider.Usage{InputTokens: 1, OutputTokens: 1},
	}}

	for _, id := range ids {
		out.Result.Finish = providers.ChatFinishToolCalls
		out.Result.ToolCalls = append(out.Result.ToolCalls, providers.ChatToolCall{
			ID: id, Name: "project_list", Arguments: json.RawMessage(`{}`),
		})
	}

	return out
}

// countingIssuer is the registry of tokens, and remembers when each one ends.
type countingIssuer struct {
	*Tokens

	mu      sync.Mutex
	expires []time.Time
}

func (c *countingIssuer) Issue(g Grant, expires time.Time) (string, func(), error) {
	c.mu.Lock()
	c.expires = append(c.expires, expires)
	c.mu.Unlock()

	return c.Tokens.Issue(g, expires)
}

func (c *countingIssuer) issued() []time.Time {
	c.mu.Lock()
	defer c.mu.Unlock()

	return slices.Clone(c.expires)
}

func (c *countingIssuer) live() int {
	c.Tokens.mu.Lock()
	defer c.Tokens.mu.Unlock()

	return len(c.entries)
}

type providerEnv struct {
	*testEnv
	mcp     *fakeMCP
	gateway *fakeGateway
	tokens  *countingIssuer
}

func newProviderEnv(t *testing.T, lim Limits, now func() time.Time) *providerEnv {
	t.Helper()

	p := &providerEnv{mcp: &fakeMCP{}, gateway: &fakeGateway{}, tokens: &countingIssuer{Tokens: NewTokens(now)}}

	srv := httptest.NewServer(p.mcp)
	t.Cleanup(srv.Close)

	p.testEnv = newEnv(t, lim, func(o *Options) {
		o.Tokens, o.Now = p.tokens, now
		o.MCPURL = func() string { return srv.URL }
	})
	p.host.SetGateway(p.gateway)

	return p
}

func (p *providerEnv) open(t *testing.T, project string, approved bool) *liveSession {
	t.Helper()

	req := p.request(project, Profile{Name: "chat", Mode: chat.ModeAPIKey, ConnectionID: "con_a", Model: "m"})
	req.Budget = BudgetInfo{RequestID: "apr_" + req.SessionID, Micros: 1, Currency: "USD", Approved: approved}

	if _, err := p.host.Start(context.Background(), req); err != nil {
		t.Fatal(err)
	}

	s, err := p.host.get(req.SessionID)
	if err != nil {
		t.Fatal(err)
	}

	return s
}

func notice(reason string) func(chat.Event) bool {
	return func(ev chat.Event) bool {
		return ev.Kind == chat.KindNotice && ev.Text == chat.ReasonMessageKey(reason)
	}
}

func idle(ev chat.Event) bool { return ev.Kind == chat.KindState && ev.State.State == chat.StateIdle }

// SDD-017 section 14.3: a message has a wall time, after which the request in flight is cancelled and the person
// reads why, and the session takes the next message.
func TestSecurity_T202_AProviderTurnEndsAtItsTimeLimit(t *testing.T) {
	t.Parallel()

	p := newProviderEnv(t, Limits{Turn: 100 * time.Millisecond}, time.Now)
	p.gateway.step = func(ctx context.Context, _ StepRequest) (StepOutcome, error) {
		<-ctx.Done()

		return StepOutcome{}, &StepError{Reason: chat.ReasonProviderUnavailable}
	}

	s := p.open(t, "prj_0000000001", true)
	f := follow(t, p.host, s.req.SessionID)

	if err := p.host.Send(s.req.SessionID, "go"); err != nil {
		t.Fatal(err)
	}

	f.next(notice(chat.ReasonTimeLimit))
	f.next(idle)
}

// A cancel that arrives after the message was taken and before its turn has anything to cancel is not lost, and it
// is of that message only.
func TestProviderTurnKeepsACancelThatArrivesBeforeItStarts(t *testing.T) {
	t.Parallel()

	p := newProviderEnv(t, Limits{}, time.Now)
	p.gateway.step = func(context.Context, StepRequest) (StepOutcome, error) { return answer("ok"), nil }

	s := p.open(t, "prj_0000000002", true)
	f := follow(t, p.host, s.req.SessionID)

	// What send does before its goroutine runs.
	s.mu.Lock()
	s.state, s.turn = chat.StateRunning, 1
	s.mu.Unlock()

	if err := p.host.Cancel(s.req.SessionID, false); err != nil {
		t.Fatal(err)
	}

	s.runProviderTurn(1, []string{"go"})

	f.next(notice(chat.ReasonCancelled))

	if n := p.gateway.count(); n != 0 {
		t.Fatalf("a cancelled message asked the model %d times", n)
	}

	if err := p.host.Send(s.req.SessionID, "again"); err != nil {
		t.Fatal(err)
	}

	f.next(kind(chat.KindAgentMessage))
}

// A call that began when the person cancels finishes on the server and its result is recorded; the next call of the
// step does not run, and the turn ends as cancelled (SDD-017 section 14.3).
func TestProviderTurnLetsARunningCallFinishWhenThePersonCancels(t *testing.T) {
	t.Parallel()

	p := newProviderEnv(t, Limits{}, time.Now)
	began, release := make(chan struct{}), make(chan struct{})
	turn := make(chan context.Context, 1)

	var stopped atomic.Bool

	p.mcp.hold = func(ctx context.Context) {
		close(began)

		select {
		case <-release:
		case <-ctx.Done():
			stopped.Store(true)
		}
	}
	p.gateway.step = func(ctx context.Context, _ StepRequest) (StepOutcome, error) {
		turn <- ctx

		return answer("", "a", "b"), nil
	}

	s := p.open(t, "prj_0000000003", true)
	f := follow(t, p.host, s.req.SessionID)

	if err := p.host.Send(s.req.SessionID, "go"); err != nil {
		t.Fatal(err)
	}

	<-began

	if err := p.host.Cancel(s.req.SessionID, false); err != nil {
		t.Fatal(err)
	}

	// The turn is cancelled while the call is still on the server.
	<-(<-turn).Done()
	close(release)

	done := f.next(func(ev chat.Event) bool { return ev.Kind == chat.KindToolCall && ev.Tool.Output != "" })
	if done.Tool.Status != chat.ToolCompleted || done.Tool.Output != "the list" || stopped.Load() {
		t.Fatalf("the running call must finish: %+v, stopped %v", done.Tool, stopped.Load())
	}

	f.next(notice(chat.ReasonCancelled))
	f.next(idle)

	if n := p.mcp.calls.Load(); n != 1 || p.gateway.count() != 1 {
		t.Errorf("%d calls and %d steps ran, want 1 and 1", n, p.gateway.count())
	}
}

// The session token is made when the budget is approved, with its whole life from then; none is made for a session
// that waits or is rejected, and a second decision leaves no other one behind.
func TestSecurity_T201_TheSessionTokenIsIssuedWhenTheBudgetIsApproved(t *testing.T) {
	t.Parallel()

	var hours atomic.Int64

	start := time.Now()
	now := func() time.Time { return start.Add(time.Duration(hours.Load()) * time.Hour) }
	p := newProviderEnv(t, Limits{}, now)

	s := p.open(t, "prj_0000000004", false)
	if n := len(p.tokens.issued()); n != 0 {
		t.Fatalf("a session that waits for its budget has %d tokens", n)
	}

	// Longer than the life of a token.
	hours.Store(20)
	p.host.BudgetDecided(s.req.SessionID, true)

	if got := p.tokens.issued(); len(got) != 1 || !got[0].Equal(now().Add(chat.SessionLifetime)) {
		t.Fatalf("tokens end at %v, want one at %v", got, now().Add(chat.SessionLifetime))
	}

	if st := s.row().State; st != chat.StateIdle {
		t.Fatalf("an approved session is %s", st)
	}

	p.host.BudgetDecided(s.req.SessionID, true)

	if n := p.tokens.live(); n != 1 {
		t.Errorf("%d tokens are live after a second decision, want 1", n)
	}

	before := len(p.tokens.issued())
	rejected := p.open(t, "prj_0000000005", false)
	p.host.BudgetDecided(rejected.req.SessionID, false)

	if n := len(p.tokens.issued()); n != before || rejected.row().EndReason != chat.EndBudgetRejected {
		t.Errorf("a rejected session issued %d tokens and ended with %q", n-before, rejected.row().EndReason)
	}

	s.end(chat.EndUser)

	if n := p.tokens.live(); n != 0 {
		t.Errorf("%d tokens outlive their sessions", n)
	}
}

// SDD-017 sections 4 and 14.3: a full transcript ends the session as a flood, and no call that it cannot show runs.
func TestSecurity_T202_AFullTranscriptEndsAProviderSessionAndRunsNoCall(t *testing.T) {
	t.Parallel()

	// How many events there is room for, after the message and the state: none (the text is dropped), the text (the
	// usage is), and the text and the usage (the first call is).
	for room := range 3 {
		t.Run(fmt.Sprintf("room for %d", room), func(t *testing.T) {
			t.Parallel()

			p := newProviderEnv(t, Limits{}, time.Now)
			p.gateway.step = func(context.Context, StepRequest) (StepOutcome, error) {
				return answer("text", "a", "b"), nil
			}

			s := p.open(t, "prj_0000000006", true)

			s.rec.mu.Lock()
			s.rec.seq = chat.MaxEventsPerChat - int64(2+room)
			s.rec.mu.Unlock()

			if err := p.host.Send(s.req.SessionID, "go"); err != nil {
				t.Fatal(err)
			}

			select {
			case <-s.done:
			case <-time.After(30 * time.Second):
				t.Fatal("the session did not end")
			}

			if row := s.row(); row.EndReason != chat.EndFlood || row.EventCount > chat.MaxEventsPerChat {
				t.Errorf("ended with %q and %d events", row.EndReason, row.EventCount)
			}

			if n := p.mcp.calls.Load(); n != 0 || p.gateway.count() != 1 {
				t.Errorf("%d calls and %d steps ran, want 0 and 1", n, p.gateway.count())
			}
		})
	}
}

// lookAlikes are pairs of ids that differ for the provider and read the same once cleaned or cut.
func lookAlikes() map[string][2]string {
	long := strings.Repeat("a", 300)

	return map[string][2]string{
		"a zero-width character": {"call_1", "call_1" + string(rune(0x200B))},
		"after the cut":          {long + "1", long + "2"},
	}
}

func (p *providerEnv) stored(t *testing.T, id string, kind chat.Kind) []chat.Event {
	t.Helper()

	events, err := p.store.EventList(context.Background(), id, 0, chat.MaxEventsPerChat)
	if err != nil {
		t.Fatal(err)
	}

	return slices.DeleteFunc(events, func(ev chat.Event) bool { return ev.Kind != kind })
}

// Two calls whose ids read the same are two calls: each has its event, its confirmation and its result, and the
// provider gets each result under the id it gave (SDD-007 T-204).
func TestSecurity_T204_CallsWithLookAlikeIDsKeepTheirOwnEventConfirmationAndResult(t *testing.T) {
	t.Parallel()

	for name, ids := range lookAlikes() {
		t.Run(name, func(t *testing.T) {
			t.Parallel()

			p := newProviderEnv(t, Limits{}, time.Now)
			history := make(chan []providers.ChatMessage, 1)

			p.gateway.step = func(_ context.Context, in StepRequest) (StepOutcome, error) {
				if in.N > 1 {
					history <- slices.Clone(in.Req.History)

					return answer("done"), nil
				}

				out := answer("", ids[0], ids[1])
				for i, project := range []string{"prj_aaaaaaaaaa", "prj_bbbbbbbbbb"} {
					out.Result.ToolCalls[i].Name = "project_trash"
					out.Result.ToolCalls[i].Arguments = json.RawMessage(`{"project_id":"` + project + `"}`)
				}

				return out, nil
			}

			s := p.open(t, "prj_0000000007", true)
			id := s.req.SessionID
			f := follow(t, p.host, id)

			if err := p.host.Send(id, "go"); err != nil {
				t.Fatal(err)
			}

			// The first call is allowed and the second is rejected.
			first := f.next(kind(chat.KindPermissionAsked)).Permission
			if err := p.host.Answer(id, first.RequestID, chat.AnswerAllow); err != nil {
				t.Fatal(err)
			}

			second := f.next(kind(chat.KindPermissionAsked)).Permission
			if err := p.host.Answer(id, second.RequestID, chat.AnswerReject); err != nil {
				t.Fatal(err)
			}

			sent := <-history
			tools := p.stored(t, id, chat.KindToolCall)

			if len(tools) != 2 {
				t.Fatalf("%d events for 2 calls", len(tools))
			}

			one, two := tools[0].Tool, tools[1].Tool
			if one.CallID == two.CallID || first.CallID != one.CallID || second.CallID != two.CallID ||
				first.Detail == nil || first.Detail.Project != "prj_aaaaaaaaaa" ||
				second.Detail == nil || second.Detail.Project != "prj_bbbbbbbbbb" {
				t.Errorf("each confirmation is of its call: %+v %+v for %+v %+v", first, second, one, two)
			}

			if one.Status != chat.ToolCompleted || two.Status != chat.ToolFailed {
				t.Errorf("each result is of its call: %+v %+v", one, two)
			}

			if ran := p.mcp.ran(); len(ran) != 1 || ran[0] != `{"project_id":"prj_aaaaaaaaaa"}` {
				t.Errorf("only the allowed call runs: %v", ran)
			}

			results := sent[len(sent)-2:]
			if results[0].ToolCallID != ids[0] || results[0].IsError || results[0].Text != "the list" ||
				results[1].ToolCallID != ids[1] || !results[1].IsError {
				t.Errorf("the provider gets each result under its own id: %+v", results)
			}
		})
	}
}

// At the limit of the transcript, a call that has no event of its own does not run, whatever its id looks like.
func TestSecurity_T204_ALookAlikeIDDoesNotRunACallPastTheTranscriptLimit(t *testing.T) {
	t.Parallel()

	for name, ids := range lookAlikes() {
		t.Run(name, func(t *testing.T) {
			t.Parallel()

			p := newProviderEnv(t, Limits{}, time.Now)
			p.gateway.step = func(context.Context, StepRequest) (StepOutcome, error) {
				return answer("", ids[0], ids[1]), nil
			}

			s := p.open(t, "prj_0000000008", true)

			// Room for the message, the state, the usage and the event of the first call.
			s.rec.mu.Lock()
			s.rec.seq = chat.MaxEventsPerChat - 4
			s.rec.mu.Unlock()

			if err := p.host.Send(s.req.SessionID, "go"); err != nil {
				t.Fatal(err)
			}

			waitDone(t, s)

			if row := s.row(); row.EndReason != chat.EndFlood {
				t.Errorf("the session ended with %q, want flood", row.EndReason)
			}

			tools, ran := p.stored(t, s.req.SessionID, chat.KindToolCall), p.mcp.ran()
			if len(tools) != 1 || len(ran) != 1 || p.gateway.count() != 1 {
				t.Errorf("%d events, %d calls and %d steps, want 1 of each", len(tools), len(ran), p.gateway.count())
			}
		})
	}
}

// A confirmation that the transcript cannot hold is not waited for: the session ends as a flood and nothing runs.
func TestSecurity_T204_AConfirmationPastTheTranscriptLimitRunsNothing(t *testing.T) {
	t.Parallel()

	p := newProviderEnv(t, Limits{}, time.Now)
	p.gateway.step = func(context.Context, StepRequest) (StepOutcome, error) {
		out := answer("", "a")
		out.Result.ToolCalls[0].Name = "project_trash"

		return out, nil
	}

	s := p.open(t, "prj_0000000009", true)

	s.rec.mu.Lock()
	s.rec.seq = chat.MaxEventsPerChat - 4
	s.rec.mu.Unlock()

	if err := p.host.Send(s.req.SessionID, "go"); err != nil {
		t.Fatal(err)
	}

	waitDone(t, s)

	if row := s.row(); row.EndReason != chat.EndFlood || len(p.mcp.ran()) != 0 {
		t.Errorf("ended with %q after %d calls, want flood and none", row.EndReason, len(p.mcp.ran()))
	}
}

// What is classified is what is sent: a member written twice is one value, the same one, for the runner and the
// server, and a call with a member that a decoder could take for the action does not run at all (SDD-007 T-200).
func TestSecurity_T200_TheArgumentsThatAreClassifiedAreTheOnesThatAreSent(t *testing.T) {
	t.Parallel()

	p := newProviderEnv(t, Limits{}, time.Now)
	calls := []string{
		`{"action":"write","action":"list"}`,
		`{"action":"list","Action":"write"}`,
		`{"ACTION":"write"}`,
	}

	p.gateway.step = func(_ context.Context, in StepRequest) (StepOutcome, error) {
		if in.N > 1 {
			return answer("done"), nil
		}

		out := answer("", "a", "b", "c")
		for i, args := range calls {
			out.Result.ToolCalls[i].Name = "library"
			out.Result.ToolCalls[i].Arguments = json.RawMessage(args)
		}

		return out, nil
	}

	s := p.open(t, "prj_0000000010", true)
	f := follow(t, p.host, s.req.SessionID)

	if err := p.host.Send(s.req.SessionID, "go"); err != nil {
		t.Fatal(err)
	}

	f.next(kind(chat.KindAgentMessage))

	if ran := p.mcp.ran(); len(ran) != 1 || ran[0] != `{"action":"list"}` {
		t.Errorf("the server received %v, want only the list that was classified", ran)
	}
}

func waitDone(t *testing.T, s *liveSession) {
	t.Helper()

	select {
	case <-s.done:
	case <-time.After(30 * time.Second):
		t.Fatal("the session did not end")
	}
}

func TestSSEAnswerFindsTheAnswerOfTheRequest(t *testing.T) {
	t.Parallel()

	const want = `{"id":7,"result":{}}`

	for name, tc := range map[string]struct {
		stream string
		found  bool
	}{
		"one":                  {"data: " + want + "\n\n", true},
		"not closed":           {"data: " + want, true},
		"no space, CRLF":       {"event: message\r\ndata:" + want + "\r\n\r\n", true},
		"after others":         {"data: {\"method\":\"x\"}\n\ndata: {\"id\":6}\n\n: note\n\ndata: " + want + "\n\n", true},
		"several lines":        {"data: {\"id\":7,\ndata: \"result\":{}}\n\n", true},
		"a request of the id":  {"data: {\"id\":7,\"method\":\"ping\"}\n\n", false},
		"only others":          {"data: {\"id\":6}\n\n", false},
		"not JSON, then valid": {"data: nope\n\ndata: " + want + "\n\n", true},
		"empty":                {"", false},
	} {
		got := sseAnswer([]byte(tc.stream), 7)

		var ans rpcResponse
		if ok := got != nil && json.Unmarshal(got, &ans) == nil && ans.ID == 7; ok != tc.found {
			t.Errorf("%s: %q, want found %v", name, got, tc.found)
		}
	}
}
