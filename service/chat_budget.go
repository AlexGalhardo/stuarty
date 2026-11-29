package service

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"time"

	core "github.com/AlexGalhardo/stuarty/core/approval"
	"github.com/AlexGalhardo/stuarty/service/approval"
)

// The kinds of a provider chat session (SDD-000 section 6, SDD-015 section 12, ADR-0054). A rule the person wrote
// for KindChatSession approves the budget of a session without asking.
const (
	KindChatSession = approval.KindChatSession
	KindChatStep    = approval.KindChatStep

	chatRefPrefix = "chat:"
)

// chatSessionRef is the session a request of KindChatSession is for: its payload_ref is "chat:<session id>".
func chatSessionRef(ref string) (string, bool) {
	id, ok := strings.CutPrefix(ref, chatRefPrefix)

	return id, ok && id != ""
}

// stepKey is the job id a step is kept under in the ledger: unique per step, so Settle and Release by job id
// act on one step (SDD-005 section 5.19).
func stepKey(sessionID string, n int) string { return fmt.Sprintf("%s:%d", sessionID, n) }

// chatBudgetRequest is what the approval request of a session budget is made from.
type chatBudgetRequest struct {
	SessionID    string
	ProjectID    string
	ConnectionID string
	Summary      string
	Budget       core.Money
}

// chatBudgetAsk makes the approval request of the budget of a provider session: the decision a job of a kind that
// needs approval goes through, with no job. A ceiling refuses it, a rule may approve it at once (and then it
// reports true), and otherwise it waits for a person in Approvals. It sends nothing to any provider.
func (s *svc) chatBudgetAsk(ctx context.Context, c Caller, in chatBudgetRequest) (string, bool, error) {
	if terr := checkText("summary", in.Summary, core.ValidSummary); terr != nil {
		return "", false, terr
	}

	var (
		id       string
		approved bool
	)

	err := s.store.Write(ctx, func(ctx context.Context, tx Tx) error {
		st, now := tx.Approvals(), s.nowMs()

		if _, err := tx.Connections().Get(ctx, in.ConnectionID); err != nil {
			return err
		}

		owner, err := costProject(ctx, tx, in.ProjectID)
		if err != nil {
			return err
		}

		action := core.Action{Kind: KindChatSession, Connection: in.ConnectionID, Project: owner, Cost: in.Budget}

		out, err := approval.Evaluate(ctx, st, action, time.UnixMilli(now))
		if err != nil {
			return err
		}

		if out.Verdict == core.Refused {
			return forCaller(c, costCeilingError(out.Refusal))
		}

		if err := s.checkQueueShare(ctx, st, &c); err != nil {
			return err
		}

		row := approval.Row{
			ID:           s.newIDs("apr"),
			Actor:        c.Actor,
			OwnerUserID:  c.OwnerUserID,
			Kind:         KindChatSession,
			Summary:      in.Summary,
			ConnectionID: in.ConnectionID,
			ProjectID:    in.ProjectID,
			PayloadRef:   chatRefPrefix + in.SessionID,
			Estimate:     in.Budget,
			State:        approval.StatePending,
			CreatedMs:    now,
			ExpiresMs:    now + approval.ExpireAfter.Milliseconds(),
		}

		if err := st.InsertRequest(ctx, &row); err != nil {
			return err
		}

		id = row.ID
		requested := approval.View(&row)

		tx.AfterCommit(func() {
			s.emit(Event{Type: EventApprovalRequested, Approval: &requested, Owner: row.OwnerUserID, At: s.now()})
		})

		details := map[string]any{"kind": row.Kind, "connection_id": in.ConnectionID, "estimate": in.Budget}

		if out.Verdict == core.NeedsPerson {
			return s.auditApproval(ctx, tx, now, c.Actor, "approval.request", &row, details)
		}

		if err := s.approve(ctx, tx, &row, "", out.RuleID, now); err != nil {
			return err
		}

		approved = true
		decided := approval.View(&row)

		tx.AfterCommit(func() {
			s.emit(Event{Type: EventApprovalDecided, Approval: &decided, Owner: row.OwnerUserID, At: s.now()})
		})

		details["rule"] = out.RuleID

		return s.auditApproval(ctx, tx, now, c.Actor, "approval.auto", &row, details)
	})
	if err != nil {
		return "", false, approvalError(err)
	}

	return id, approved, nil
}

// chatBudgetDecided is what deciding the request of a budget does to its session, after the decision committed:
// the session that waited starts to accept messages, or ends. A request that is gone is a session that was
// deleted: nothing to tell.
func (s *svc) chatBudgetDecided(row *approval.Row, approved bool) {
	id, ok := chatSessionRef(row.PayloadRef)
	if !ok || s.agents == nil {
		return
	}

	s.agents.BudgetDecided(id, approved)
}

// The refusals of a step, each a reason of core/chat.
var (
	errBudgetExhausted = errors.New("the approved budget of the session is used up")
)

// ChatStepReserve is what the runner asks before every model request (SDD-015 section 12): in one write
// transaction it sums what the session has used, refuses an estimate that does not fit the rest of the budget,
// checks the ceilings, and writes the reserved entry. Two turns that run together are serialised by the write
// transaction, so they cannot both fit what is left of one budget. The ceiling refusal is returned as the
// service error; the caller maps it to the reason of the turn.
func (s *svc) ChatStepReserve(ctx context.Context, sess *ChatStepSession, n int, estimate int64) error {
	return s.store.Write(ctx, func(ctx context.Context, tx Tx) error {
		st, now := tx.Approvals(), s.nowMs()

		req, err := st.GetRequest(ctx, sess.BudgetRequest)
		if err != nil {
			return err
		}

		if req.State != approval.StateApproved {
			return errBudgetNotApproved
		}

		used, err := st.Committed(ctx, sess.BudgetRequest)
		if err != nil {
			return err
		}

		// The budget is the amount that was approved. It is compared by a difference: a saturated estimate added to
		// what is used would overflow to a negative number, which fits any budget.
		if estimate < 0 || estimate > req.Estimate.Micros-used {
			return errBudgetExhausted
		}

		owner, err := costProject(ctx, tx, sess.ProjectID)
		if err != nil {
			return err
		}

		action := core.Action{
			Kind: KindChatStep, Connection: sess.ConnectionID, Project: owner,
			Cost: core.Money{Micros: estimate, Currency: sess.BudgetCurrency},
		}

		out, err := approval.Evaluate(ctx, st, action, time.UnixMilli(now))
		if err != nil {
			return err
		}

		if out.Verdict == core.Refused {
			return &stepCeilingError{err: costCeilingError(out.Refusal)}
		}

		return st.Reserve(ctx, &approval.Entry{
			ID:             s.newIDs("led"),
			RequestID:      sess.BudgetRequest,
			JobID:          stepKey(sess.SessionID, n),
			ConnectionID:   sess.ConnectionID,
			ProjectID:      sess.ProjectID,
			Kind:           KindChatStep,
			Currency:       sess.BudgetCurrency,
			EstimateMicros: estimate,
			Day:            approval.Day(time.UnixMilli(now)),
			CreatedMs:      now,
		})
	})
}

// ChatStepSession is what the reservation of a step needs to know of its session.
type ChatStepSession struct {
	SessionID      string
	ProjectID      string
	ConnectionID   string
	BudgetRequest  string
	BudgetMicros   int64
	BudgetCurrency string
}

var errBudgetNotApproved = errors.New("the budget of the session is not approved")

type stepCeilingError struct{ err *Error }

func (e *stepCeilingError) Error() string { return e.err.Error() }
func (e *stepCeilingError) Unwrap() error { return e.err }

// ChatStepSettle records the real cost of a step. A step that was sent and reports no usage is settled at its
// estimate by the caller (never zero); a step that failed before the provider read the request is released.
func (s *svc) ChatStepSettle(ctx context.Context, sessionID string, n int, actual int64) error {
	return s.store.Write(ctx, func(ctx context.Context, tx Tx) error {
		_, err := tx.Approvals().Settle(ctx, stepKey(sessionID, n), max(actual, 0), s.nowMs())

		return err
	})
}

// ChatStepRelease gives back the reservation of a step that was never sent.
func (s *svc) ChatStepRelease(ctx context.Context, sessionID string, n int) error {
	return s.store.Write(ctx, func(ctx context.Context, tx Tx) error {
		_, err := tx.Approvals().Release(ctx, stepKey(sessionID, n), s.nowMs())

		return err
	})
}

// ChatBudgetLeft is what is left of the budget of a session, for the panel.
func (s *svc) ChatBudgetLeft(ctx context.Context, sess *ChatStepSession) (int64, error) {
	used, err := s.store.Approvals().Committed(ctx, sess.BudgetRequest)
	if err != nil {
		return 0, err
	}

	return max(sess.BudgetMicros-used, 0), nil
}

// chatBudgetWithdraw rejects the request of a budget that no session waits for, so a person is not asked to approve
// a chat that is gone. A request that was decided is left as it is, and nothing is written. It tells the session
// nothing: it ended, or never started.
func (s *svc) chatBudgetWithdraw(ctx context.Context, requestID string) {
	// Read first: a session that ends because its request was rejected ends inside the hooks of that commit.
	if row, err := s.store.Approvals().GetRequest(ctx, requestID); err != nil || row.State != approval.StatePending {
		return
	}

	if err := s.store.Write(ctx, func(ctx context.Context, tx Tx) error {
		row, err := tx.Approvals().GetRequest(ctx, requestID)
		if err != nil {
			return err
		}

		const why = "the chat ended before its budget was decided"

		now := s.nowMs()

		ok, err := tx.Approvals().Decide(ctx, row.ID, approval.StateRejected, "system", "", why, now)
		if err != nil || !ok {
			return err
		}

		row.State, row.DecidedBy, row.Reason, row.DecidedMs = approval.StateRejected, "system", why, &now
		view := approval.View(&row)

		tx.AfterCommit(func() {
			s.emit(Event{Type: EventApprovalDecided, Approval: &view, Owner: row.OwnerUserID, At: s.now()})
		})

		return s.auditApproval(ctx, tx, now, "system", "approval.cancel", &row, map[string]any{"reason": why})
	}); err != nil {
		s.log.WarnContext(ctx, "the budget request of a chat that ended was not withdrawn", "error", err)
	}
}

// sweepChatBudgets withdraws the budget requests a dead server left waiting: their sessions ended with it.
func (s *svc) sweepChatBudgets(ctx context.Context) {
	var ids []string

	for {
		rows, total, err := s.store.Approvals().ListRequests(ctx, approval.Filter{
			State: approval.StatePending, Offset: len(ids), Limit: maxApprovalLimit,
		})
		if err != nil {
			s.log.WarnContext(ctx, "the budget requests of the last run were not read", "error", err)

			return
		}

		for i := range rows {
			id := ""
			if rows[i].Kind == KindChatSession {
				id = rows[i].ID
			}

			ids = append(ids, id)
		}

		if len(rows) == 0 || len(ids) >= total {
			break
		}
	}

	for _, id := range ids {
		if id != "" {
			s.chatBudgetWithdraw(ctx, id)
		}
	}
}

// sweepChatSteps settles, at their estimate, the steps a dead server left reserved: no live session owns them, and
// the provider may have billed the request. It runs once at start-up (SDD-015 section 12).
func (s *svc) sweepChatSteps(ctx context.Context) {
	if err := s.store.Write(ctx, func(ctx context.Context, tx Tx) error {
		_, err := tx.Approvals().SettleReservedAtEstimate(ctx, KindChatStep, s.nowMs())

		return err
	}); err != nil {
		s.log.WarnContext(ctx, "the chat steps of the last run were not settled", "error", err)
	}
}
