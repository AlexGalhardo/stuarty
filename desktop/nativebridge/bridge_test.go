package nativebridge

import (
	"bytes"
	"encoding/binary"
	"io"
	"os"
	"path/filepath"
	"slices"
	"testing"
	"time"

	"github.com/AlexGalhardo/stuarty/service"
	"github.com/AlexGalhardo/stuarty/service/workspace"
)

type testBridge struct {
	in   *io.PipeWriter
	out  *io.PipeReader
	done <-chan error
}

func startBridge(t *testing.T, env func(string) string) *testBridge {
	t.Helper()
	requests, in := io.Pipe()
	out, responses := io.Pipe()
	done := make(chan error, 1)
	go func() {
		defer requests.Close()
		defer responses.Close()
		done <- Serve(t.Context(), requests, responses, env)
	}()
	b := &testBridge{in: in, out: out, done: done}
	t.Cleanup(func() {
		_ = in.Close()
		_ = out.Close()
	})
	b.want(t, []string{"ok", "1"}, "hello", "1")
	return b
}

func (b *testBridge) call(t *testing.T, request ...string) []string {
	t.Helper()
	if err := writeFrame(b.in, request); err != nil {
		t.Fatal(err)
	}
	reply, err := readFrame(b.out)
	if err != nil {
		t.Fatal(err)
	}
	return reply
}

func (b *testBridge) want(t *testing.T, expected []string, request ...string) {
	t.Helper()
	if received := b.call(t, request...); !slices.Equal(expected, received) {
		t.Errorf("%s: response shape or status differs", request[0])
	}
}

func (b *testBridge) close(t *testing.T) {
	t.Helper()
	_ = b.in.Close()
	if err := <-b.done; err != nil {
		t.Fatal(err)
	}
}

func workspaceEnv(t *testing.T) (string, func(string) string) {
	t.Helper()
	temp := t.TempDir()
	path := filepath.Join(temp, "studio")
	return path, func(name string) string {
		switch name {
		case workspace.EnvHome:
			return path
		case "STUARTY_MASTER_KEY_FILE":
			return filepath.Join(temp, "master.key")
		case "STUARTY_MIN_FREE_BYTES":
			return "1"
		default:
			return ""
		}
	}
}

func TestSecurity_T310_NativeBridgeLocksServiceAndKeepsAccountSecretsPrivate(t *testing.T) {
	path, env := workspaceEnv(t)
	b := startBridge(t, env)
	b.want(t, []string{"ok", "none", "", path, "0"}, "open", "")
	b.want(t, []string{"error", service.CodeLocked}, "home")
	password := "Correct-Horse-9"
	recovery := b.call(t, "create", "stuart", "stuart@example.com", password, password)
	if len(recovery) != 4 || recovery[0] != "ok" || recovery[1] == "" || recovery[3] != "stuart" {
		t.Fatal("account creation did not return a one-time recovery key")
	}
	b.want(t, []string{"ok", "locked", "stuart", path, "0"}, "status")
	b.want(t, []string{"error", service.CodeLocked}, "home")
	b.want(t, []string{"error", service.CodeUnauthorized}, "login", "stuart", "bad-password")
	b.want(t, []string{"ok", "unlocked", "stuart", path, "0"}, "login", "stuart", password)
	b.want(t, []string{"ok"}, "home")
	b.want(t, []string{"ok", "locked", "stuart", path, "0"}, "lock")
	b.want(t, []string{"error", service.CodeLocked}, "home")
	b.want(t, []string{"error", "E_VALIDATION"}, "home", "admin")
	b.want(t, []string{"ok", "unlocked", "stuart", path, "0"},
		"recover", recovery[1], "Another-Horse-8", "Another-Horse-8")
	b.want(t, []string{"ok", "locked", "stuart", path, "0"}, "lock")
	b.want(t, []string{"error", service.CodeUnauthorized}, "login", "stuart", password)
	b.close(t)

	for _, name := range []string{"db.sqlite", "vault.json"} {
		data, err := os.ReadFile(filepath.Join(path, name))
		if os.IsNotExist(err) && name == "vault.json" {
			continue
		}
		if err != nil {
			t.Fatal(err)
		}
		if bytes.Contains(data, []byte(password)) || bytes.Contains(data, []byte(recovery[1])) {
			t.Errorf("%s contains an account secret in clear text", name)
		}
	}
}

func TestSecurity_T311_NativeBridgeKeepsTheWorkspaceBarrierAndLock(t *testing.T) {
	path, env := workspaceEnv(t)
	b := startBridge(t, env)
	b.want(t, []string{"ok", "none", "", path, "0"}, "open", "")
	other := startBridge(t, env)
	other.want(t, []string{"error", workspace.CodeWorkspaceLocked}, "open", path)
	other.want(t, []string{"error", workspace.CodeInvalidState}, "status")
	if _, err := os.Stat(filepath.Join(path, "runtime.json")); !os.IsNotExist(err) {
		t.Fatal("the native helper advertised a public runtime")
	}
	b.close(t)
	other.want(t, []string{"ok", "none", "", path, "0"}, "open", path)

	defaultHome, err := os.UserHomeDir()
	if err != nil {
		t.Fatal(err)
	}
	other.want(t, []string{"error", workspace.CodeInvalidState}, "open", filepath.Join(defaultHome, ".stuarty"))
	other.want(t, []string{"ok", "none", "", path, "0"}, "status")

	next := filepath.Join(t.TempDir(), "other-studio")
	other.want(t, []string{"ok", "none", "", next, "0"}, "open", next)
	b = startBridge(t, env)
	b.want(t, []string{"ok", "none", "", path, "0"}, "open", path)
	b.close(t)
	other.close(t)
}

func TestSecurity_T312_NativeBridgeRefusesMalformedFrames(t *testing.T) {
	for _, data := range [][]byte{
		binary.BigEndian.AppendUint32(nil, maxFrame+1),
		{0, 0, 0, 4, 0, 0, 0, 1},
		{0, 0, 0, 5, 0, 0, 0, 1, 0xff},
	} {
		if _, err := readFrame(bytes.NewReader(data)); err == nil {
			t.Fatal("native reader accepted a malformed frame")
		}
	}
}

func TestNativeBridgeInvalidatesHomeAfterACommittedProjectChange(t *testing.T) {
	path, env := workspaceEnv(t)
	s := session{getenv: env}
	if err := s.open(t.Context(), path); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		if err := s.close(); err != nil {
			t.Error(err)
		}
	})

	password := "Correct-Horse-9"
	created := s.authenticate(t.Context(), "create", []string{"stuart", "stuart@example.com", password, password})
	if created[0] != "ok" || s.authenticate(t.Context(), "login", []string{"stuart", password})[0] != "ok" {
		t.Fatal("test account did not unlock")
	}

	ctx := service.WithCaller(t.Context(), service.Caller{Actor: "local:ui", Scopes: service.AllScopes, Browser: true})
	project, err := s.owner.Service.ProjectCreate(ctx, service.ProjectCreateRequest{
		Name:        "Launch",
		Description: "A presentation of what we are creating and the audience this short production serves.",
		Goal: service.ProjectGoal{
			Specific:   "Publish a first studio video",
			Measurable: "Create one complete edited video",
			Achievable: "Film and edit using available resources",
			Relevant:   "Introduce the work to the audience",
			TimeBound:  "Finish the draft by the end of the week",
			Due:        time.Now().AddDate(1, 0, 0).Format(time.DateOnly),
		},
	})
	if err != nil {
		t.Fatal(err)
	}
	if got := s.read(t.Context(), "home"); !slices.Equal(got, []string{"ok", "Launch"}) {
		t.Fatalf("unexpected home before trash: %v", got)
	}

	before := s.status()[4]
	if _, err := s.owner.Service.ProjectTrash(
		ctx,
		service.ProjectTrashRequest{ProjectID: project.ProjectID},
	); err != nil {
		t.Fatal(err)
	}
	if before == s.status()[4] {
		t.Fatal("a committed project event did not invalidate the home view")
	}
	if got := s.read(t.Context(), "home"); !slices.Equal(got, []string{"ok"}) {
		t.Fatalf("unexpected home after trash: %v", got)
	}
	if got := s.read(t.Context(), "lock"); got[4] != "0" {
		t.Fatal("locked accounts can observe project activity")
	}
}
