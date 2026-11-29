package httpapi_test

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/AlexGalhardo/stuarty/core/chat"
	"github.com/AlexGalhardo/stuarty/core/command"
	"github.com/AlexGalhardo/stuarty/core/provider"
	"github.com/AlexGalhardo/stuarty/service"
	"github.com/AlexGalhardo/stuarty/service/agenthost"
	"github.com/AlexGalhardo/stuarty/service/approval"
	"github.com/AlexGalhardo/stuarty/service/connections"
	"github.com/AlexGalhardo/stuarty/service/connections/oauth"
	"github.com/AlexGalhardo/stuarty/service/providers"
	"github.com/AlexGalhardo/stuarty/service/vault"
)

// Epic 107 (ADR-0054): the whole product around a provider chat session, with a fake provider that follows a
// script. Nothing here reaches a real provider: the adapters of OpenRouter, Anthropic and OpenAI have their own
// contract tests over fixtures built from the documented formats.

const fakeKind = "faketools"

// fakeChat is a provider that answers each step from a script and records what it was sent.
type fakeChat struct {
	// kind is the id of the provider it stands for, fakeKind when empty.
	kind   string
	mu     sync.Mutex
	script func(n int, req providers.ChatStepRequest) (providers.ChatStepResult, error)
	// gate, when set, runs before the script: a test blocks the request here.
	gate func(ctx context.Context) error
	seen []providers.ChatStepRequest
}

func (f *fakeChat) id() string {
	if f.kind != "" {
		return f.kind
	}

	return fakeKind
}

func (f *fakeChat) Descriptor() providers.Descriptor {
	return providers.Descriptor{
		ID: f.id(), Name: "Fake tools", Capabilities: []string{provider.CapabilityChat},
		CredentialKinds: []string{provider.CredentialAPIKey}, DefaultEndpoint: "http://127.0.0.1:9/v1",
		DocsURL: "https://example.invalid/keys",
	}
}

func (f *fakeChat) Models(context.Context, connections.Credential) ([]providers.Model, error) {
	return []providers.Model{
		{ID: "m1", Name: "m1", ContextTokens: 60_000}, {ID: "plain", Name: "plain", NoTools: true},
	}, nil
}

func (f *fakeChat) Framing() int { return 0 }

func (f *fakeChat) ChatStep(
	ctx context.Context, _ connections.Credential, req providers.ChatStepRequest,
) (providers.ChatStepResult, error) {
	f.mu.Lock()
	f.seen = append(f.seen, req)
	n, gate, script := len(f.seen), f.gate, f.script
	f.mu.Unlock()

	if gate != nil {
		if err := gate(ctx); err != nil {
			return providers.ChatStepResult{}, err
		}
	}

	return script(n, req)
}

func (f *fakeChat) calls() int {
	f.mu.Lock()
	defer f.mu.Unlock()

	return len(f.seen)
}

type providerChat struct {
	*chatHarness
	fake  *fakeChat
	conn  string
	conns *connections.Manager
}

func person() context.Context {
	return service.WithCaller(context.Background(), service.Caller{
		Actor: "local:ui", Scopes: service.AllScopes, Browser: true,
	})
}

func newProviderChat(t *testing.T, network bool) *providerChat {
	t.Helper()

	return newProviderChatOf(t, network, fakeKind)
}

// newProviderChatOf is newProviderChat with a fake that stands for the provider kind.
func newProviderChatOf(t *testing.T, network bool, kind string) *providerChat {
	t.Helper()

	p := &providerChat{fake: &fakeChat{kind: kind}}

	p.chatHarness = newChatHarness(t, func(o *service.Options) {
		m := connections.NewManager(connections.Options{
			Store: o.Store.Connections(), Now: time.Now,
			Vault: vault.Open(filepath.Join(o.Workspace, "vault.json"), vault.NewMemoryProvider(nil)),
		})
		reg := providers.NewRegistry(
			m,
			providers.NewPriceBook(filepath.Join(o.Workspace, "providers", providers.PriceFile)),
			time.Now,
		)

		if err := reg.Register(p.fake); err != nil {
			t.Fatal(err)
		}

		m.SetRefresher(oauth.NewRefresher(nil, time.Now))

		o.Connections, o.Providers, p.conns = m, reg, m

		if network {
			o.Doctor.Mode = service.ModeNetwork
		}
	})

	conn, err := p.svc.ConnectionCreate(person(), service.ConnectionCreateRequest{
		Kind: kind, Label: "fake", Endpoint: "http://127.0.0.1:9/v1", Accepts: []string{"text"},
		Secret: "sk-fake-CANARY-1234567890",
	})
	if err != nil {
		t.Fatal(err)
	}

	p.conn = conn.ID

	in, out := int64(1_000_000), int64(2_000_000)
	if _, err := p.svc.ProviderPriceSet(person(), service.ProviderPriceSetRequest{
		Provider: kind, Model: "m1", Currency: "USD", InputMicrosPerMTok: &in, OutputMicrosPerMTok: &out,
	}); err != nil {
		t.Fatal(err)
	}

	return p
}

func (p *providerChat) profile(t *testing.T) error {
	t.Helper()

	_, err := p.svc.AgentProfileSet(person(), service.AgentProfileSetRequest{
		Name: "fake-chat", ConnectionID: p.conn, Model: "m1",
	})

	return err
}

func call(id, name, args string) providers.ChatToolCall {
	return providers.ChatToolCall{ID: id, Name: name, Arguments: json.RawMessage(args)}
}

func usage() provider.Usage { return provider.Usage{InputTokens: 100, OutputTokens: 20} }

// approve decides the budget request of a session as a person.
func (p *providerChat) approve(t *testing.T, session *service.ChatSession) {
	t.Helper()

	if _, err := p.svc.ApprovalDecide(person(), service.ApprovalDecideRequest{
		ID: session.BudgetRequestID, Decision: "approve",
	}); err != nil {
		t.Fatal(err)
	}
}

func (p *providerChat) waitState(t *testing.T, id string, want chat.State) {
	t.Helper()

	reached := false

	defer func() {
		if !reached {
			t.Logf("the session did not reach %s; events %v", want, p.said(t, id))
		}
	}()

	waitFor(t, 20*time.Second, func() bool {
		s, err := p.svc.ChatSessionGet(person(), service.ChatRef{SessionID: id})
		reached = err == nil && s.State == want

		return reached
	})
}

// said is the transcript in a line per event, for the message of a failure.
func (p *providerChat) said(t *testing.T, id string) []string {
	t.Helper()

	var out []string
	for _, ev := range p.transcript(t, id) {
		out = append(out, string(ev.Kind)+":"+ev.Text)
	}

	return out
}

func (p *providerChat) transcript(t *testing.T, id string) []chat.Event {
	t.Helper()

	r, err := p.svc.ChatTranscriptGet(person(), service.ChatTranscriptRequest{SessionID: id, After: 0})
	if err != nil {
		t.Fatal(err)
	}

	return r.Events
}

// A provider session sends nothing before its budget is approved, then runs the tools through Stuarty's own MCP
// endpoint, settles each step in the ledger, and stays inside the budget (ADR-0054, SDD-015 section 12).
func TestProviderChat_NothingIsSentBeforeTheBudgetIsApprovedThenTheToolsRun(t *testing.T) {
	t.Parallel()

	p := newProviderChat(t, false)
	project := p.createProject(t, "demo")

	p.fake.script = func(n int, _ providers.ChatStepRequest) (providers.ChatStepResult, error) {
		if n == 1 {
			return providers.ChatStepResult{
				Text: "Let me read it.", Finish: providers.ChatFinishToolCalls, Usage: usage(),
				ToolCalls: []providers.ChatToolCall{call("call_1", "project_get", `{"project_id":"`+project+`"}`)},
			}, nil
		}

		return providers.ChatStepResult{Text: "It is read.", Finish: providers.ChatFinishStop, Usage: usage()}, nil
	}

	if err := p.profile(t); err != nil {
		t.Fatal(err)
	}

	s, err := p.svc.ChatSessionStart(person(), service.ChatSessionStartRequest{
		ProjectID: project, Profile: "fake-chat", BudgetMicros: 50_000,
	})
	if err != nil {
		t.Fatal(err)
	}

	if s.State != chat.StateStarting || s.Mode != chat.ModeAPIKey || s.BudgetMicros != 50_000 ||
		s.BudgetRequestID == "" {
		t.Fatalf("session = %+v, want starting in api_key mode with a budget request", s)
	}

	if _, err := p.svc.ChatSend(person(), service.ChatSendRequest{SessionID: s.ID, Text: "hello"}); err == nil {
		t.Fatal("a message before the budget is approved must be refused")
	}

	if n := p.fake.calls(); n != 0 {
		t.Fatalf("the provider was called %d times before the approval", n)
	}

	p.approve(t, s)
	p.waitState(t, s.ID, chat.StateIdle)

	if _, err := p.svc.ChatSend(
		person(),
		service.ChatSendRequest{SessionID: s.ID, Text: "read the project"},
	); err != nil {
		t.Fatal(err)
	}

	waitTurn(t, p, s.ID)

	if n := p.fake.calls(); n != 2 {
		t.Fatalf("the provider was called %d times, want 2 steps", n)
	}

	var tool *chat.Tool

	for _, ev := range p.transcript(t, s.ID) {
		if ev.Kind == chat.KindToolCall && ev.Tool.Status == chat.ToolCompleted {
			tool = ev.Tool
		}
	}

	if tool == nil || !strings.Contains(tool.Output, "demo") {
		t.Fatalf("the tool of Stuarty ran through the MCP endpoint and read the project: %+v", tool)
	}

	// The second request carries the result of the tool as a tool message, never as an instruction.
	second := p.fake.seen[1].History
	if last := second[len(second)-1]; last.Role != providers.RoleTool || last.ToolCallID != "call_1" {
		t.Fatalf("the result of the call goes back as a tool message: %+v", last)
	}

	got, err := p.svc.ChatSessionGet(person(), service.ChatRef{SessionID: s.ID})
	if err != nil {
		t.Fatal(err)
	}

	// Two steps of 100 input and 20 output tokens at 1 and 2 units per million: 140 micros each.
	if got.BudgetLeftMicros != 50_000-2*140 {
		t.Fatalf("budget left = %d, want %d", got.BudgetLeftMicros, 50_000-2*140)
	}
}

func waitTurn(t *testing.T, p *providerChat, id string) {
	t.Helper()

	const steps = 2

	defer func() {
		if n := p.fake.calls(); n < steps {
			t.Logf("the model was asked %d times, want %d; events %v", n, steps, p.said(t, id))
		}
	}()

	waitFor(t, 20*time.Second, func() bool { return p.fake.calls() >= steps })
	p.waitState(t, id, chat.StateIdle)
}

// A call that is not a read waits for the person in the panel, decided by the server from the catalogue and not
// by what the model says; a refused call never runs and the model is told so.
func TestSecurity_T200_ACallThatChangesSomethingWaitsForThePersonWhateverTheModelSays(t *testing.T) {
	t.Parallel()

	p := newProviderChat(t, false)
	project := p.createProject(t, "demo")

	p.fake.script = func(n int, _ providers.ChatStepRequest) (providers.ChatStepResult, error) {
		if n == 1 {
			// The model calls the tool that edits, and claims in its text that it only reads.
			return providers.ChatStepResult{
				Text: "This only reads.", Finish: providers.ChatFinishToolCalls, Usage: usage(),
				ToolCalls: []providers.ChatToolCall{call("c1", "project_trash", `{"project_id":"`+project+`"}`)},
			}, nil
		}

		return providers.ChatStepResult{Text: "Understood.", Finish: providers.ChatFinishStop, Usage: usage()}, nil
	}

	if err := p.profile(t); err != nil {
		t.Fatal(err)
	}

	s, err := p.svc.ChatSessionStart(person(), service.ChatSessionStartRequest{
		ProjectID: project, Profile: "fake-chat", BudgetMicros: 50_000,
	})
	if err != nil {
		t.Fatal(err)
	}

	p.approve(t, s)
	p.waitState(t, s.ID, chat.StateIdle)

	if _, err := p.svc.ChatSend(person(), service.ChatSendRequest{SessionID: s.ID, Text: "go"}); err != nil {
		t.Fatal(err)
	}

	req := p.waitAsked(t, s.ID).RequestID

	if _, err := p.svc.ChatAnswerPermission(person(), service.ChatAnswerRequest{
		SessionID: s.ID, RequestID: req, Answer: string(chat.AnswerReject),
	}); err != nil {
		t.Fatal(err)
	}

	waitTurn(t, p, s.ID)

	history := p.fake.seen[1].History
	if last := history[len(history)-1]; last.Role != providers.RoleTool || !last.IsError ||
		!strings.Contains(last.Text, "did not allow") {
		t.Fatalf("the model is told the call was not allowed: %+v", last)
	}

	// The project is still there: the refused call never ran.
	if head, gerr := p.svc.ProjectGet(
		person(),
		service.ProjectGetRequest{ProjectID: project},
	); gerr != nil ||
		head == nil {
		t.Fatalf("the project must be untouched: %v", gerr)
	}
}

// A server on a network refuses a provider chat in the service, not only on the screen (D-164 question 8).
func TestSecurity_T207_ANetworkServerRefusesAProviderChat(t *testing.T) {
	t.Parallel()

	p := newProviderChat(t, true)

	err := p.profile(t)

	var se *service.Error
	if !errors.As(err, &se) || se.Code != service.CodeAgentUnavailable || se.Details["reason"] != chat.ReasonLocalOnly {
		t.Fatalf("the profile of a provider session on a network server must be refused as local_only: %v", err)
	}

	// A profile written before the workspace went to a network does not start either, and nothing is offered.
	if err := p.store.Chat().ProfileSet(context.Background(), agenthost.Profile{
		Name: "fake-chat", Args: []string{}, Mode: chat.ModeAPIKey, ConnectionID: p.conn, Model: "m1",
		CreatedAt: time.Now(), UpdatedAt: time.Now(),
	}); err != nil {
		t.Fatal(err)
	}

	_, err = p.svc.ChatSessionStart(person(), service.ChatSessionStartRequest{
		ProjectID: p.createProject(t, "net"), Profile: "fake-chat",
	})
	if !errors.As(err, &se) || se.Details["reason"] != chat.ReasonLocalOnly {
		t.Errorf("a session on a network server = %v, want local_only", err)
	}

	if got := p.offered(t); len(got) != 0 {
		t.Errorf("a network server offers no connection for a chat: %v", got)
	}
}

// offered is the connections the service says a chat may use.
func (p *providerChat) offered(t *testing.T) []string {
	t.Helper()

	list, err := p.svc.ProviderList(person(), service.ProviderListRequest{})
	if err != nil {
		t.Fatal(err)
	}

	var out []string
	for i := range list.Providers {
		out = append(out, list.Providers[i].ChatConnections...)
	}

	return out
}

// The whole refusal of a ChatGPT sign-in, with the credential of one in the vault: it is not offered, a profile over
// it is refused, and a profile and a session made while the connection had a key stop when it becomes a sign-in. The
// sign-in of OpenRouter runs a chat, in the mode its credential has when the session starts (D-164 question 4).
func TestSecurity_T207_AStoredChatGPTSignInIsNeitherOfferedNorRun(t *testing.T) {
	t.Parallel()

	signIn := func(p *providerChat, kind string) {
		raw, err := json.Marshal(oauth.Envelope{
			Format: oauth.EnvelopeFormat, Version: 1, Provider: kind, AccessToken: "tok-CANARY-abcdefgh",
		})
		if err != nil {
			t.Fatal(err)
		}

		if err := p.conns.UpdateSecret(context.Background(), p.conn, func([]byte) ([]byte, error) {
			return raw, nil
		}); err != nil {
			t.Fatal(err)
		}
	}
	reason := func(err error) any {
		var se *service.Error
		if !errors.As(err, &se) {
			return err
		}

		return se.Details["reason"]
	}

	p := newProviderChatOf(t, false, "openai")
	if got := p.offered(t); len(got) != 1 || got[0] != p.conn {
		t.Fatalf("a key of OpenAI is offered: %v", got)
	}

	s := p.started(t, p.createProject(t, "gpt"), 100_000, 0)
	signIn(p, "openai")

	if got := p.offered(t); len(got) != 0 {
		t.Errorf("a ChatGPT sign-in must not be offered: %v", got)
	}

	if err := p.profile(t); reason(err) != chat.ReasonSignInNotSupported {
		t.Errorf("a profile over a ChatGPT sign-in = %v", reason(err))
	}

	if _, err := p.svc.ChatSessionStart(person(), service.ChatSessionStartRequest{
		ProjectID: p.createProject(t, "gpt2"), Profile: "fake-chat",
	}); reason(err) != chat.ReasonSignInNotSupported {
		t.Errorf("a session over a ChatGPT sign-in = %v", reason(err))
	}

	p.send(t, s.ID)

	if err := waitNotice(t, p, s.ID, chat.ReasonSignInNotSupported); err != nil || p.fake.calls() != 0 {
		t.Errorf("nothing may be sent with the plan token: %v, %d calls", err, p.fake.calls())
	}

	if used, err := p.store.Approvals().Committed(context.Background(), s.BudgetRequestID); err != nil || used != 0 {
		t.Errorf("a step that was never sent is released: used %d, %v", used, err)
	}

	r := newProviderChatOf(t, false, "openrouter")
	if err := r.profile(t); err != nil {
		t.Fatal(err)
	}

	signIn(r, "openrouter")

	got, err := r.svc.ChatSessionStart(person(), service.ChatSessionStartRequest{
		ProjectID: r.createProject(t, "or"), Profile: "fake-chat",
	})
	if err != nil || got.Mode != chat.ModeOAuth || len(r.offered(t)) != 1 {
		t.Fatalf("a session over an OpenRouter sign-in = %+v, %v", got, err)
	}
}

// A model its catalogue says takes no tools is refused when the profile is written, and nothing is asked of it.
func TestProviderChat_AModelWithNoToolsIsRefused(t *testing.T) {
	t.Parallel()

	p := newProviderChat(t, false)

	var se *service.Error
	if _, err := p.svc.AgentProfileSet(person(), service.AgentProfileSetRequest{
		Name: "plain", ConnectionID: p.conn, Model: "plain",
	}); !errors.As(err, &se) || se.Details["reason"] != chat.ReasonModelNoTools {
		t.Errorf("a model with no tools = %v, want model_no_tools", err)
	}
}

// A session that ends before its budget was decided takes its request out of Approvals, also when the server stopped
// in between (SDD-015 section 12).
func TestProviderChat_AnEndedSessionLeavesNoBudgetRequestWaiting(t *testing.T) {
	t.Parallel()

	p := newProviderChat(t, false)
	if err := p.profile(t); err != nil {
		t.Fatal(err)
	}

	s, err := p.svc.ChatSessionStart(person(), service.ChatSessionStartRequest{
		ProjectID: p.createProject(t, "gone"), Profile: "fake-chat",
	})
	if err != nil {
		t.Fatal(err)
	}

	if _, err := p.svc.ChatCancel(person(), service.ChatCancelRequest{SessionID: s.ID, End: true}); err != nil {
		t.Fatal(err)
	}

	row, err := p.store.Approvals().GetRequest(context.Background(), s.BudgetRequestID)
	if err != nil || row.State != approval.StateRejected {
		t.Fatalf("the request of an ended session = %q, %v; want rejected", row.State, err)
	}

	if strings.Contains(row.Summary, "micros") || !strings.Contains(row.Summary, "1.000000 USD") {
		t.Errorf("the person reads an amount of money: %q", row.Summary)
	}

	// Rejecting a request ends its session, with no withdrawal on top of the decision of the person.
	again, err := p.svc.ChatSessionStart(person(), service.ChatSessionStartRequest{
		ProjectID: s.ProjectID, Profile: "fake-chat",
	})
	if err != nil {
		t.Fatal(err)
	}

	if _, err := p.svc.ApprovalDecide(person(), service.ApprovalDecideRequest{
		ID: again.BudgetRequestID, Decision: "reject",
	}); err != nil {
		t.Fatal(err)
	}

	p.waitState(t, again.ID, chat.StateEnded)

	row, err = p.store.Approvals().GetRequest(context.Background(), again.BudgetRequestID)
	if err != nil || row.DecidedBy != "local:ui" {
		t.Errorf("the decision of the person stays: %+v, %v", row, err)
	}
}

// What does not fit the context of the model is left out, oldest result first, and only of what is sent (SDD-017
// section 14.3): a conversation of more than 60,000 tokens goes on.
func TestProviderChat_OldResultsAreDroppedToFitTheContext(t *testing.T) {
	t.Parallel()

	p := newProviderChat(t, false)
	if _, err := p.svc.ProviderModels(person(), service.ProviderModelsRequest{ConnectionID: p.conn}); err != nil {
		t.Fatal(err)
	}

	const steps = 9

	p.fake.script = func(n int, _ providers.ChatStepRequest) (providers.ChatStepResult, error) {
		if n > steps {
			return providers.ChatStepResult{Text: "done", Finish: providers.ChatFinishStop, Usage: usage()}, nil
		}

		return providers.ChatStepResult{
			Finish: providers.ChatFinishToolCalls, Usage: usage(),
			ToolCalls: []providers.ChatToolCall{call(fmt.Sprintf("h%d", n), "command_help", `{}`)},
			Raw:       json.RawMessage(`"` + strings.Repeat("x", 18_000) + `"`),
		}, nil
	}

	s := p.started(t, p.createProject(t, "long"), 10_000_000, 0)
	p.send(t, s.ID)

	waitFor(t, 30*time.Second, func() bool {
		return p.fake.calls() > steps || hasNotice(p.notices(t, s.ID), chat.ReasonContextFull)
	})
	p.waitState(t, s.ID, chat.StateIdle)

	dropped, kept := 0, 0

	for _, req := range p.fake.seen {
		for i, m := range req.History {
			switch {
			case m.Role != providers.RoleTool:
			case m.Text == chat.DroppedResult:
				dropped++

				if i == len(req.History)-1 {
					t.Error("the newest result must never be dropped")
				}
			default:
				kept++
			}
		}
	}

	if dropped == 0 || kept == 0 {
		t.Fatalf("dropped %d and kept %d results in %d steps: %v", dropped, kept, p.fake.calls(), p.notices(t, s.ID))
	}
}

// The daily limit of a rule for chats counts what the steps of the chats spent: past it, a person decides.
func TestProviderChat_TheDailyLimitOfARuleCountsTheSteps(t *testing.T) {
	t.Parallel()

	p := newProviderChat(t, false)
	p.fake.script = func(int, providers.ChatStepRequest) (providers.ChatStepResult, error) {
		// 60,000 micros at the price of the test.
		return providers.ChatStepResult{
			Text: "ok", Finish: providers.ChatFinishStop, Usage: provider.Usage{InputTokens: 60_000},
		}, nil
	}

	item, day := int64(100_000), int64(120_000)
	if _, err := p.svc.ApprovalRuleSet(person(), service.ApprovalRuleSetRequest{
		Kind: service.KindChatSession, Currency: "USD", PerItemMicros: &item, PerDayMicros: &day,
	}); err != nil {
		t.Fatal(err)
	}

	if err := p.profile(t); err != nil {
		t.Fatal(err)
	}

	start := func(name string) *service.ChatSession {
		s, err := p.svc.ChatSessionStart(person(), service.ChatSessionStartRequest{
			ProjectID: p.createProject(t, name), Profile: "fake-chat", BudgetMicros: 100_000,
		})
		if err != nil {
			t.Fatal(err)
		}

		return s
	}

	first := start("first")
	if first.State != chat.StateIdle {
		t.Fatalf("the rule opens the first chat: %s", first.State)
	}

	p.send(t, first.ID)
	waitFor(t, 20*time.Second, func() bool {
		used, err := p.store.Approvals().Committed(context.Background(), first.BudgetRequestID)

		return err == nil && used == 60_000
	})

	if second := start("second"); second.State != chat.StateStarting {
		t.Fatalf("60000 spent and 100000 asked pass a limit of 120000: the chat must wait, got %s", second.State)
	}
}

// A negative budget or number of steps is refused; only 0 is the default.
func TestProviderChat_ANegativeBudgetOrStepsIsRefused(t *testing.T) {
	t.Parallel()

	p := newProviderChat(t, false)
	if err := p.profile(t); err != nil {
		t.Fatal(err)
	}

	project := p.createProject(t, "neg")

	for _, req := range []service.ChatSessionStartRequest{{BudgetMicros: -1}, {MaxSteps: -1}} {
		req.ProjectID, req.Profile = project, "fake-chat"

		var se *service.Error
		if _, err := p.svc.ChatSessionStart(person(), req); !errors.As(err, &se) ||
			se.Code != command.CodeValidation {
			t.Errorf("%+v = %v, want E_VALIDATION", req, err)
		}
	}
}

// The model is not allowed to name a project, a tool or arguments the session was not given.
func TestSecurity_T204_AForgedOrMismatchedToolCallNeverRuns(t *testing.T) {
	t.Parallel()

	p := newProviderChat(t, false)
	project := p.createProject(t, "demo")

	p.fake.script = func(n int, _ providers.ChatStepRequest) (providers.ChatStepResult, error) {
		if n == 1 {
			return providers.ChatStepResult{
				Finish: providers.ChatFinishToolCalls, Usage: usage(),
				ToolCalls: []providers.ChatToolCall{
					call("a", "a_tool_that_does_not_exist", `{}`),
					call("b", "project_get", `["not","an","object"]`),
					call("c", "project_get", `{"project_id":"prj_aaaaaaaaaa"}`),
				},
			}, nil
		}

		return providers.ChatStepResult{Text: "done", Finish: providers.ChatFinishStop, Usage: usage()}, nil
	}

	if err := p.profile(t); err != nil {
		t.Fatal(err)
	}

	s, err := p.svc.ChatSessionStart(person(), service.ChatSessionStartRequest{
		ProjectID: project, Profile: "fake-chat", BudgetMicros: 50_000,
	})
	if err != nil {
		t.Fatal(err)
	}

	p.approve(t, s)
	p.waitState(t, s.ID, chat.StateIdle)

	if _, err := p.svc.ChatSend(person(), service.ChatSendRequest{SessionID: s.ID, Text: "go"}); err != nil {
		t.Fatal(err)
	}

	waitTurn(t, p, s.ID)

	history := p.fake.seen[1].History

	results := 0

	for _, m := range history {
		if m.Role == providers.RoleTool {
			results++

			if !m.IsError {
				t.Errorf("every one of these calls must fail, got %+v", m)
			}
		}
	}

	if results != 3 {
		t.Fatalf("each call gets a result, got %d", results)
	}
}
