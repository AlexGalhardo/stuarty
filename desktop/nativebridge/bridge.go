// Package nativebridge serves Stuarty's native desktop over inherited pipes.
package nativebridge

import (
	"context"
	"errors"
	"io"
	"log/slog"
	"os"
	"path/filepath"
	"strconv"
	"sync/atomic"

	rules "github.com/AlexGalhardo/stuarty/core/account"
	"github.com/AlexGalhardo/stuarty/core/command"
	desktopservice "github.com/AlexGalhardo/stuarty/desktop/service"
	"github.com/AlexGalhardo/stuarty/service"
	"github.com/AlexGalhardo/stuarty/service/account"
	"github.com/AlexGalhardo/stuarty/service/config"
	"github.com/AlexGalhardo/stuarty/service/workspace"
	"github.com/AlexGalhardo/stuarty/web/app/owner"
)

const protocolVersion = "1"

type session struct {
	getenv          func(string) string
	owner           *owner.Owner
	workCancel      context.CancelFunc
	workDone        <-chan struct{}
	projectRevision *atomic.Uint64
	revealFn        func(path string) error
	pickFilesFn     func(title, filter string, multi bool) ([]string, error)
	registrar       desktopservice.Registrar
}

// Serve handles one desktop session using exclusively the supplied pipes. EOF
// closes the owner even if the desktop process dies without sending a command.
func Serve(ctx context.Context, in io.Reader, out io.Writer, getenv func(string) string) (retErr error) {
	s := session{getenv: getenv}
	defer func() { retErr = errors.Join(retErr, s.close()) }()

	hello, err := readFrame(in)
	if err != nil {
		return err
	}
	if len(hello) != 2 || hello[0] != "hello" || hello[1] != protocolVersion {
		return writeFrame(out, []string{"error", command.CodeValidation})
	}
	if err := writeFrame(out, []string{"ok", protocolVersion}); err != nil {
		return err
	}

	for {
		fields, err := readFrame(in)
		if errors.Is(err, io.EOF) {
			return nil
		}
		if err != nil {
			return err
		}
		reply := s.request(ctx, fields)
		clear(fields)
		err = writeFrame(out, reply)
		clear(reply)
		if err != nil {
			return err
		}
	}
}

func (s *session) request(ctx context.Context, fields []string) []string {
	op, args := fields[0], fields[1:]
	switch op {
	case "open":
		if len(args) == 1 {
			if err := s.open(ctx, args[0]); err != nil {
				return failure(err)
			}
			return s.status()
		}
	case "status", "activity", "lock", "home":
		if len(args) == 0 {
			return s.read(ctx, op)
		}
	case "create", "login", "recover":
		if len(args) == map[string]int{"create": 4, "login": 2, "recover": 3}[op] {
			return s.authenticate(ctx, op, args)
		}
	case "call":
		if len(args) == 2 {
			return s.call(ctx, args[0], args[1])
		}
	}
	return []string{"error", command.CodeValidation}
}

func (s *session) read(ctx context.Context, op string) []string {
	if s.owner == nil {
		return []string{"error", command.CodeInvalidState}
	}
	switch op {
	case "activity":
		s.owner.Account.Touch()
	case "lock":
		s.owner.Account.Lock()
	case "home":
		if s.owner.Account.State() != account.StateUnlocked {
			return []string{"error", service.CodeLocked}
		}
		ctx = service.WithCaller(ctx, service.Caller{Actor: "local:ui", Scopes: []string{service.ScopeRead}})
		var request service.ProjectListRequest
		request.Limit = 12
		result, err := s.owner.Service.ProjectList(ctx, request)
		if err != nil {
			return failure(err)
		}
		reply := []string{"ok"}
		for i := range result.Projects {
			reply = append(reply, result.Projects[i].Name)
		}
		return reply
	}
	return s.status()
}

func (s *session) authenticate(ctx context.Context, op string, args []string) []string {
	if s.owner == nil {
		return []string{"error", command.CodeInvalidState}
	}
	m := s.owner.Account
	switch op {
	case "create":
		if len(args) != 4 {
			return []string{"error", command.CodeValidation}
		}
		key, err := s.owner.CreateLocalAccount(ctx, rules.Input{
			Username: args[0], Email: args[1], Password: args[2], Confirmation: args[3],
		})
		if err != nil {
			return failure(err)
		}
		return []string{"ok", key, s.owner.Dir.FormerCopy(), m.Username()}
	case "login":
		if len(args) != 2 {
			return []string{"error", command.CodeValidation}
		}
		if err := m.Login(ctx, args[0], args[1]); err != nil {
			return failure(err)
		}
	case "recover":
		if len(args) != 3 {
			return []string{"error", command.CodeValidation}
		}
		if err := m.Recover(ctx, args[0], args[1], args[2]); err != nil {
			return failure(err)
		}
	}
	return s.status()
}

func (s *session) status() []string {
	m := s.owner.Account
	state := m.State()
	revision := uint64(0)
	if state == account.StateUnlocked {
		revision = s.projectRevision.Load()
	}
	return []string{"ok", string(state), m.Username(), string(s.owner.Dir), strconv.FormatUint(revision, 10)}
}

func (s *session) open(ctx context.Context, path string) error {
	if path != "" && !filepath.IsAbs(path) {
		return &workspace.Error{Code: command.CodeValidation}
	}
	if s.owner != nil && (path == "" || filepath.Clean(path) == string(s.owner.Dir)) {
		s.owner.Account.Lock()
		return nil
	}

	env := func(key string) string {
		if key == workspace.EnvHome && path != "" {
			return path
		}
		if s.getenv != nil {
			return s.getenv(key)
		}
		return os.Getenv(key)
	}
	projects := new(atomic.Uint64)
	o, err := owner.Open(ctx, owner.Config{
		Getenv:   env,
		Resolved: config.Resolved{Mode: config.ModeLocal},
		Log:      slog.New(slog.DiscardHandler),
		OnEvent: func(event service.Event) {
			switch event.Type {
			case "project.updated", "batch.committed", "asset.updated", "image.updated",
				"job.updated", "approval.requested", "approval.decided", "publication.updated":
				projects.Add(1)
			}
		},
	})
	if err != nil {
		return err
	}
	if err := s.close(); err != nil {
		return errors.Join(err, o.Close())
	}
	workCtx, workCancel := context.WithCancel(context.WithoutCancel(ctx))
	workDone := make(chan struct{})
	go func() {
		defer close(workDone)
		_ = o.Work(workCtx)
	}()
	s.owner = o
	s.workCancel = workCancel
	s.workDone = workDone
	s.projectRevision = projects
	return nil
}

func (s *session) close() error {
	if s.owner == nil {
		return nil
	}
	if s.workCancel != nil {
		s.workCancel()
		s.workCancel = nil
	}
	if s.workDone != nil {
		<-s.workDone
		s.workDone = nil
	}
	o := s.owner
	s.owner = nil
	s.projectRevision = nil
	return o.Close()
}

func failure(err error) []string {
	if e, ok := errors.AsType[*account.ValidationError](err); ok {
		reply := []string{"error", command.CodeValidation}
		for _, problem := range e.Problems {
			reply = append(reply, problem.Field, problem.Reason)
		}
		return reply
	}
	if e, ok := errors.AsType[*account.RateLimitedError](err); ok {
		return []string{"error", service.CodeRateLimited, strconv.Itoa(int(e.RetryAfter.Seconds()) + 1)}
	}
	if e, ok := errors.AsType[*service.Error](err); ok {
		return []string{"error", e.Code}
	}
	if e, ok := errors.AsType[*workspace.Error](err); ok {
		return []string{"error", e.Code}
	}
	switch {
	case errors.Is(err, account.ErrWrongPassword), errors.Is(err, account.ErrWrongRecoveryKey):
		return []string{"error", service.CodeUnauthorized}
	case errors.Is(err, account.ErrLocked):
		return []string{"error", service.CodeLocked}
	case errors.Is(err, account.ErrExists):
		return []string{"error", command.CodeInvalidState}
	case errors.Is(err, account.ErrNoAccount):
		return []string{"error", command.CodeNotFound}
	case errors.Is(err, workspace.ErrUnusablePath):
		return []string{"error", command.CodeValidation}
	default:
		return []string{"error", command.CodeInternal}
	}
}
