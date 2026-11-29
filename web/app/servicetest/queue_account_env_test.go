package servicetest

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"sync"
	"sync/atomic"
	"testing"

	"github.com/AlexGalhardo/stuarty/service"
	"github.com/AlexGalhardo/stuarty/service/account"
	"github.com/AlexGalhardo/stuarty/service/vault"
)

// studio is the account of a workspace as the service sees it (ADR-0052): a store whose fields are sealed with a key
// that a test takes away and gives back, the Lifecycle that tells the service when that happens, and the Gate that
// closes while the keys are being put back. It counts what the queue does with the jobs, so a test can say how many
// times a job was claimed and how many times it was handed to the queue.
type studio struct {
	seal *lockable

	mu        sync.Mutex
	onLock    []func()
	onUnlock  []func()
	opening   atomic.Bool
	enqueued  []string
	claims    atomic.Int32
	claimedBy map[string]int
	claimHook atomic.Pointer[func()]
	// failReads is how many of the next reads of a job fail, and failEnqueues how many of the next messages cannot be
	// written.
	failReads, failEnqueues atomic.Int32
	// readHook runs after each read of a job with what was read, and finishHook before each end of a job with the
	// state it is about to reach; cancelHook runs before each request to cancel a job.
	readHook   atomic.Pointer[func(service.JobRow)]
	finishHook atomic.Pointer[func(string)]
	cancelHook atomic.Pointer[func()]
}

// studioKeys is the master key of the vault of a workspace with an account: gone while the studio is locked.
type studioKeys struct {
	vault.KeyProvider
	s *studio
}

func (k studioKeys) Load() ([]byte, error) {
	if k.s.seal.locked.Load() {
		return nil, vault.ErrKeyNotFound
	}

	return k.KeyProvider.Load()
}

// vault is the vault of the credentials, whose key the studio takes away when it locks; a nil studio never does.
func (s *studio) vault(path string) *vault.Vault {
	keys := vault.KeyProvider(vault.NewMemoryProvider(nil))
	if s == nil {
		return vault.Open(path, keys)
	}

	v := vault.Open(path, studioKeys{keys, s})
	s.OnLock(v.Forget)

	return v
}

// afterClaim runs fn right after each claim that succeeds, before the job reads its input; nil takes it away.
func (s *studio) afterClaim(fn func()) {
	if fn == nil {
		s.claimHook.Store(nil)

		return
	}

	s.claimHook.Store(&fn)
}

func newStudio(tb testing.TB) *studio {
	tb.Helper()

	keys, err := account.NewKeySealer(bytes.Repeat([]byte{9}, account.KeySize))
	if err != nil {
		tb.Fatal(err)
	}

	return &studio{seal: &lockable{Sealer: keys}, claimedBy: map[string]int{}}
}

// attach puts the account in the options of the service, before it is built, and returns the store it must use.
func (s *studio) attach(e *env, o *service.Options) service.Store {
	e.store.SetSealer(s.seal)

	o.Lifecycle, o.Gate = s, s

	return claimCounter{Store: o.Store, s: s}
}

// watch records every message the service hands to the queue.
func (s *studio) watch(inner service.Enqueuer) service.Enqueuer { return watched{inner: inner, s: s} }

// Check is the Gate: closed while locked and while the functions of an unlock still run.
func (s *studio) Check() error {
	if s.seal.locked.Load() || s.opening.Load() {
		return errors.New("locked")
	}

	return nil
}

func (s *studio) OnLock(fn func()) {
	s.mu.Lock()
	defer s.mu.Unlock()

	s.onLock = append(s.onLock, fn)
}

func (s *studio) OnUnlock(fn func()) {
	s.mu.Lock()
	defer s.mu.Unlock()

	s.onUnlock = append(s.onUnlock, fn)
}

// lock takes the key away, as a sign-out, the idle lock or a start with an account does.
func (s *studio) lock() {
	s.seal.locked.Store(true)

	s.mu.Lock()
	hooks := append([]func(){}, s.onLock...)
	s.mu.Unlock()

	for _, fn := range hooks {
		fn()
	}
}

// unlock puts the key back and runs the functions of the sign-in with the gate closed, as account.Manager does.
func (s *studio) unlock() {
	s.seal.locked.Store(false)
	s.opening.Store(true)

	defer s.opening.Store(false)

	s.mu.Lock()
	hooks := append([]func(){}, s.onUnlock...)
	s.mu.Unlock()

	for _, fn := range hooks {
		fn()
	}
}

// handedToTheQueue is how many times the service handed the job to the queue.
func (s *studio) handedToTheQueue(jobID string) int {
	s.mu.Lock()
	defer s.mu.Unlock()

	n := 0

	for _, id := range s.enqueued {
		if id == jobID {
			n++
		}
	}

	return n
}

// claimsOf is how many times the job was claimed.
func (s *studio) claimsOf(jobID string) int {
	s.mu.Lock()
	defer s.mu.Unlock()

	return s.claimedBy[jobID]
}

type watched struct {
	inner service.Enqueuer
	s     *studio
}

func (w watched) Enqueue(ctx context.Context, tx service.Tx, kind, jobID string) error {
	w.s.mu.Lock()
	w.s.enqueued = append(w.s.enqueued, jobID)
	w.s.mu.Unlock()

	if w.s.failEnqueues.Add(-1) >= 0 {
		return errors.New("the message cannot be written")
	}

	w.s.failEnqueues.Store(0)

	return w.inner.Enqueue(ctx, tx, kind, jobID)
}

type claimCounter struct {
	service.Store
	s *studio
}

func (c claimCounter) Jobs() service.JobRepo { return claimedJobs{c.Store.Jobs(), c.s} }

type claimedJobs struct {
	service.JobRepo
	s *studio
}

// Get fails the next reads that a test asked to fail, with the error of a store that cannot be read.
func (j claimedJobs) Get(ctx context.Context, id string) (service.JobRow, error) {
	for {
		n := j.s.failReads.Load()
		if n <= 0 {
			break
		}

		if j.s.failReads.CompareAndSwap(n, n-1) {
			return service.JobRow{}, errors.New("the store cannot be read")
		}
	}

	row, err := j.JobRepo.Get(ctx, id)
	if hook := j.s.readHook.Load(); hook != nil && err == nil {
		(*hook)(row)
	}

	return row, err
}

func (j claimedJobs) Finish(
	ctx context.Context, id, state string, result, errJSON json.RawMessage, now int64,
) (bool, error) {
	if hook := j.s.finishHook.Load(); hook != nil {
		(*hook)(state)
	}

	return j.JobRepo.Finish(ctx, id, state, result, errJSON, now)
}

func (j claimedJobs) RequestCancel(ctx context.Context, id string, now int64) (service.JobRow, error) {
	if hook := j.s.cancelHook.Load(); hook != nil {
		(*hook)()
	}

	return j.JobRepo.RequestCancel(ctx, id, now)
}

func (j claimedJobs) Claim(ctx context.Context, id string, now int64) (bool, error) {
	ok, err := j.JobRepo.Claim(ctx, id, now)
	if ok {
		if hook := j.s.claimHook.Load(); hook != nil {
			(*hook)()
		}

		j.s.claims.Add(1)

		j.s.mu.Lock()
		j.s.claimedBy[id]++
		j.s.mu.Unlock()
	}

	return ok, err
}
