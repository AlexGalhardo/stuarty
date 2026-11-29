package agenthost

import (
	"context"
	"encoding/json"
	"errors"
	"os"
	"sync"
	"time"

	"github.com/AlexGalhardo/stuarty/core/chat"
)

// MCPServerName is the name the agent sees for Stuarty's own MCP server.
const MCPServerName = "stuarty"

type pendingPerm struct {
	id       string
	options  []chat.Option
	title    string
	toolKind string
	callID   string
	ch       chan permResult
	answered bool
	// detail is the allowlisted input of the call and skill the skill the session had read when it was
	// asked (SDD-017 section 7.1, epic 77); asked, answer and answeredAt are what the unified read lists.
	detail     *chat.PermissionDetail
	skill      string
	asked      time.Time
	answer     chat.Answer
	answeredAt time.Time
}

type permResult struct {
	optionID  string
	cancelled bool
}

// liveSession is one agent running for one project: the process, the protocol connection, the
// token, the recorder of the transcript and the state machine of core/chat.
type liveSession struct {
	h   *Host
	req StartRequest
	rec *recorder

	ctx    context.Context
	cancel context.CancelFunc

	proc  *Process
	conn  *Conn
	acpID string
	// prov is set for a provider session (provider.go) and nil for a local agent.
	prov *providerState

	flood floodMeter

	mu        sync.Mutex
	state     chat.State
	endReason chat.EndReason
	title     string
	firstSent bool
	turn      int
	perms     map[string]*pendingPerm
	revoke    func()
	idle      *time.Timer
	life      *time.Timer
	created   time.Time
	updated   time.Time
	ended     *time.Time

	endOnce sync.Once
	done    chan struct{}
}

func newLive(h *Host, req StartRequest) *liveSession {
	ctx, cancel := context.WithCancel(context.Background())
	now := h.o.Now().UTC()

	return &liveSession{
		h: h, req: req, ctx: ctx, cancel: cancel,
		rec:     newRecorder(h.o.Store, req.SessionID, h.o.Now, h.o.Log),
		flood:   floodMeter{now: h.o.Now},
		state:   chat.StateStarting,
		perms:   map[string]*pendingPerm{},
		created: now, updated: now, done: make(chan struct{}),
	}
}

// row is the session as the store keeps it.
func (s *liveSession) row() Session {
	s.mu.Lock()
	defer s.mu.Unlock()

	return s.rowLocked()
}

func (s *liveSession) rowLocked() Session {
	return Session{
		ID: s.req.SessionID, ProjectID: s.req.ProjectID, Profile: s.req.Profile.Name,
		OwnerUserID: s.req.OwnerUserID, StartedBy: s.req.StartedBy, State: s.state, EndReason: s.endReason,
		Title: s.title, CreatedAt: s.created, UpdatedAt: s.updated, EndedAt: s.ended, EventCount: s.rec.count(),
		Mode: modeOf(&s.req.Profile), ConnectionID: s.req.Profile.ConnectionID, Model: s.req.Profile.Model,
		BudgetRequest: s.req.Budget.RequestID, BudgetMicros: s.req.Budget.Micros, BudgetCurrency: s.req.Budget.Currency,
		MaxSteps: s.req.Budget.MaxSteps,
	}
}

// save writes the row; the caller holds no lock.
func (s *liveSession) save() {
	s.mu.Lock()
	row := s.rowLocked()
	s.mu.Unlock()

	if err := s.h.o.Store.SessionUpdate(context.Background(), row); err != nil {
		s.h.o.Log.Warn("a chat session was not saved", "session", row.ID, "error", err)
	}
}

// open starts the process and opens the protocol (SDD-017 sections 2 and 4).
func (s *liveSession) open(ctx context.Context) error {
	if s.isProvider() {
		return s.openProvider(ctx)
	}

	o := &s.h.o

	row := s.row()
	if err := o.Store.SessionCreate(ctx, row); err != nil {
		s.abandon()

		return &StartError{Reason: ReasonStartFailed, Detail: "the session could not be stored"}
	}

	if err := o.Store.SessionsPrune(ctx, s.req.ProjectID, chat.MaxSessionsPerProj); err != nil {
		o.Log.WarnContext(ctx, "old chat sessions were not pruned", "error", err)
	}

	dir := s.h.Dir(s.req.ProjectID)
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return s.failStart(&StartError{Reason: ReasonStartFailed, Detail: "the working directory could not be made"})
	}

	// The child is started under the lock that end takes first: a session ended while it was
	// starting (a second start in the project, a delete, the shutdown) either never launches its
	// child or has it in s.proc when end looks for it, so no child outlives its session.
	s.mu.Lock()
	if s.state == chat.StateEnded {
		s.mu.Unlock()

		// The row was written as starting, possibly after end wrote it as ended.
		s.save()

		return errEndedWhileStarting()
	}

	proc, err := startProcess(StartSpec{
		Command: s.req.Profile.Command, Args: s.req.Profile.Args, Dir: dir, Env: Environment(o.Environ()),
	})
	if err == nil {
		s.proc = proc
		s.conn = NewConn(proc.Stdout(), proc.Stdin(), s)
	}
	s.mu.Unlock()

	if err != nil {
		return s.failStart(&StartError{Reason: startReason(err), Detail: "the program could not be started"})
	}

	sctx, cancel := context.WithTimeout(ctx, s.h.lim.Start)
	defer cancel()

	// A child that exits before it answers ends the wait at once.
	go func() {
		select {
		case <-proc.Exited():
			s.conn.Close()
		case <-s.ctx.Done():
		}
	}()

	init, err := s.conn.Initialize(sctx, o.Version)
	if err != nil {
		return s.failStart(s.startFailure(err))
	}

	if init.ProtocolVersion != ProtocolVersion {
		return s.failStart(&StartError{Reason: ReasonProtocolVersion})
	}

	servers, err := s.mcpServers(init)
	if err != nil {
		return s.failStart(err)
	}

	id, err := s.conn.NewSession(sctx, dir, servers)
	if err != nil {
		return s.failStart(s.startFailure(err))
	}

	// The id is read by the goroutine that reads the agent, which may already be handling an
	// update that followed the answer.
	s.mu.Lock()
	s.acpID = id

	next, nerr := chat.Next(s.state, chat.InputStarted)
	if nerr != nil {
		// Ended while the protocol was being opened: end stopped the child already.
		s.mu.Unlock()

		return errEndedWhileStarting()
	}

	s.state = next
	s.mu.Unlock()

	s.rec.State(chat.StateInfo{State: chat.StateIdle})
	s.save()

	s.mu.Lock()
	if s.state != chat.StateEnded {
		s.idle = time.AfterFunc(s.h.lim.Idle, func() { s.end(chat.EndIdle) })
		s.life = time.AfterFunc(s.h.lim.Lifetime, func() { s.end(chat.EndTimeout) })
	}
	s.mu.Unlock()

	go s.watch()

	return nil
}

// startFailure explains why the opening of the protocol failed, with the diagnostic of the
// child when it exited.
func (s *liveSession) startFailure(err error) *StartError {
	reason := startReason(err)
	if reason == ReasonExited || reason == ReasonProtocol {
		select {
		case <-s.proc.Exited():
			reason = ReasonExited
		default:
		}
	}

	return &StartError{Reason: reason}
}

// mcpServers builds the one MCP entry of the session: Stuarty's own server, reached over HTTP
// with the token of this session (SDD-017 section 6.1).
func (s *liveSession) mcpServers(init *InitializeResult) ([]MCPServer, error) {
	o := &s.h.o

	if o.Tokens == nil || o.MCPURL == nil {
		return nil, nil
	}

	url := o.MCPURL()
	if url == "" {
		return nil, nil
	}

	if !init.AgentCapabilities.MCP.HTTP {
		return nil, &StartError{Reason: ReasonNoHTTPMCP}
	}

	secret, revoke, err := o.Tokens.Issue(Grant{
		SessionID: s.req.SessionID, ProjectID: s.req.ProjectID, Owner: s.req.OwnerUserID, Scopes: GrantScopes(),
	}, o.Now().Add(s.h.lim.Lifetime))
	if err != nil {
		return nil, &StartError{Reason: ReasonStartFailed, Detail: "the session token could not be issued"}
	}

	s.mu.Lock()
	ended := s.state == chat.StateEnded
	if !ended {
		s.revoke = revoke
	}
	s.mu.Unlock()

	// A session that ended meanwhile revoked nothing: its token dies here, never handed out.
	if ended {
		revoke()

		return nil, errEndedWhileStarting()
	}

	s.rec.AddSecret(secret)

	return []MCPServer{{
		Type: "http", Name: MCPServerName, URL: url,
		Headers: []Header{{Name: "Authorization", Value: "Bearer " + secret}},
	}}, nil
}

// failStart ends a session that never opened: nothing is left running.
func (s *liveSession) failStart(err error) error {
	var se *StartError
	if !errors.As(err, &se) {
		se = &StartError{Reason: ReasonStartFailed}
	}

	if s.proc != nil && se.Detail == "" {
		if diag := s.rec.Scrub(s.proc.Diagnostic()); diag != "" {
			s.h.o.Log.Debug("the agent failed to start", "session", s.req.SessionID, "stderr", diag)
		}
	}

	s.end(chat.EndStartFailed)

	return se
}

// errEndedWhileStarting is the start of a session that was ended before it opened.
func errEndedWhileStarting() *StartError {
	return &StartError{Reason: ReasonStartFailed, Detail: "the session ended while it started"}
}

// abandon forgets a session whose row could not be written.
func (s *liveSession) abandon() {
	s.cancel()
	s.h.remove(s)
	s.h.wg.Done()
	close(s.done)
}

// watch ends the session when its process or its connection ends.
func (s *liveSession) watch() {
	select {
	case <-s.ctx.Done():
	case <-s.proc.Exited():
		s.end(s.endingReason())
	case <-s.conn.Done():
		s.end(s.endingReason())
	}
}

func (s *liveSession) endingReason() chat.EndReason {
	if err := s.conn.Err(); errors.Is(err, ErrProtocol) {
		return chat.EndProtocol
	}

	return chat.EndExited
}

// end ends the session once: it stops the process tree, revokes the token, writes the last
// events and closes the subscriptions. It returns when the process tree is gone.
func (s *liveSession) end(reason chat.EndReason) {
	s.endOnce.Do(func() { s.finish(reason) })
	<-s.done
}

func (s *liveSession) finish(reason chat.EndReason) {
	defer s.h.wg.Done()
	defer close(s.done)

	s.mu.Lock()
	if s.idle != nil {
		s.idle.Stop()
	}

	if s.life != nil {
		s.life.Stop()
	}

	next, err := chat.Next(s.state, chat.InputEnd)
	if err == nil {
		s.state = next
	}

	s.endReason = reason
	now := s.h.o.Now().UTC()
	s.updated, s.ended = now, &now
	revoke := s.revoke
	s.revoke = nil

	for _, p := range s.perms {
		if !p.answered {
			p.answered = true
			p.ch <- permResult{cancelled: true}
		}
	}

	// open starts the child under this lock and only while the state is not ended, so what is
	// read here is every child this session will ever have.
	proc, conn := s.proc, s.conn
	s.cancel()
	s.mu.Unlock()

	if revoke != nil {
		revoke()
	}

	s.rec.State(chat.StateInfo{State: chat.StateEnded, EndReason: reason})

	if proc != nil {
		proc.Stop(s.h.lim.InputClose)
	}

	if conn != nil {
		conn.Close()
	}

	s.rec.Close()
	s.save()
	s.h.remove(s)

	if g := s.h.gateway(); g != nil && s.isProvider() {
		g.Ended(s.req.Budget.RequestID)
	}
}

// agentSession is the id the agent gave the session; empty until session/new was answered.
func (s *liveSession) agentSession() string {
	s.mu.Lock()
	defer s.mu.Unlock()

	return s.acpID
}

// waitingPermissionsLocked is how many permission requests wait for a person.
func (s *liveSession) waitingPermissionsLocked() int {
	n := 0

	for _, p := range s.perms {
		if !p.answered {
			n++
		}
	}

	return n
}

// Notify handles a notification of the agent: session/update becomes events.
func (s *liveSession) Notify(method string, params json.RawMessage) {
	if s.flood.Hit() {
		go s.end(chat.EndFlood)
		return
	}

	if method != MethodSessionUpdate {
		return
	}

	u, ok := ParseUpdate(params)
	if !ok || u.SessionID != s.agentSession() {
		return
	}

	var kept bool

	switch u.Kind {
	case chat.KindToolCall:
		kept = s.rec.Tool(u)
	default:
		kept = s.rec.Chunk(u.Kind, u.MessageID, u.Text)
	}

	if !kept {
		go s.end(chat.EndFlood)
	}
}

// Request handles a request of the agent: a permission request waits for a person; the
// capabilities the client did not offer are refused.
func (s *liveSession) Request(ctx context.Context, method string, params json.RawMessage) (any, *RPCError) {
	if method != MethodRequestPermission {
		return nil, MethodNotFound(method)
	}

	req, err := ParsePermission(params)
	if err != nil || req.SessionID != s.agentSession() {
		return nil, InvalidParams()
	}

	p := &pendingPerm{
		id: s.h.newID(chat.PermissionPrefix), options: req.Options, title: req.Title, toolKind: req.ToolKind,
		callID: req.CallID, ch: make(chan permResult, 1), detail: s.rec.ScrubDetail(req.Detail),
		skill: s.rec.Scrub(s.skillNow()), asked: s.h.o.Now().UTC(),
	}

	s.mu.Lock()
	// The cap is on the requests that wait for a person; the answered ones stay known only so a
	// second answer is refused, and never count against it.
	if s.waitingPermissionsLocked() >= chat.MaxOpenPermissions {
		s.mu.Unlock()

		return PermissionOutcome("", true), nil
	}

	s.perms[p.id] = p

	if next, err := chat.Next(s.state, chat.InputPermissionAsked); err == nil {
		s.state = next
	}
	s.mu.Unlock()

	s.h.changed()
	s.rec.Permission(chat.Permission{
		RequestID: p.id, CallID: p.callID, Title: p.title, ToolKind: p.toolKind, Options: p.options, Detail: p.detail,
	})
	s.rec.State(chat.StateInfo{State: chat.StateAwaitingPermission})

	timeout := time.NewTimer(s.h.lim.Permission)
	defer timeout.Stop()

	select {
	case r := <-p.ch:
		return PermissionOutcome(r.optionID, r.cancelled), nil
	case <-timeout.C:
		s.settle(p, permResult{cancelled: true}, chat.AnswerCancel)

		return PermissionOutcome("", true), nil
	case <-ctx.Done():
		s.settle(p, permResult{cancelled: true}, chat.AnswerCancel)

		return PermissionOutcome("", true), nil
	}
}

// settle answers a request once, and returns the session to running when no other permission waits.
func (s *liveSession) settle(p *pendingPerm, r permResult, answer chat.Answer) bool {
	s.mu.Lock()
	if p.answered {
		s.mu.Unlock()
		return false
	}

	p.answered = true
	p.answer, p.answeredAt = answer, s.h.o.Now().UTC()

	resumed := false
	if s.waitingPermissionsLocked() == 0 {
		if next, err := chat.Next(s.state, chat.InputPermissionAnswered); err == nil {
			s.state, resumed = next, true
		}
	}
	s.mu.Unlock()

	p.ch <- r

	s.h.changed()
	s.rec.PermissionAnswer(chat.Permission{RequestID: p.id, CallID: p.callID, Title: p.title, Answer: answer})

	if resumed {
		s.rec.State(chat.StateInfo{State: chat.StateRunning})
	}

	return true
}

// skillNow is the skill the session has read so far, empty when none: what the unified read tells
// beside a permission request (SDD-015 section 4.1), told by the one reducer of the activity.
func (s *liveSession) skillNow() string {
	a := chat.Reduce(s.req.SessionID, chat.StateRunning, s.rec.ActivityEvents(), false)
	if a.Skill.State != chat.SkillLoaded {
		return ""
	}

	return a.Skill.Name
}

// permissions are the permission requests of the session, those that wait and those answered.
func (s *liveSession) permissions() []Permission {
	s.mu.Lock()

	out := make([]Permission, 0, len(s.perms))

	for _, p := range s.perms {
		r := Permission{
			SessionID:   s.req.SessionID,
			ProjectID:   s.req.ProjectID,
			Profile:     s.req.Profile.Name,
			OwnerUserID: s.req.OwnerUserID,
			RequestID:   p.id,
			Title:       p.title,
			ToolKind:    p.toolKind,
			Detail:      p.detail,
			Skill:       p.skill,
			AskedAt:     p.asked,
		}

		if p.answered {
			answeredAt := p.answeredAt
			r.Answer, r.AnsweredAt = p.answer, &answeredAt
		}

		out = append(out, r)
	}
	s.mu.Unlock()

	// The title is scrubbed outside the lock of the session, as every other text is.
	for i := range out {
		out[i].Title = s.rec.Scrub(out[i].Title)
	}

	return out
}

func (s *liveSession) answer(requestID string, a chat.Answer) error {
	s.mu.Lock()
	p, ok := s.perms[requestID]
	s.mu.Unlock()

	if !ok {
		return ErrNoRequest
	}

	id, cancelled, err := chat.PickOption(p.options, a)
	if err != nil {
		return err
	}

	if !s.settle(p, permResult{optionID: id, cancelled: cancelled}, a) {
		return ErrAnswered
	}

	return nil
}

func (s *liveSession) send(text string) error {
	s.mu.Lock()

	next, err := chat.Next(s.state, chat.InputSend)
	if err != nil {
		s.mu.Unlock()
		return err
	}

	s.state = next
	s.turn++
	gen := s.turn
	blocks := []string{text}

	if !s.firstSent {
		s.firstSent = true

		if s.req.Context != "" {
			blocks = []string{s.req.Context, text}
		}

		s.title = chat.Title(text)
	}

	s.updated = s.h.o.Now().UTC()

	if s.idle != nil {
		s.idle.Stop()
	}
	s.mu.Unlock()

	s.rec.UserMessage(text)
	s.rec.State(chat.StateInfo{State: chat.StateRunning})
	s.save()

	go s.runTurn(gen, blocks)

	return nil
}

func (s *liveSession) runTurn(gen int, blocks []string) {
	if s.isProvider() {
		s.runProviderTurn(gen, blocks)

		return
	}

	timer := time.AfterFunc(s.h.lim.Turn, func() { s.stopTurn(gen) })
	defer timer.Stop()

	stop, err := s.conn.Prompt(s.ctx, s.agentSession(), blocks...)

	s.finishTurn(gen, stop, err)
}

// stopTurn asks the agent to stop a turn that went on too long or that a person cancelled, and
// ends the session when the agent does not stop within the grace time.
func (s *liveSession) stopTurn(gen int) {
	s.mu.Lock()
	current := s.turn == gen && (s.state == chat.StateRunning || s.state == chat.StateAwaitingPermission)
	s.mu.Unlock()

	if !current {
		return
	}

	if s.isProvider() {
		s.cancelProviderTurn()

		return
	}

	_ = s.conn.Cancel(s.agentSession())
	s.cancelPermissions()

	time.AfterFunc(s.h.lim.CancelGrace, func() {
		s.mu.Lock()
		still := s.turn == gen && (s.state == chat.StateRunning || s.state == chat.StateAwaitingPermission)
		s.mu.Unlock()

		if still {
			s.end(chat.EndTimeout)
		}
	})
}

func (s *liveSession) cancelPermissions() {
	s.mu.Lock()

	var open []*pendingPerm

	for _, p := range s.perms {
		if !p.answered {
			open = append(open, p)
		}
	}
	s.mu.Unlock()

	for _, p := range open {
		s.settle(p, permResult{cancelled: true}, chat.AnswerCancel)
	}
}

func (s *liveSession) cancelTurn(end bool) error {
	if end {
		s.end(chat.EndUser)
		return nil
	}

	s.mu.Lock()
	state, turn := s.state, s.turn
	_, err := chat.Next(state, chat.InputCancel)
	s.mu.Unlock()

	if err != nil {
		return err
	}

	if state != chat.StateIdle {
		s.stopTurn(turn)
	}

	return nil
}

func (s *liveSession) finishTurn(gen int, stop string, err error) {
	s.mu.Lock()

	if s.turn != gen || s.state == chat.StateEnded {
		s.mu.Unlock()
		return
	}

	var rpc *RPCError

	switch {
	case err == nil:
	case errors.As(err, &rpc):
	default:
		// The connection broke or the session ended: the watcher ends the session.
		s.mu.Unlock()

		return
	}

	if next, nerr := chat.Next(s.state, chat.InputTurnEnded); nerr == nil {
		s.state = next
	}

	s.updated = s.h.o.Now().UTC()

	if s.idle != nil {
		s.idle.Reset(s.h.lim.Idle)
	}
	s.mu.Unlock()

	s.rec.Flush()

	switch {
	case rpc != nil:
		s.rec.Notice("The agent reported an error: " + clean(rpc.Message, 500))
	case stop == "cancelled":
		s.rec.Notice("The turn was cancelled.")
	case stop != "" && stop != "end_turn":
		s.rec.Notice("The agent stopped: " + clean(stop, 64))
	}

	s.rec.State(chat.StateInfo{State: chat.StateIdle})
	s.save()
}

// modeOf is the mode a profile runs in: a profile written before provider sessions has none and is a local agent.
func modeOf(p *Profile) chat.Mode {
	if p.Mode == "" {
		return chat.ModeLocalACP
	}

	return p.Mode
}
