package service

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"slices"
	"time"

	core "github.com/AlexGalhardo/stuarty/core/approval"
	"github.com/AlexGalhardo/stuarty/core/chat"
	"github.com/AlexGalhardo/stuarty/core/command"
	"github.com/AlexGalhardo/stuarty/core/provider"
	"github.com/AlexGalhardo/stuarty/service/agenthost"
	"github.com/AlexGalhardo/stuarty/service/approval"
	"github.com/AlexGalhardo/stuarty/service/connections"
	"github.com/AlexGalhardo/stuarty/service/connections/oauth"
	"github.com/AlexGalhardo/stuarty/service/providers"
)

// This file is where a provider chat session meets the rest of the service (ADR-0054, SDD-017 section 14): the
// profile that names a connection and a model, the start with its budget, and the gateway through which the
// runner of service/agenthost makes each model request.

const (
	// defaultChatBudgetMicros is the budget a session is started with when the person names none: one unit of the
	// currency of the price of its model, shown before it is made.
	defaultChatBudgetMicros int64 = 1_000_000
	// chatStepTimeout is how long one model request may take.
	chatStepTimeout = 3 * time.Minute
)

func providerSessionRefused(reason, msg, hint string) *Error {
	return newError(CodeAgentUnavailable, "%s", msg).withDetail("reason", reason).withHint("%s", hint)
}

// refuseNetwork is the refusal of every provider session on a server shared on a network (D-164): it is the
// service that refuses, so hiding the screen is not what protects.
func (s *svc) refuseNetwork() error {
	if !s.network {
		return nil
	}

	return providerSessionRefused(chat.ReasonLocalOnly,
		"a chat on a connected provider is offered only when Stuarty runs on your own machine.",
		"use the local agent of the server, or open Stuarty on your own machine")
}

// providerMode reads the mode a connection gives a session: the credential kind, from the vault, inside the
// gate. A connection made by Sign in with ChatGPT is refused (D-164 question 4).
func (s *svc) providerMode(ctx context.Context, connectionID string) (chat.Mode, connections.Connection, error) {
	conn, err := s.conns.Get(ctx, connectionID)
	if err != nil {
		return "", conn, providerSessionRefused(chat.ReasonConnectionMissing,
			"the connection of this agent does not exist.", "choose another on the Connections page")
	}

	if _, ok := s.providers.Chat(conn.Kind); !ok {
		return "", conn, providerSessionRefused(chat.ReasonModelNoTools,
			"this provider cannot run a chat with Stuarty's tools.", "choose OpenAI, OpenRouter or Claude")
	}

	// What is stored decides first, as in the list of the Connections page, so both give the same reason and a
	// sign-in that is refused anyway is not renewed.
	if reason := s.storedChatRefusal(ctx, conn.Kind, connectionID); reason != "" {
		return "", conn, credentialRefused(reason)
	}

	signedIn := false

	if err := s.conns.With(ctx, connectionID, func(c connections.Credential) error {
		signedIn = c.SignedIn

		return nil
	}); err != nil {
		if errors.Is(err, connections.ErrNeedsSignIn) {
			return "", conn, credentialRefused(chat.ReasonNeedsSignIn)
		}

		return "", conn, credentialRefused(chat.ReasonConnectionMissing)
	}

	// The sign-in may have changed between the two reads.
	if refusesChat(conn.Kind, signedIn) {
		return "", conn, credentialRefused(chat.ReasonSignInNotSupported)
	}

	kind := string(chat.ModeAPIKey)
	if signedIn {
		kind = string(chat.ModeOAuth)
	}

	mode, _ := chat.ModeOfCredential(kind)

	return mode, conn, nil
}

// refusesChat reports whether a connection cannot run a chat whatever else is true: one made by Sign in with
// ChatGPT (D-164 question 4). The pages of the provider say nothing of tool use with a plan token (SDD-016 section
// 12.1), so the service refuses it, and the screen does not offer it.
func refusesChat(kind string, signedIn bool) bool { return signedIn && kind == "openai" }

// credentialRefused is the refusal of a connection for its credential, by its reason.
func credentialRefused(reason string) error {
	switch reason {
	case chat.ReasonNeedsSignIn:
		return providerSessionRefused(reason,
			"the sign-in of this connection must be done again.", "sign in again on the Connections page")
	case chat.ReasonSignInNotSupported:
		return providerSessionRefused(reason,
			"Sign in with ChatGPT cannot run a chat with Stuarty's tools.",
			"connect OpenAI with an API key, or use OpenRouter")
	}

	return providerSessionRefused(chat.ReasonConnectionMissing,
		"the credential of this connection cannot be read.", "connect it again on the Connections page")
}

// storedChatRefusal is the reason the stored credential of a connection cannot run a chat, or empty. It reads the
// vault as it is, so it renews nothing and opens no connection.
func (s *svc) storedChatRefusal(ctx context.Context, kind, connectionID string) string {
	var (
		env      oauth.Envelope
		signedIn bool
	)

	err := s.conns.WithStored(ctx, connectionID, chatStepTimeout, func(c connections.Credential) error {
		env, signedIn = oauth.ParseEnvelope(c.Secret)

		return nil
	})

	switch {
	case err != nil:
		return chat.ReasonConnectionMissing
	case refusesChat(kind, signedIn):
		return chat.ReasonSignInNotSupported
	case signedIn && !env.Ready():
		return chat.ReasonNeedsSignIn
	}

	return ""
}

// chatOffer says whether a screen may offer a connection for a chat and, when it may not and the provider could run
// one, the reason the service itself gives when a profile or a session is refused (`local_only`,
// `sign_in_not_supported`, `needs_sign_in`, `connection_missing`). It renews nothing and opens no connection;
// providerMode decides again when a profile is written and when a session starts. A connection of a provider that
// runs no chat is neither offered nor given a reason.
func (s *svc) chatOffer(ctx context.Context, kind, connectionID string) (bool, string) {
	if _, ok := s.providers.Chat(kind); !ok {
		return false, ""
	}

	if s.network {
		return false, chat.ReasonLocalOnly
	}

	reason := s.storedChatRefusal(ctx, kind, connectionID)

	return reason == "", reason
}

// modelTakesTools refuses a model whose catalogue, as it is in memory, says that it takes no tools.
func (s *svc) modelTakesTools(connectionID, model string) error {
	if m, ok := s.providers.Peek(connectionID, model); ok && m.NoTools {
		return providerSessionRefused(chat.ReasonModelNoTools,
			"this model cannot use Stuarty's tools.", "choose another model")
	}

	return nil
}

// providerProfile makes the provider profile of AgentProfileSet: a connection and a model, no command.
func (s *svc) providerProfile(ctx context.Context, c Caller, req AgentProfileSetRequest) (*agenthost.Profile, error) {
	if err := s.refuseNetwork(); err != nil {
		return nil, err
	}

	if req.Command != "" || len(req.Args) > 0 {
		return nil, newError(
			command.CodeValidation,
			"a provider profile has a connection and a model, and no command.",
		).
			withPath("command").
			withDetail("reason", "command")
	}

	if err := chat.CheckProviderProfile(req.Name, req.ConnectionID, req.Model); err != nil {
		return nil, profileValidation(err)
	}

	// The person approves the model by its id, so the whole id is plain text: one that only reads like another is
	// not a model (SDD-016 section 2).
	if !provider.ValidModel(req.Model) {
		return nil, profileValidation(chat.ErrProviderModel)
	}

	mode, conn, err := s.providerMode(ctx, req.ConnectionID)
	if err != nil {
		return nil, err
	}

	// The catalogue says which models take tools. It is read here, when a person writes the profile, so that a
	// session asks for nothing before its budget is approved. With no answer, what is already known decides.
	if _, ok := s.providers.Peek(conn.ID, req.Model); !ok {
		if _, merr := s.providers.Models(ctx, conn.ID, false); merr != nil {
			s.log.DebugContext(ctx, "the models of a chat profile were not read", "error", merr)
		}
	}

	if err := s.modelTakesTools(conn.ID, req.Model); err != nil {
		return nil, err
	}

	existing, err := s.store.Chat().ProfileList(ctx)
	if err != nil {
		return nil, asError(err)
	}

	known := false

	for i := range existing {
		known = known || existing[i].Name == req.Name
	}

	if !known && len(existing) >= chat.MaxProfiles {
		return nil, newError(command.CodeValidation, "a workspace holds at most %d agent profiles.", chat.MaxProfiles).
			withDetail("reason", "profile_limit")
	}

	now := s.now().UTC()
	profile := agenthost.Profile{
		Name: req.Name, Args: []string{}, Mode: mode, ConnectionID: req.ConnectionID, Model: req.Model,
		CreatedBy: c.Actor, CreatedAt: now, UpdatedAt: now,
	}

	if err := s.store.Chat().ProfileSet(ctx, profile); err != nil {
		return nil, asError(err)
	}

	s.chatAudit(ctx, c.Actor, "agent.profile.set", "", req.Name,
		map[string]any{"mode": string(mode), "connection_id": req.ConnectionID, "model": req.Model})

	if saved, gerr := s.store.Chat().ProfileGet(ctx, req.Name); gerr == nil {
		profile = *saved
	}

	return &profile, nil
}

// startProviderSession is ChatSessionStart for a provider profile. It makes the approval request of the budget
// first and sends nothing to any provider: the session opens `starting` and takes messages only once the request
// is approved by a person or by a rule the person wrote.
func (s *svc) startProviderSession(
	ctx context.Context, c Caller, head *ProductionHead, profile *agenthost.Profile, req ChatSessionStartRequest,
) (*ChatSession, error) {
	if err := s.refuseNetwork(); err != nil {
		return nil, err
	}

	mode, conn, err := s.providerMode(ctx, profile.ConnectionID)
	if err != nil {
		return nil, err
	}

	if err := s.modelTakesTools(conn.ID, profile.Model); err != nil {
		return nil, err
	}

	// The model must have a price: a cost that is unknown is never zero (SDD-015 section 12).
	price, source, perr := s.providers.PriceOf(conn.Kind, conn.ID, profile.Model)
	if perr != nil {
		return nil, providerError(perr)
	}

	if source == provider.SourceNone || price.Unit != provider.UnitTokens {
		return nil, providerSessionRefused(chat.ReasonPriceUnknown,
			"no price is known for the model of this agent.",
			"read the models of the connection, or ask a person to set a price on the Connections page")
	}

	if req.BudgetMicros < 0 {
		return nil, newError(command.CodeValidation, "the budget of a chat cannot be negative.").
			withPath("budget_micros").withDetail("reason", "budget_micros")
	}

	if req.MaxSteps < 0 {
		return nil, newError(command.CodeValidation, "the steps of a chat cannot be negative.").
			withPath("max_steps").withDetail("reason", "max_steps")
	}

	budget := req.BudgetMicros
	if budget == 0 {
		budget = defaultChatBudgetMicros
	}

	id := s.newIDs(chat.SessionPrefix)
	cost := core.Money{Micros: budget, Currency: price.Currency}

	requestID, approved, err := s.chatBudgetAsk(ctx, c, chatBudgetRequest{
		SessionID: id, ProjectID: head.ID, ConnectionID: conn.ID, Budget: cost,
		Summary: fmt.Sprintf("Chat with %s, model %s, in a project: up to %s for this session.",
			conn.Kind, profile.Model, money(budget, price.Currency)),
	})
	if err != nil {
		return nil, err
	}

	if s.agents == nil {
		return nil, agentsUnavailable()
	}

	// The mode is the credential of the connection now, not the one it had when the profile was written.
	running := *profile
	running.Mode = mode

	if _, err := s.agents.Start(ctx, agenthost.StartRequest{
		SessionID: id, ProjectID: head.ID, Profile: running, OwnerUserID: c.OwnerUserID, StartedBy: c.Actor,
		Context: chatContext(head),
		Budget: agenthost.BudgetInfo{
			RequestID: requestID, Micros: budget, Currency: price.Currency, MaxSteps: req.MaxSteps, Approved: approved,
		},
	}); err != nil {
		s.chatBudgetWithdraw(context.WithoutCancel(ctx), requestID)

		return nil, startError(err)
	}

	// A person may have decided the request between its making and the start of the session.
	if row, gerr := s.store.Approvals().GetRequest(ctx, requestID); gerr == nil && !approved {
		switch row.State {
		case approval.StateApproved:
			s.agents.BudgetDecided(id, true)
		case approval.StateRejected, approval.StateExpired:
			s.agents.BudgetDecided(id, false)
		}
	}

	s.chatAudit(ctx, c.Actor, "chat.start", head.ID, id,
		map[string]any{"profile": profile.Name, "mode": string(mode), "budget_request_id": requestID})

	return s.chatReload(ctx, id)
}

// chatGateway is the ModelGateway of the host: the one place where a model request is estimated, reserved,
// sent through the gate of its connection and settled.
type chatGateway struct{ s *svc }

// Step makes one model request of a provider session (SDD-015 section 12, SDD-016 section 13).
func (g chatGateway) Step(ctx context.Context, in agenthost.StepRequest) (agenthost.StepOutcome, error) {
	s, sess := g.s, in.Session

	conn, err := s.conns.Get(ctx, sess.ConnectionID)
	if err != nil {
		return agenthost.StepOutcome{}, &agenthost.StepError{Reason: chat.ReasonConnectionMissing}
	}

	chatter, ok := s.providers.Chat(conn.Kind)
	if !ok {
		return agenthost.StepOutcome{}, &agenthost.StepError{Reason: chat.ReasonConnectionMissing}
	}

	price, source, perr := s.providers.PriceOf(conn.Kind, conn.ID, sess.Model)
	if perr != nil || source == provider.SourceNone || price.Unit != provider.UnitTokens ||
		price.Currency != sess.BudgetCurrency {
		return agenthost.StepOutcome{}, &agenthost.StepError{Reason: chat.ReasonPriceUnknown}
	}

	known, _ := s.providers.Peek(conn.ID, sess.Model)
	if known.NoTools {
		return agenthost.StepOutcome{}, &agenthost.StepError{Reason: chat.ReasonModelNoTools}
	}

	if !fitContext(&in.Req, known.ContextTokens, chatter.Framing()) {
		return agenthost.StepOutcome{}, &agenthost.StepError{Reason: chat.ReasonContextFull}
	}

	// The estimate is an upper bound: the whole input at the bytes-per-token of the product, plus the largest
	// answer the request allows, at the price the person saw.
	inTokens := (int64(chatRequestBytes(&in.Req)) + provider.BytesPerToken - 1) / provider.BytesPerToken
	estimate := provider.TextCost(provider.Usage{
		InputTokens: int(inTokens) + chatter.Framing(), OutputTokens: in.Req.MaxTokens,
	}, price)

	step := &ChatStepSession{
		SessionID: sess.ID, ProjectID: sess.ProjectID, ConnectionID: sess.ConnectionID,
		BudgetRequest: sess.BudgetRequest, BudgetMicros: sess.BudgetMicros, BudgetCurrency: sess.BudgetCurrency,
	}

	if err := s.ChatStepReserve(ctx, step, in.N, estimate.Micros); err != nil {
		return agenthost.StepOutcome{}, reserveReason(err)
	}

	// From here the reservation is settled or released whatever happens to the context: a cancel must not lose it.
	done := context.WithoutCancel(ctx)

	var (
		res    providers.ChatStepResult
		asked  bool
		echoed bool
	)

	callErr := s.conns.WithTimeout(ctx, sess.ConnectionID, chatStepTimeout, func(c connections.Credential) error {
		if refusesChat(conn.Kind, c.SignedIn) {
			return errChatSignIn
		}

		var cerr error

		asked = true
		res, cerr = chatter.ChatStep(ctx, c, in.Req)
		echoed = cerr == nil && stepEchoes(c, &res)

		return providers.SignInAware(cerr, c)
	})
	if callErr != nil {
		// A connection that could not be opened (removed, or a sign-in that could not be renewed) sent nothing.
		if asked && sent(callErr) {
			_ = s.ChatStepSettle(done, sess.ID, in.N, estimate.Micros)
		} else {
			_ = s.ChatStepRelease(done, sess.ID, in.N)
		}

		return agenthost.StepOutcome{}, &agenthost.StepError{Reason: providerReason(callErr)}
	}

	// A step whose answer carries no usage is settled at its estimate, never at zero.
	actual := provider.TextCost(res.Usage, price).Micros
	if res.Usage.InputTokens == 0 && res.Usage.OutputTokens == 0 {
		actual = estimate.Micros
	}

	if err := s.ChatStepSettle(done, sess.ID, in.N, actual); err != nil {
		s.log.WarnContext(ctx, "a chat step was not settled", "session", sess.ID, "error", err)
	}

	// The step was billed and is settled, but nothing of it is kept, shown, run or sent back.
	if echoed {
		return agenthost.StepOutcome{}, &agenthost.StepError{Reason: chat.ReasonProviderUnavailable}
	}

	return agenthost.StepOutcome{
		Result: res, CostMicros: actual, EstimateMicros: estimate.Micros, Currency: sess.BudgetCurrency,
	}, nil
}

// Ended withdraws the budget request of a session that ended before anyone decided it.
func (g chatGateway) Ended(budgetRequest string) {
	g.s.chatBudgetWithdraw(context.Background(), budgetRequest)
}

var errChatSignIn = errors.New("service: a sign-in with ChatGPT cannot run a chat")

// fitContext makes a request fit the context of its model, by dropping old tool results as core/chat says, and
// reports whether it fits. The results of the last step are never dropped: the model has not read them yet. The
// history of the session is not changed, only what this request sends.
func fitContext(r *providers.ChatStepRequest, contextTokens, framing int) bool {
	if contextTokens <= 0 {
		contextTokens = chat.DefaultContextTokens
	}

	last := len(r.History)
	for last > 0 && r.History[last-1].Role == providers.RoleTool {
		last--
	}

	var at, sizes []int

	for i := range r.History[:last] {
		if r.History[i].Role == providers.RoleTool {
			at, sizes = append(at, i), append(sizes, len(r.History[i].Text))
		}
	}

	limit := (contextTokens - r.MaxTokens - framing) * provider.BytesPerToken

	n, fits := chat.DropResults(chatRequestBytes(r), sizes, limit)
	if !fits || n == 0 {
		return fits
	}

	r.History = slices.Clone(r.History)

	for _, i := range at[:n] {
		if len(r.History[i].Text) > len(chat.DroppedResult) {
			r.History[i].Text = chat.DroppedResult
		}
	}

	return true
}

// chatRequestBytes is the size of what a step sends, for its estimate.
func chatRequestBytes(r *providers.ChatStepRequest) int {
	n := len(r.System)

	for i := range r.History {
		m := &r.History[i]
		n += len(m.Text) + len(m.Raw) + 16

		for _, tc := range m.ToolCalls {
			n += len(tc.Name) + len(tc.Arguments) + 16
		}
	}

	for _, t := range r.Tools {
		n += len(t.Name) + len(t.Description) + len(t.Schema) + 16
	}

	return n
}

func reserveReason(err error) error {
	var ceiling *stepCeilingError

	switch {
	case errors.As(err, &ceiling):
		return &agenthost.StepError{Reason: chat.ReasonCostCeiling}
	case errors.Is(err, errBudgetExhausted):
		return &agenthost.StepError{Reason: chat.ReasonBudgetExhausted}
	case errors.Is(err, errBudgetNotApproved):
		return &agenthost.StepError{Reason: chat.ReasonBudgetPending}
	}

	return &agenthost.StepError{Reason: chat.ReasonProviderUnavailable}
}

// sent reports whether the request may have reached the provider and been billed: anything but a refusal made
// before it was sent, or an answer that says the provider refused it.
func sent(err error) bool {
	if errors.Is(err, errChatSignIn) || errors.Is(err, connections.ErrNeedsSignIn) {
		return false
	}

	if pe, ok := providers.AsError(err); ok {
		switch pe.Kind {
		case providers.KindAuth, providers.KindRateLimited, providers.KindBadRequest, providers.KindRefused:
			return false
		}
	}

	return true
}

// providerReason is the reason of core/chat the person is shown for a failed model request.
func providerReason(err error) string {
	switch {
	case errors.Is(err, errChatSignIn):
		return chat.ReasonSignInNotSupported
	case errors.Is(err, connections.ErrNeedsSignIn):
		return chat.ReasonNeedsSignIn
	}

	if pe, ok := providers.AsError(err); ok {
		switch pe.Kind {
		case providers.KindAuth:
			if pe.Code == providers.CodeNeedsSignIn {
				return chat.ReasonNeedsSignIn
			}

			return chat.ReasonProviderAuth
		case providers.KindRateLimited:
			if pe.Code == "subscription_sharing_usage_limit_exceeded" {
				return chat.ReasonPlanLimit
			}

			return chat.ReasonRateLimited
		case providers.KindBadRequest:
			// Only an unknown model, or one with no place that takes tools, is about the tools. Any other refusal (no
			// credit, a request that is not valid) is not, and does not end the session.
			switch {
			case pe.Status == http.StatusNotFound:
				return chat.ReasonModelNoTools
			case pe.Status == http.StatusRequestEntityTooLarge, pe.Code == "context_length_exceeded":
				return chat.ReasonContextFull
			}

			return chat.ReasonProviderRefused
		case providers.KindRefused:
			return chat.ReasonProviderRefused
		case providers.KindUnreadable:
			return chat.ReasonModelUnreadable
		}
	}

	return chat.ReasonProviderUnavailable
}
