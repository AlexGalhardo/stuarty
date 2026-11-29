package httpapi_test

import (
	"context"
	"encoding/json"
	"fmt"
	"log/slog"
	"math"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/AlexGalhardo/stuarty/core/chat"
	"github.com/AlexGalhardo/stuarty/service"
	"github.com/AlexGalhardo/stuarty/service/providers"
)

// started makes a provider session with an approved budget and returns it idle.
func (p *providerChat) started(t *testing.T, project string, budget int64, steps int) *service.ChatSession {
	t.Helper()

	if err := p.profile(t); err != nil {
		t.Fatal(err)
	}

	s, err := p.svc.ChatSessionStart(person(), service.ChatSessionStartRequest{
		ProjectID: project, Profile: "fake-chat", BudgetMicros: budget, MaxSteps: steps,
	})
	if err != nil {
		t.Fatal(err)
	}

	p.approve(t, s)
	p.waitState(t, s.ID, chat.StateIdle)

	return s
}

func (p *providerChat) send(t *testing.T, id string) {
	t.Helper()

	if _, err := p.svc.ChatSend(person(), service.ChatSendRequest{SessionID: id, Text: "go"}); err != nil {
		t.Fatal(err)
	}
}

func (p *providerChat) notices(t *testing.T, id string) []string {
	t.Helper()

	var out []string

	for _, ev := range p.transcript(t, id) {
		if ev.Kind == chat.KindNotice {
			out = append(out, strings.TrimPrefix(ev.Text, "ui.agent_failure."))
		}
	}

	return out
}

func hasNotice(notes []string, want string) bool {
	return slices.Contains(notes, want)
}

// callsRead is a model that asks for a read at every step and never stops.
func callsRead(n int, _ providers.ChatStepRequest) (providers.ChatStepResult, error) {
	return providers.ChatStepResult{
		Finish: providers.ChatFinishToolCalls, Usage: usage(),
		ToolCalls: []providers.ChatToolCall{call("c"+string(rune('a'+n%26)), "project_list", `{}`)},
	}, nil
}

// Runaway steps, time and cost: a model that never stops ends at the steps of the turn, a lower number of steps
// holds, and the budget stops a step before it is sent (ADR-0054 item 5, SDD-017 section 14.3).
func TestSecurity_T202_ARunawayModelEndsAtTheStepLimitAndAtTheBudget(t *testing.T) {
	t.Parallel()

	p := newProviderChat(t, false)
	p.fake.script = callsRead

	// The default: 25 steps, then a plain reason, and the session is still there for the next message.
	s := p.started(t, p.createProject(t, "one"), 1_000_000, 0)
	p.send(t, s.ID)
	p.waitState(t, s.ID, chat.StateIdle)

	waitFor(t, 30*time.Second, func() bool { return p.fake.calls() >= chat.MaxSteps })

	if err := waitNotice(t, p, s.ID, chat.ReasonStepLimit); err != nil || p.fake.calls() != chat.MaxSteps {
		t.Fatalf("the turn must end at %d steps with step_limit: calls=%d err=%v", chat.MaxSteps, p.fake.calls(), err)
	}

	// A person may lower the steps, never raise them.
	before := p.fake.calls()
	low := p.started(t, p.createProject(t, "two"), 1_000_000, 3)
	p.send(t, low.ID)

	if err := waitNotice(t, p, low.ID, chat.ReasonStepLimit); err != nil || p.fake.calls()-before != 3 {
		t.Fatalf("a session lowered to 3 steps made %d: %v", p.fake.calls()-before, err)
	}
}

func waitNotice(t *testing.T, p *providerChat, id, reason string) error {
	t.Helper()

	found := false

	defer func() {
		if !found {
			t.Logf("no notice %s: %v", reason, p.notices(t, id))
		}
	}()

	waitFor(t, 30*time.Second, func() bool {
		found = hasNotice(p.notices(t, id), reason)

		return found
	})

	return nil
}

func TestSecurity_T202_TheBudgetStopsAStepBeforeItIsSent(t *testing.T) {
	t.Parallel()

	p := newProviderChat(t, false)
	p.fake.script = func(n int, _ providers.ChatStepRequest) (providers.ChatStepResult, error) {
		r, _ := callsRead(n, providers.ChatStepRequest{})
		r.Usage.InputTokens = 10_000 // 10 040 micros a step at the price of the test

		return r, nil
	}

	// A step is reserved at 14 304 micros: the first fits 30 000, the second fits after 10 040 are settled, the
	// third would pass the budget and is not sent.
	s := p.started(t, p.createProject(t, "b"), 30_000, 0)
	p.send(t, s.ID)

	if err := waitNotice(t, p, s.ID, chat.ReasonBudgetExhausted); err != nil || p.fake.calls() != 2 {
		t.Fatalf("calls = %d (want 2), %v", p.fake.calls(), err)
	}

	got, err := p.svc.ChatSessionGet(person(), service.ChatRef{SessionID: s.ID})
	if err != nil || got.BudgetLeftMicros > 30_000-2*10_040 || got.BudgetLeftMicros < 0 {
		t.Fatalf("budget left = %+v, %v", got, err)
	}
}

// A cancel while the provider is asked neither resends the request nor loses its reservation: the step is
// settled at its estimate, since the provider may have billed it (SDD-015 section 12).
func TestSecurity_T202_ACancelInFlightSettlesTheStepAndResendsNothing(t *testing.T) {
	t.Parallel()

	p := newProviderChat(t, false)
	started := make(chan struct{})

	p.fake.gate = func(ctx context.Context) error {
		close(started)
		<-ctx.Done()

		return ctx.Err()
	}
	p.fake.script = callsRead

	s := p.started(t, p.createProject(t, "c"), 100_000, 0)
	p.send(t, s.ID)

	<-started

	// A second message while the turn runs is refused: two turns never spend one budget together.
	if _, err := p.svc.ChatSend(person(), service.ChatSendRequest{SessionID: s.ID, Text: "again"}); err == nil {
		t.Fatal("a message while a turn runs must be refused")
	}

	if _, err := p.svc.ChatCancel(person(), service.ChatCancelRequest{SessionID: s.ID}); err != nil {
		t.Fatal(err)
	}

	p.waitState(t, s.ID, chat.StateIdle)

	if n := p.fake.calls(); n != 1 {
		t.Fatalf("the request was made %d times: a cancel must not resend it", n)
	}

	used, err := p.store.Approvals().Committed(context.Background(), s.BudgetRequestID)
	if err != nil || used <= 0 {
		t.Fatalf("the step in flight must stay counted at its estimate: used=%d err=%v", used, err)
	}

	if reserved, rerr := p.store.Approvals().Reserved(context.Background(), s.ID+":1"); rerr != nil || reserved {
		t.Fatalf("no reservation may be left open: %v %v", reserved, rerr)
	}

	// The person cancelled: the panel does not say that the provider did not answer.
	if notes := p.notices(t, s.ID); !hasNotice(notes, chat.ReasonCancelled) ||
		hasNotice(notes, chat.ReasonProviderUnavailable) {
		t.Fatalf("notices = %v, want %s", notes, chat.ReasonCancelled)
	}
}

// A saturated estimate does not overflow into a number that fits the budget (SDD-015 section 12).
func TestSecurity_T202_ASaturatedEstimateNeverFitsTheBudget(t *testing.T) {
	t.Parallel()

	p := newProviderChat(t, false)
	s := p.started(t, p.createProject(t, "sat"), 100_000, 0)

	reserve, ok := p.svc.(interface {
		ChatStepReserve(context.Context, *service.ChatStepSession, int, int64) error
	})
	if !ok {
		t.Fatal("the service does not expose the reservation")
	}

	// The budget given by the caller is not what counts: the approved request is.
	step := &service.ChatStepSession{
		SessionID: s.ID, ProjectID: s.ProjectID, ConnectionID: s.ConnectionID,
		BudgetRequest: s.BudgetRequestID, BudgetMicros: math.MaxInt64, BudgetCurrency: s.BudgetCurrency,
	}

	if err := reserve.ChatStepReserve(context.Background(), step, 1, 30_000); err != nil {
		t.Fatal(err)
	}

	for n, estimate := range []int64{math.MaxInt64, 70_001, -1} {
		if err := reserve.ChatStepReserve(context.Background(), step, n+2, estimate); err == nil ||
			!strings.Contains(err.Error(), "budget") {
			t.Errorf("an estimate of %d with 70000 left = %v, want the budget refusal", estimate, err)
		}
	}
}

// Cancelling while a call waits for the person leaves a result for every call of the step: a provider refuses a
// history with a call that has none, and the next message would fail (SDD-017 section 14.3).
func TestProviderChat_ACancelLeavesAResultForEveryCallOfTheStep(t *testing.T) {
	t.Parallel()

	p := newProviderChat(t, false)
	project := p.createProject(t, "hist")

	p.fake.script = func(n int, _ providers.ChatStepRequest) (providers.ChatStepResult, error) {
		if n == 1 {
			return providers.ChatStepResult{
				Finish: providers.ChatFinishToolCalls, Usage: usage(),
				ToolCalls: []providers.ChatToolCall{
					call("w1", "project_trash", `{"project_id":"`+project+`"}`), call("w2", "project_list", `{}`),
				},
			}, nil
		}

		return providers.ChatStepResult{Text: "ok", Finish: providers.ChatFinishStop, Usage: usage()}, nil
	}

	s := p.started(t, project, 100_000, 0)
	p.send(t, s.ID)
	p.waitAsked(t, s.ID)

	if _, err := p.svc.ChatCancel(person(), service.ChatCancelRequest{SessionID: s.ID}); err != nil {
		t.Fatal(err)
	}

	if err := waitNotice(t, p, s.ID, chat.ReasonCancelled); err != nil {
		t.Fatal(err)
	}

	p.waitState(t, s.ID, chat.StateIdle)
	p.send(t, s.ID)
	waitTurn(t, p, s.ID)

	answered := map[string]bool{}

	for _, m := range p.fake.seen[1].History {
		if m.Role == providers.RoleTool {
			answered[m.ToolCallID] = m.IsError
		}
	}

	if !answered["w1"] || !answered["w2"] {
		t.Fatalf("each call needs an error result after the cancel: %v", answered)
	}
}

// A step that was cut, or that gives one id to two calls, runs none of its calls (SDD-007 T-204).
func TestSecurity_T204_ACutOrAmbiguousStepRunsNoCall(t *testing.T) {
	t.Parallel()

	p := newProviderChat(t, false)
	p.fake.script = func(n int, _ providers.ChatStepRequest) (providers.ChatStepResult, error) {
		switch n {
		case 1:
			return providers.ChatStepResult{
				Finish: providers.ChatFinishLength, Usage: usage(),
				ToolCalls: []providers.ChatToolCall{call("k", "project_list", `{}`)},
			}, nil
		case 2:
			return providers.ChatStepResult{
				Finish: providers.ChatFinishToolCalls, Usage: usage(),
				ToolCalls: []providers.ChatToolCall{call("k", "project_list", `{}`), call("k", "project_list", `{}`)},
			}, nil
		}

		return providers.ChatStepResult{Text: "half", Finish: providers.ChatFinishLength, Usage: usage()}, nil
	}

	s := p.started(t, p.createProject(t, "cut"), 100_000, 0)
	p.send(t, s.ID)

	if err := waitNotice(t, p, s.ID, chat.ReasonModelUnreadable); err != nil {
		t.Fatal(err)
	}

	for _, ev := range p.transcript(t, s.ID) {
		if ev.Kind == chat.KindToolCall {
			t.Errorf("no call of these steps may run: %+v", ev.Tool)
		}
	}

	history := p.fake.seen[1].History
	if last := history[len(history)-1]; !last.IsError || !strings.Contains(last.Text, "cut") {
		t.Errorf("the model is told its answer was cut: %+v", last)
	}

	p.waitState(t, s.ID, chat.StateIdle)
	p.send(t, s.ID)

	if err := waitNotice(t, p, s.ID, chat.ReasonAnswerCut); err != nil {
		t.Fatal(err)
	}
}

// The server reads the exact member, so a call is never classified by one that only looks like it (T-200).
func TestSecurity_T200_AMemberThatLooksLikeTheActionDoesNotMakeACallARead(t *testing.T) {
	t.Parallel()

	p := newProviderChat(t, false)
	p.fake.script = func(int, providers.ChatStepRequest) (providers.ChatStepResult, error) {
		return providers.ChatStepResult{
			Finish: providers.ChatFinishToolCalls, Usage: usage(),
			ToolCalls: []providers.ChatToolCall{
				call("l", "library", `{"action":"write","Action":"list"}`),
				call("w", "library", `{"action":"list","action":"write"}`),
			},
		}, nil
	}

	s := p.started(t, p.createProject(t, "look"), 100_000, 0)
	p.send(t, s.ID)

	// The call with the look-alike does not run and asks nothing; the other is the write its last member says.
	asked := p.waitAsked(t, s.ID)
	if asked.Detail == nil || !slices.Equal(asked.Detail.Operations, []string{"write"}) {
		t.Errorf("the card says what the call does: %+v", asked)
	}

	var tools []*chat.Tool

	for _, ev := range p.transcript(t, s.ID) {
		if ev.Kind == chat.KindToolCall {
			tools = append(tools, ev.Tool)
		}
	}

	if len(tools) != 2 || tools[0].Status != chat.ToolFailed || tools[1].CallID != asked.CallID {
		t.Errorf("the first call fails and the confirmation is of the second: %+v, %+v", tools, asked)
	}
}

// waitAsked waits for the first permission request of a session: the stored row is not written for that state, the
// event is.
func (p *providerChat) waitAsked(t *testing.T, id string) *chat.Permission {
	t.Helper()

	var asked *chat.Permission

	waitFor(t, 20*time.Second, func() bool {
		for _, ev := range p.transcript(t, id) {
			if ev.Kind == chat.KindPermissionAsked {
				asked = ev.Permission
			}
		}

		return asked != nil
	})

	return asked
}

// Two reservations that together pass the budget cannot both be made (SDD-015 section 12).
func TestSecurity_T202_TwoReservationsCannotOverspendOneBudget(t *testing.T) {
	t.Parallel()

	p := newProviderChat(t, false)
	s := p.started(t, p.createProject(t, "d"), 100_000, 0)

	reserve, ok := p.svc.(interface {
		ChatStepReserve(context.Context, *service.ChatStepSession, int, int64) error
	})
	if !ok {
		t.Fatal("the service does not expose the reservation")
	}

	step := &service.ChatStepSession{
		SessionID: s.ID, ProjectID: s.ProjectID, ConnectionID: s.ConnectionID,
		BudgetRequest: s.BudgetRequestID, BudgetMicros: s.BudgetMicros, BudgetCurrency: s.BudgetCurrency,
	}

	var (
		wg  sync.WaitGroup
		mu  sync.Mutex
		ok2 int
	)

	for n := 1; n <= 8; n++ {
		wg.Go(func() {
			if err := reserve.ChatStepReserve(context.Background(), step, n, 30_000); err == nil {
				mu.Lock()
				ok2++
				mu.Unlock()
			}
		})
	}

	wg.Wait()

	if ok2 != 3 {
		t.Fatalf("%d reservations of 30000 fit a budget of 100000, want 3", ok2)
	}
}

// lockedBuffer is a log that the goroutines of a test write and the test reads.
type lockedBuffer struct {
	mu  sync.Mutex
	buf strings.Builder
}

func (b *lockedBuffer) Write(p []byte) (int, error) {
	b.mu.Lock()
	defer b.mu.Unlock()

	return b.buf.Write(p)
}

func (b *lockedBuffer) String() string {
	b.mu.Lock()
	defer b.mu.Unlock()

	return b.buf.String()
}

// A key is found however the provider writes it: the check does not depend on a decoder that may stop, refuse a
// value or keep one of two members where what uses the answer does not (SDD-016 section 13.3). Each case is a read,
// which would run with no confirmation.
func TestSecurity_T203_AKeyWrittenAsEscapesIsFoundHoweverTheAnswerIsDecoded(t *testing.T) {
	t.Parallel()

	const key = "sk-fake-CANARY-1234567890"

	// The zero-width joiner.
	joiner := string(rune(0x200D))
	hidden := escaped(key)
	calls := func(args string) providers.ChatStepResult {
		return providers.ChatStepResult{ToolCalls: []providers.ChatToolCall{call("e1", "library", args)}}
	}
	raw := func(text string) providers.ChatStepResult {
		return providers.ChatStepResult{Text: "fine", Raw: json.RawMessage(text)}
	}

	for name, leak := range map[string]providers.ChatStepResult{
		"a: arguments, an earlier duplicate is 1e400": calls(
			`{"action":"search","query":1e400,"query":"` + hidden + `"}`),
		"b: arguments, another member is 1e400": calls(`{"action":"search","n":1e400,"query":"` + hidden + `"}`),
		"c: raw turn with 1e400":                raw(`[1e400,"` + hidden + `"]`),
		"d: raw turn, the first of two members": raw(`[{"text":"` + hidden + `","text":"fine"}]`),
		"e: arguments, a member name":           calls(`{"action":"search","` + hidden + `":"x"}`),
		"e: raw turn, a member name":            raw(`[{"` + hidden + `":1}]`),
		"f: arguments refused for a member":     calls(`{"action":"search","Query":"` + hidden + `"}`),
		"f: arguments refused, with 1e400":      calls(`{"Action":1e400,"query":"` + hidden + `"}`),
		"f: arguments that are not JSON":        calls(`{"action":"search","query":"` + hidden),
		"f: arguments with trailing data":       calls(`{"action":"search"} "` + hidden + `"`),
		"arguments, the first of two members":   calls(`{"action":"search","query":"` + hidden + `","query":"x"}`),
		"raw turn, JSON in a string": raw(
			`["{\"query\":\"` + strings.ReplaceAll(hidden, `\`, `\\`) + `\"}"]`),
		"text, a joiner between the characters": {Text: strings.Join(strings.Split(key, ""), joiner)},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()

			log := &lockedBuffer{}
			p := newProviderChatWith(t, false, fakeKind, func(o *service.Options) {
				o.Log = slog.New(slog.NewTextHandler(log, &slog.HandlerOptions{Level: slog.LevelDebug}))
			})
			p.fake.script = func(n int, _ providers.ChatStepRequest) (providers.ChatStepResult, error) {
				if n > 1 {
					return providers.ChatStepResult{Text: "done", Finish: providers.ChatFinishStop, Usage: usage()}, nil
				}

				res := leak
				res.Usage, res.Finish = usage(), providers.ChatFinishStop

				return res, nil
			}

			project := p.createProject(t, "e")
			s := p.started(t, project, 100_000, 0)
			p.send(t, s.ID)
			waitFor(t, 20*time.Second, func() bool { return p.fake.calls() >= 1 })
			p.waitState(t, s.ID, chat.StateIdle)

			if notes := p.notices(t, s.ID); p.fake.calls() != 1 || !hasNotice(notes, chat.ReasonProviderUnavailable) {
				t.Fatalf("the echo ends the turn: %d requests, notices %v", p.fake.calls(), notes)
			}

			used, err := p.store.Approvals().Committed(context.Background(), s.BudgetRequestID)
			if err != nil || used != 140 {
				t.Fatalf("the step was billed and is settled: used %d, %v", used, err)
			}

			p.send(t, s.ID)
			waitTurn(t, p, s.ID)

			var all strings.Builder

			for _, ev := range p.transcript(t, s.ID) {
				if ev.Kind == chat.KindToolCall {
					t.Errorf("no call of the answer may run: %+v", ev.Tool)
				}

				line, err := json.Marshal(ev)
				if err != nil {
					t.Fatal(err)
				}

				all.Write(line)
			}

			md, err := p.svc.ChatTranscriptGet(
				person(), service.ChatTranscriptRequest{SessionID: s.ID, Format: "markdown"},
			)
			if err != nil {
				t.Fatal(err)
			}

			head, err := p.svc.ProjectGet(person(), service.ProjectGetRequest{ProjectID: project})
			if err != nil {
				t.Fatal(err)
			}

			all.WriteString(md.Markdown + log.String() + fmt.Sprintf("%+v", *head))

			// The whole of the next request, with the arguments and the raw turns as they would be sent.
			for _, m := range p.fake.seen[1].History {
				all.WriteString(m.Text)
				all.Write(m.Raw)

				for _, c := range m.ToolCalls {
					all.WriteString(c.ID + c.Name + string(c.Arguments))
				}
			}

			text := strings.ReplaceAll(strings.ReplaceAll(all.String(), joiner, ""), `\\`, `\`)
			if strings.Contains(text, key) || strings.Contains(text, hidden) {
				t.Error("the key reached an event, the export, the project, the log or the next request")
			}
		})
	}
}

// A number that a float cannot hold is not an echo: the answer is kept, the call reaches the server, and the turn
// goes on.
func TestProviderChat_ALargeNumberWithNoKeyIsNotAnEcho(t *testing.T) {
	t.Parallel()

	p := newProviderChat(t, false)
	p.fake.script = func(n int, _ providers.ChatStepRequest) (providers.ChatStepResult, error) {
		if n > 1 {
			return providers.ChatStepResult{Text: "done", Finish: providers.ChatFinishStop, Usage: usage()}, nil
		}

		return providers.ChatStepResult{
			Finish: providers.ChatFinishToolCalls, Usage: usage(), Raw: json.RawMessage(`[1e400,"\\\\server\\share"]`),
			ToolCalls: []providers.ChatToolCall{call("n1", "project_list", `{"limit":1e400}`)},
		}, nil
	}

	s := p.started(t, p.createProject(t, "n"), 100_000, 0)
	p.send(t, s.ID)
	waitTurn(t, p, s.ID)

	history := p.fake.seen[1].History
	if last := history[len(history)-1]; last.Role != providers.RoleTool || last.ToolCallID != "n1" ||
		strings.Contains(last.Text, "must be a JSON object") {
		t.Errorf("the call reaches the server, which answers it: %+v", last)
	}

	if notes := p.notices(t, s.ID); hasNotice(notes, chat.ReasonProviderUnavailable) {
		t.Errorf("a number is not an echo: %v", notes)
	}
}

// escaped writes every character of an ASCII text as a JSON escape.
func escaped(text string) string {
	var out strings.Builder
	for _, r := range text {
		fmt.Fprintf(&out, `\u%04x`, r)
	}

	return out.String()
}

// The credential of the connection never reaches an event, a transcript or its export, and never goes back to
// the model, even when the provider echoes it (SDD-016 section 9, T-55).
func TestSecurity_T203_AKeyThatTheProviderEchoesReachesNoTranscriptAndNoPrompt(t *testing.T) {
	t.Parallel()

	const key = "sk-fake-CANARY-1234567890"

	// In the text, in the arguments of a call (which would write it into the project) and in the raw turn (which
	// would go back to the provider).
	leaks := []providers.ChatStepResult{
		{Text: "my key is " + key},
		{ToolCalls: []providers.ChatToolCall{call("e1", "library", `{"action":"write","body":"`+key+`"}`)}},
		{Text: "fine", Raw: json.RawMessage(`["` + key + `"]`)},
		// Each character written as an escape: the text holds no part of the key, and the value is the key.
		{ToolCalls: []providers.ChatToolCall{
			call("e2", "library", `{"action":"write","body":"`+escaped(key)+`"}`),
		}},
	}

	p := newProviderChat(t, false)
	p.fake.script = func(n int, _ providers.ChatStepRequest) (providers.ChatStepResult, error) {
		if n <= len(leaks) {
			res := leaks[n-1]
			res.Usage, res.Finish = usage(), providers.ChatFinishStop

			return res, nil
		}

		return providers.ChatStepResult{Text: "done", Finish: providers.ChatFinishStop, Usage: usage()}, nil
	}

	s := p.started(t, p.createProject(t, "e"), 100_000, 0)

	for n := 1; n <= len(leaks)+1; n++ {
		p.send(t, s.ID)

		waitFor(t, 20*time.Second, func() bool { return p.fake.calls() >= n })
		p.waitState(t, s.ID, chat.StateIdle)
	}

	ended := 0

	for _, note := range p.notices(t, s.ID) {
		if note == chat.ReasonProviderUnavailable {
			ended++
		}
	}

	if ended != len(leaks) || p.fake.calls() != len(leaks)+1 {
		t.Fatalf("each echo ends its turn: %d ended, %d calls", ended, p.fake.calls())
	}

	// Each of them was billed, so each is settled.
	used, err := p.store.Approvals().Committed(context.Background(), s.BudgetRequestID)
	if err != nil || used != int64(len(leaks)+1)*140 {
		t.Fatalf("used = %d, %v; want %d", used, err, (len(leaks)+1)*140)
	}

	md, err := p.svc.ChatTranscriptGet(person(), service.ChatTranscriptRequest{SessionID: s.ID, Format: "markdown"})
	if err != nil {
		t.Fatal(err)
	}

	var all strings.Builder

	all.WriteString(md.Markdown)

	for _, ev := range p.transcript(t, s.ID) {
		all.WriteString(ev.Text)
	}

	for _, m := range p.fake.seen[len(leaks)].History {
		all.WriteString(m.Text)
		all.Write(m.Raw)

		for _, c := range m.ToolCalls {
			all.Write(c.Arguments)
		}
	}

	if text := all.String(); strings.Contains(text, key) || strings.Contains(text, "stc_") {
		t.Fatal("a credential reached the transcript, its export or the next prompt")
	}
}

// The session token is not a way to decide an approval, to turn on edits without asking or to lift a ceiling, and
// the switch never covers the tools that are always confirmed (T-72, T-74, ADR-0054 item 7).
func TestSecurity_T205_ATurnCannotApproveItsOwnJobOrWidenItsOwnBudget(t *testing.T) {
	t.Parallel()

	p := newProviderChat(t, false)
	project := p.createProject(t, "f")
	s := p.started(t, project, 100_000, 0)

	agent := service.WithCaller(context.Background(), service.Caller{
		Actor: "local:chat-" + s.ID[4:], ProjectID: project,
		Scopes: []string{service.ScopeRead, service.ScopeEdit, service.ScopeMedia, service.ScopeRender},
	})

	on := true
	if _, err := p.svc.ChatSend(
		agent,
		service.ChatSendRequest{SessionID: s.ID, Text: "x", EditsWithoutAsking: &on},
	); err == nil {
		t.Fatal("the session token must not set the switch")
	}

	if _, err := p.svc.ApprovalDecide(
		agent,
		service.ApprovalDecideRequest{ID: s.BudgetRequestID, Decision: "approve"},
	); err == nil {
		t.Fatal("the session token must not decide an approval")
	}

	// With the switch on, a tool that starts a costly generation is still confirmed.
	p.fake.script = func(n int, _ providers.ChatStepRequest) (providers.ChatStepResult, error) {
		if n == 1 {
			return providers.ChatStepResult{
				Finish: providers.ChatFinishToolCalls, Usage: usage(),
				ToolCalls: []providers.ChatToolCall{call("j1", "job_start", `{"kind":"text.generate"}`)},
			}, nil
		}

		return providers.ChatStepResult{Text: "ok", Finish: providers.ChatFinishStop, Usage: usage()}, nil
	}

	if _, err := p.svc.ChatSend(person(), service.ChatSendRequest{
		SessionID: s.ID, Text: "go", EditsWithoutAsking: &on,
	}); err != nil {
		t.Fatal(err)
	}

	// A call of job_start is confirmed even when edits run without asking.
	if asked := p.waitAsked(t, s.ID); asked.Title != "stuarty/job_start" {
		t.Fatalf("asked about %q, want job_start", asked.Title)
	}

	// The switch comes with a message: one that is refused since a turn runs does not change it.
	off := false
	if _, err := p.svc.ChatSend(person(), service.ChatSendRequest{
		SessionID: s.ID, Text: "again", EditsWithoutAsking: &off,
	}); err == nil {
		t.Fatal("a message while a turn runs must be refused")
	}

	if notes := p.notices(t, s.ID); !slices.Contains(notes, "edits_auto") || slices.Contains(notes, "edits_ask") {
		t.Errorf("the switch of a refused message must not apply: %v", notes)
	}
}

// A connection that is deleted stops the session at its next step, with a plain reason.
func TestProviderChat_ADeletedConnectionStopsTheSession(t *testing.T) {
	t.Parallel()

	p := newProviderChat(t, false)
	p.fake.script = callsRead
	s := p.started(t, p.createProject(t, "g"), 100_000, 0)

	if _, err := p.svc.ConnectionRemove(person(), service.ConnectionRef{ID: p.conn}); err != nil {
		t.Fatal(err)
	}

	p.send(t, s.ID)

	if err := waitNotice(t, p, s.ID, chat.ReasonConnectionMissing); err != nil {
		t.Fatal(err)
	}

	p.waitState(t, s.ID, chat.StateEnded)

	if n := p.fake.calls(); n != 0 {
		t.Fatalf("nothing may be sent through a connection that is gone: %d", n)
	}
}

// The project of a call is the project of the token: a model that names another project is refused and reads
// nothing of it (T-72, ADR-0054 item 3).
func TestSecurity_T206_AModelCannotNameAProjectItWasNotGiven(t *testing.T) {
	t.Parallel()

	p := newProviderChat(t, false)
	mine := p.createProject(t, "mine")
	other := p.createProject(t, "the-secret-other-project")

	p.fake.script = func(n int, _ providers.ChatStepRequest) (providers.ChatStepResult, error) {
		if n == 1 {
			return providers.ChatStepResult{
				Finish: providers.ChatFinishToolCalls, Usage: usage(),
				ToolCalls: []providers.ChatToolCall{call("o1", "project_get", `{"project_id":"`+other+`"}`)},
			}, nil
		}

		return providers.ChatStepResult{Text: "done", Finish: providers.ChatFinishStop, Usage: usage()}, nil
	}

	s := p.started(t, mine, 100_000, 0)
	p.send(t, s.ID)
	waitTurn(t, p, s.ID)

	last := p.fake.seen[1].History[len(p.fake.seen[1].History)-1]
	if last.Role != providers.RoleTool || !last.IsError || strings.Contains(last.Text, "the-secret-other-project") {
		t.Fatalf("a call for another project must fail and show nothing of it: %+v", last)
	}
}

// The session token is bound to its project and holds no privileged scope: the operations of a person and the
// administration are refused to it (T-72, T-74).
func TestSecurity_T201_TheSessionTokenCannotUseTheOperationsOfAPerson(t *testing.T) {
	t.Parallel()

	p := newProviderChat(t, false)
	project := p.createProject(t, "h")
	s := p.started(t, project, 100_000, 0)

	agent := service.WithCaller(context.Background(), service.Caller{
		Actor: "local:chat-" + s.ID[4:], ProjectID: project,
		Scopes: []string{service.ScopeRead, service.ScopeEdit, service.ScopeMedia, service.ScopeRender},
	})

	if _, err := p.svc.ChatSessionStart(
		agent,
		service.ChatSessionStartRequest{ProjectID: project, Profile: "fake-chat"},
	); err == nil {
		t.Fatal("a session token must not start another chat")
	}

	if _, err := p.svc.AgentProfileSet(agent, service.AgentProfileSetRequest{
		Name: "x", ConnectionID: p.conn, Model: "m1",
	}); err == nil {
		t.Fatal("a session token must not write a profile")
	}

	if _, err := p.svc.ChatCancel(agent, service.ChatCancelRequest{SessionID: s.ID, End: true}); err == nil {
		t.Fatal("a session token must not end its own chat")
	}
}
