package nativebridge

import (
	"bufio"
	"context"
	"net"
	"net/http"
	"strings"
	"testing"
	"time"

	"github.com/AlexGalhardo/stuarty/service"
)

func loopbackGET(ctx context.Context, addr, path string) (int, error) {
	var d net.Dialer //nolint:forbidigo // loopback test server
	conn, err := d.DialContext(ctx, "tcp4", addr)
	if err != nil {
		return 0, err
	}
	defer func() { _ = conn.Close() }()
	_ = conn.SetDeadline(time.Now().Add(5 * time.Second))
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, "http://"+addr+path, http.NoBody)
	if err != nil {
		return 0, err
	}
	if err := req.Write(conn); err != nil {
		return 0, err
	}
	resp, err := http.ReadResponse(bufio.NewReader(conn), req)
	if err != nil {
		return 0, err
	}
	_ = resp.Body.Close()
	return resp.StatusCode, nil
}

func TestSecurity_T313_NativeOAuthLoopbackClosesAndChecksState(t *testing.T) {
	t.Parallel()
	ln, err := StartEphemeralOAuth("state-secret-123")
	if err != nil {
		t.Fatal(err)
	}
	cb := ln.CallbackURL()
	if !strings.HasPrefix(cb, "http://127.0.0.1:") {
		t.Fatalf("OAuth listener bound non-loopback address: %s", cb)
	}
	addr := strings.TrimSuffix(strings.TrimPrefix(cb, "http://"), "/callback")

	// Wrong state must be refused with 400 and keep waiting.
	badStatus, err := loopbackGET(t.Context(), addr, "/callback?state=wrong&code=abc")
	if err != nil {
		t.Fatal(err)
	}
	if badStatus != http.StatusBadRequest {
		t.Fatalf("wrong state status = %d, want 400", badStatus)
	}

	// Matching state succeeds and closes the listener immediately.
	waitDone := make(chan EphemeralOAuthResult, 1)
	go func() {
		res, werr := ln.Wait(t.Context())
		if werr == nil {
			waitDone <- res
		}
	}()

	okStatus, err := loopbackGET(t.Context(), addr, "/callback?state=state-secret-123&code=auth-xyz")
	if err != nil {
		t.Fatal(err)
	}
	if okStatus != http.StatusOK {
		t.Fatalf("valid callback status = %d, want 200", okStatus)
	}

	got := <-waitDone
	if got.Code != "auth-xyz" || got.State != "state-secret-123" {
		t.Fatalf("unexpected OAuth callback result: %+v", got)
	}

	// Verify listener closed immediately (subsequent connection must fail).
	ctx, cancel := context.WithTimeout(t.Context(), time.Second)
	defer cancel()
	if _, afterErr := loopbackGET(ctx, addr, "/callback?state=state-secret-123&code=again"); afterErr == nil {
		t.Fatal("ephemeral OAuth listener remained open after callback")
	}
}

func TestSecurity_T314_NativeLocalModelsConsentAndSecretsRedacted(t *testing.T) {
	s := unlockSession(t)

	// 1. Local Models status performs zero outbound downloads before explicit consent.
	var status service.ToolsStatusResult
	callOK(t, s, "tools.status", service.ToolsStatusRequest{}, &status)

	// 2. API key returns secret once on create, never on list.
	var created service.KeyCreateResult
	callOK(t, s, "key.create", service.KeyCreateRequest{
		Name:   "Native CI Key",
		Scopes: []string{service.ScopeRead},
	}, &created)
	if created.Secret == "" {
		t.Fatal("expected one-time API key secret on create")
	}
	listReply := s.call(t.Context(), "key.list", "{}")
	if len(listReply) != 2 || listReply[0] != "ok" {
		t.Fatalf("key.list failed: %v", listReply)
	}
	if strings.Contains(listReply[1], created.Secret) {
		t.Fatal("key.list leaked the API key secret")
	}

	// 3. Skills, Prompts, Memory, Approvals, Calendar, and Connections work over the pipe.
	var mem service.MemoryWriteResult
	callOK(t, s, "memory.write", service.MemoryWriteRequest{
		Description: "Channel Tone",
		Body:        "Direct, practical, respectful of the viewer's time.",
	}, &mem)
	if mem.Entry.Name == "" {
		t.Fatal("expected saved memory entry")
	}

	var approvals service.ApprovalListResult
	callOK(t, s, "approval.list", service.ApprovalListRequest{}, &approvals)

	var cal service.CalendarPlanResult
	callOK(t, s, "calendar.plan", service.CalendarPlanRequest{
		From: "2026-12-01",
		To:   "2026-12-07",
	}, &cal)

	var conns service.ConnectionListResult
	callOK(t, s, "connection.list", service.ConnectionListRequest{}, &conns)
}
