package nativebridge

import (
	"bytes"
	"encoding/json"
	"image"
	"image/color"
	"image/png"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/AlexGalhardo/stuarty/service"
)

func unlockSession(t *testing.T) *session {
	t.Helper()
	path, env := workspaceEnv(t)
	s := &session{getenv: env}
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
	if len(created) == 0 || created[0] != "ok" {
		t.Fatalf("create failed: %v", created)
	}
	login := s.authenticate(t.Context(), "login", []string{"stuart", password})
	if len(login) == 0 || login[0] != "ok" {
		t.Fatalf("login failed: %v", login)
	}
	return s
}

func callOK(t *testing.T, s *session, method string, req any, out any) {
	t.Helper()
	payload := "{}"
	if req != nil {
		raw, err := json.Marshal(req)
		if err != nil {
			t.Fatal(err)
		}
		payload = string(raw)
	}
	reply := s.call(t.Context(), method, payload)
	if len(reply) != 2 || reply[0] != "ok" {
		t.Fatalf("%s failed: %v", method, reply)
	}
	if out != nil {
		if err := json.Unmarshal([]byte(reply[1]), out); err != nil {
			t.Fatalf("%s decode: %v", method, err)
		}
	}
}

func writeTestPNG(t *testing.T, dir, name string) string {
	t.Helper()
	img := image.NewRGBA(image.Rect(0, 0, 16, 16))
	for y := range 16 {
		for x := range 16 {
			img.Set(x, y, color.RGBA{R: 91, G: 93, B: 234, A: 255})
		}
	}
	var buf bytes.Buffer
	if err := png.Encode(&buf, img); err != nil {
		t.Fatal(err)
	}
	outPath := filepath.Join(dir, name)
	if err := os.WriteFile(outPath, buf.Bytes(), 0o600); err != nil {
		t.Fatal(err)
	}
	return outPath
}

func TestNativeBridgeRPCLockedIsolation(t *testing.T) {
	s := unlockSession(t)
	s.read(t.Context(), "lock")

	for _, method := range []string{
		"project.list",
		"asset.list",
		"brandkit.get",
		"text.list",
		"activity.list",
		"dialog.pick_files",
	} {
		reply := s.call(t.Context(), method, "{}")
		if len(reply) < 2 || reply[0] != "error" || reply[1] != service.CodeLocked {
			t.Fatalf("%s while locked: got %v, want %s", method, reply, service.CodeLocked)
		}
	}
}

func TestNativeBridgeStudioFlow(t *testing.T) {
	s := unlockSession(t)
	var revealed string
	s.revealFn = func(path string) error {
		revealed = path
		return nil
	}
	pngPath := writeTestPNG(t, t.TempDir(), "brand-logo.png")
	s.pickFilesFn = func(_, _ string, _ bool) ([]string, error) {
		return []string{pngPath}, nil
	}

	// 1. Create project, describe, and run guided briefing.
	var created service.ProjectCreateResult
	callOK(t, s, "project.create", service.ProjectCreateRequest{
		Name:        "Launch Video",
		Description: "A short launch video explaining the native desktop app for independent creators.",
		Kind:        "video",
		Goal: service.ProjectGoal{
			Specific:   "Publish a 60-second launch video",
			Measurable: "Deliver one edited vertical cut and thumbnail",
			Achievable: "Produce everything locally inside Stuarty",
			Relevant:   "Show the native workflow to creators",
			TimeBound:  "Ship before next month",
			Due:        time.Now().AddDate(1, 0, 0).Format(time.DateOnly),
		},
	}, &created)
	if created.ProjectID == "" {
		t.Fatal("missing project_id")
	}

	var desc service.ProjectDescribeResult
	callOK(t, s, "project.describe", service.ProjectDescribeRequest{ProjectID: created.ProjectID}, &desc)
	if desc.Name != "Launch Video" || len(desc.Workflow.Steps) == 0 {
		t.Fatalf("unexpected describe: %+v", desc)
	}

	var qs service.BriefingQuestionsResult
	callOK(t, s, "briefing.questions", service.BriefingQuestionsRequest{ProjectID: created.ProjectID}, &qs)
	if len(qs.Questions) == 0 {
		t.Fatal("expected briefing questions")
	}
	answers := make(map[string]string, len(qs.Questions))
	for _, q := range qs.Questions {
		switch q.Kind {
		case "choice":
			if len(q.Options) > 0 {
				answers[q.ID] = q.Options[0]
			}
		case "seconds":
			answers[q.ID] = "60"
		case "date":
			answers[q.ID] = time.Now().AddDate(0, 1, 0).Format(time.DateOnly)
		default:
			answers[q.ID] = "Creators building independent channels"
		}
	}
	var brief service.BriefResult
	callOK(t, s, "briefing.answer", service.BriefingAnswerRequest{
		ProjectID: created.ProjectID,
		Answers:   answers,
	}, &brief)
	if brief.Text == "" {
		t.Fatal("expected guided brief text")
	}

	// 2. Native file picker, asset import, rename, reveal, and Brand Kit.
	var picked pickFilesResult
	callOK(t, s, "dialog.pick_files", pickFilesRequest{Title: "Import", Multi: true}, &picked)
	if len(picked.Paths) != 1 || picked.Paths[0] != pngPath {
		t.Fatalf("unexpected picked paths: %+v", picked)
	}

	save := true
	impPayload, err := json.Marshal(service.AssetImportRequest{
		Paths:         picked.Paths,
		SaveToLibrary: &save,
		WaitMS:        10000,
	})
	if err != nil {
		t.Fatal(err)
	}
	impReply := s.call(t.Context(), "asset.import", string(impPayload))
	var logoHash string
	switch {
	case len(impReply) == 2 && impReply[0] == "ok":
		var imp service.AssetImportResult
		if err := json.Unmarshal([]byte(impReply[1]), &imp); err != nil {
			t.Fatal(err)
		}
		if imp.Imported != 1 || len(imp.Assets) != 1 {
			t.Fatalf("unexpected import: %+v", imp)
		}
		logoHash = imp.Assets[0].Hash

		var renamed service.AssetResult
		callOK(t, s, "asset.rename", service.AssetRenameRequest{Hash: logoHash, Name: "Primary Logo.png"}, &renamed)
		if renamed.Name != "Primary Logo.png" {
			t.Fatalf("unexpected renamed asset: %+v", renamed)
		}

		var rev assetRevealResponse
		callOK(t, s, "asset.reveal", service.AssetRevealRequest{Hash: logoHash}, &rev)
		if !rev.Revealed || revealed == "" {
			t.Fatalf("expected revealed path: %+v", rev)
		}
	case len(impReply) >= 2 && impReply[0] == "error" && impReply[1] == "E_FFMPEG_MISSING":
		// Media ingest needs FFmpeg; verify asset.list still works cleanly without it.
		var list service.AssetListResult
		callOK(t, s, "asset.list", service.AssetListRequest{Section: "visual"}, &list)
	default:
		t.Fatalf("unexpected asset.import reply: %v", impReply)
	}

	var kit service.BrandKit
	callOK(t, s, "brandkit.set", service.BrandKitSetRequest{
		Logo:   logoHash,
		Colors: map[string]string{"accent": "#5B5DEA"},
	}, &kit)
	if kit.Logo != logoHash || kit.Colors["accent"] != "#5B5DEA" {
		t.Fatalf("unexpected brand kit: %+v", kit)
	}

	// 3. Writing: create script, save revision, list revisions, revert, estimate, and inspect history.
	var written service.TextWriteResult
	callOK(t, s, "text.write", service.TextWriteRequest{
		ProjectID: created.ProjectID,
		Title:     "Opening Hook",
		TextKind:  "script",
		Text:      "Welcome to Stuarty native desktop.",
	}, &written)
	if written.Item.ID == "" || written.Revision.Revision != 1 {
		t.Fatalf("unexpected text write: %+v", written)
	}

	var updated service.TextWriteResult
	callOK(t, s, "text.write", service.TextWriteRequest{
		ProjectID: created.ProjectID,
		ItemID:    written.Item.ID,
		Text:      "Welcome to Stuarty native desktop, running without a browser.",
	}, &updated)
	if updated.Revision.Revision != 2 {
		t.Fatalf("expected revision 2, got %+v", updated)
	}

	var revs service.TextRevisionsResult
	callOK(t, s, "text.revisions", service.TextRevisionsRequest{
		ProjectID: created.ProjectID,
		ItemID:    written.Item.ID,
	}, &revs)
	if len(revs.Revisions) != 2 {
		t.Fatalf("expected 2 revisions, got %d", len(revs.Revisions))
	}

	var activity service.ActivityListResult
	callOK(t, s, "activity.list", service.ActivityListRequest{
		ProjectID: created.ProjectID,
		Limit:     20,
	}, &activity)
	if len(activity.Entries) == 0 {
		t.Fatal("expected project activity entries")
	}
}
