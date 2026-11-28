package httpapi_test

import (
	"context"
	"encoding/json"
	"errors"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/AlexGalhardo/stuarty/core/chat"
	"github.com/AlexGalhardo/stuarty/core/provider"
	"github.com/AlexGalhardo/stuarty/service"
	"github.com/AlexGalhardo/stuarty/service/connections"
	"github.com/AlexGalhardo/stuarty/service/providers"
	"github.com/AlexGalhardo/stuarty/service/vault"
)

// Epic 107 (ADR-0054): the whole product around a provider chat session, with a fake provider that follows a
// script. Nothing here reaches a real provider: the adapters of OpenRouter, Anthropic and OpenAI have their own
// contract tests over fixtures built from the documented formats.

const fakeKind = "faketools"

// fakeChat is a provider that answers each step from a script and records what it was sent.
type fakeChat struct {
	mu     sync.Mutex
	script func(n int, req providers.ChatStepRequest) (providers.ChatStepResult, error)
	// gate, when set, runs before the script: a test blocks the request here.
	gate func(ctx context.Context) error
	seen []providers.ChatStepRequest
}

func (f *fakeChat) Descriptor() providers.Descriptor {
	return providers.Descriptor{
		ID: fakeKind, Name: "Fake tools", Capabilities: []string{provider.CapabilityChat},
		CredentialKinds: []string{provider.CredentialAPIKey}, DefaultEndpoint: "http://127.0.0.1:9/v1",
		DocsURL: "https://example.invalid/keys",
	}
}

func (f *fakeChat) Models(context.Context, connections.Credential) ([]providers.Model, error) {
	return []providers.Model{{ID: "m1", Name: "m1"}}, nil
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
	fake *fakeChat
	conn string
}

func person() context.Context {
	return service.WithCaller(context.Background(), service.Caller{
		Actor: "local:ui", Scopes: service.AllScopes, Browser: true,
	})
}

func newProviderChat(t *testing.T, network bool) *providerChat {
	t.Helper()

	p := &providerChat{fake: &fakeChat{}}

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

		o.Connections, o.Providers = m, reg

		if network {
			o.Doctor.Mode = service.ModeNetwork
		}
	})

	conn, err := p.svc.ConnectionCreate(person(), service.ConnectionCreateRequest{
		Kind: fakeKind, Label: "fake", Endpoint: "http://127.0.0.1:9/v1", Accepts: []string{"text"},
		Secret: "sk-fake-CANARY-1234567890",
	})
	if err != nil {
		t.Fatal(err)
	}

	p.conn = conn.ID

	in, out := int64(1_000_000), int64(2_000_000)
	if _, err := p.svc.ProviderPriceSet(person(), service.ProviderPriceSetRequest{
		Provider: fakeKind, Model: "m1", Currency: "USD", InputMicrosPerMTok: &in, OutputMicrosPerMTok: &out,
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

	deadline := time.Now().Add(20 * time.Second)

	for time.Now().Before(deadline) {
		s, err := p.svc.ChatSessionGet(person(), service.ChatRef{SessionID: id})
		if err == nil && s.State == want {
			return
		}

		time.Sleep(20 * time.Millisecond)
	}

	var seen []string
	for _, ev := range p.transcript(t, id) {
		seen = append(seen, string(ev.Kind)+":"+ev.Text)
	}

	t.Fatalf("the session did not reach %s; events %v", want, seen)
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

	deadline := time.Now().Add(20 * time.Second)

	for time.Now().Before(deadline) {
		if p.fake.calls() >= steps {
			p.waitState(t, id, chat.StateIdle)

			return
		}

		time.Sleep(20 * time.Millisecond)
	}

	var notes []string
	for _, ev := range p.transcript(t, id) {
		if ev.Kind == chat.KindNotice {
			notes = append(notes, ev.Text)
		}
	}

	t.Fatalf("the model was asked %d times, want %d; notices %v", p.fake.calls(), steps, notes)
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

	var req string

	for deadline := time.Now().Add(20 * time.Second); req == "" && time.Now().Before(deadline); {
		for _, ev := range p.transcript(t, s.ID) {
			if ev.Kind == chat.KindPermissionAsked {
				req = ev.Permission.RequestID
			}
		}

		time.Sleep(20 * time.Millisecond)
	}

	if req == "" {
		t.Fatal("no permission request was asked")
	}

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
