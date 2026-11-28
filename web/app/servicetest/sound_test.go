package servicetest

import (
	"context"
	"encoding/binary"
	"errors"
	"math"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"

	coreaudio "github.com/AlexGalhardo/stuarty/core/audio"
	"github.com/AlexGalhardo/stuarty/core/command"
	"github.com/AlexGalhardo/stuarty/engine/ffmpeg"
	"github.com/AlexGalhardo/stuarty/service"
)

// pcm16WAV is a 48 kHz stereo 16-bit WAV of a sine, as the normalized audio of an asset is.
func pcm16WAV(seconds int, freq float64, amp float64) []byte {
	frames := seconds * 48000
	b := make([]byte, 44, 44+frames*4)

	copy(b, "RIFF")
	binary.LittleEndian.PutUint32(b[4:], uint32(36+frames*4))
	copy(b[8:], "WAVEfmt ")
	binary.LittleEndian.PutUint32(b[16:], 16)
	binary.LittleEndian.PutUint16(b[20:], 1)
	binary.LittleEndian.PutUint16(b[22:], 2)
	binary.LittleEndian.PutUint32(b[24:], 48000)
	binary.LittleEndian.PutUint32(b[28:], 48000*4)
	binary.LittleEndian.PutUint16(b[32:], 4)
	binary.LittleEndian.PutUint16(b[34:], 16)
	copy(b[36:], "data")
	binary.LittleEndian.PutUint32(b[40:], uint32(frames*4))

	for i := range frames {
		v := int16(math.Round(amp * 32767 * math.Sin(2*math.Pi*freq*float64(i)/48000)))
		b = binary.LittleEndian.AppendUint16(b, uint16(v))
		b = binary.LittleEndian.AppendUint16(b, uint16(v))
	}

	return b
}

// soundAsset puts a ready audio asset into the workspace: its row and its normalized WAV.
func soundAsset(t *testing.T, e *env, seed string, seconds int) string {
	t.Helper()

	hexa := strings.Repeat(seed, 64)[:64]
	hash := "sha256:" + hexa

	dir := filepath.Join(string(e.dir), "artifacts", hexa)
	if err := os.MkdirAll(dir, 0o750); err != nil {
		t.Fatal(err)
	}

	if err := os.WriteFile(filepath.Join(dir, "normalized-1.wav"), pcm16WAV(seconds, 1000, 0.1), 0o600); err != nil {
		t.Fatal(err)
	}

	err := e.store.Write(context.Background(), func(ctx context.Context, tx service.Tx) error {
		if _, _, err := tx.Assets().Upsert(ctx, service.AssetRow{
			Hash: hash, Kind: "audio", SizeBytes: 1, OriginalName: "take one.wav", IngestState: service.IngestReady,
			CreatedMs: 1, UpdatedMs: 1,
		}); err != nil {
			return err
		}

		return tx.Assets().SetFacts(ctx, hash, service.AssetFacts{Kind: "audio", HasAudio: true}, 1)
	})
	if err != nil {
		t.Fatal(err)
	}

	return hash
}

func TestSoundOverTheRealStore(t *testing.T) {
	e := newEnvWith(t, func(e *env, o *service.Options) { o.Workspace = string(e.dir) })
	ctx := e.as(agent)
	hash := soundAsset(t, e, "ab", 4)

	created, err := e.svc.SoundCreate(ctx, service.SoundCreateRequest{Hash: hash})
	if err != nil || created.State != service.SoundReady || created.ClipID == "" || created.Revision != 1 {
		t.Fatalf("%v %+v", err, created)
	}

	id := created.SoundID

	desc, err := e.svc.SoundDescribe(ctx, service.SoundDescribeRequest{SoundID: id})
	if err != nil || desc.Name != "take one" || desc.DurationMS != 4000 ||
		!strings.Contains(desc.Text, created.ClipID) {
		t.Fatalf("%v %+v", err, desc)
	}

	// An edit with a key, its replay, and a conflict with another actor.
	ops := []command.Operation{
		op("clip.split", `{"clip_id": "`+created.ClipID+`", "at": 96000}`),
		op("loudness.normalize", `{"preset": "podcast_stereo"}`),
		op("marker.add", `{"at": 0, "name": "Intro", "chapter": true}`),
	}

	res, err := e.svc.SoundEdit(ctx, service.SoundEditRequest{
		SoundID: id, BaseRevision: 1, Operations: ops, IdempotencyKey: "sound-key-1",
	})
	if err != nil || res.Revision != 2 || !res.Applied || len(res.Created) != 2 {
		t.Fatalf("%v %+v", err, res)
	}

	replay, err := e.svc.SoundEdit(ctx, service.SoundEditRequest{
		SoundID: id, BaseRevision: 1, Operations: ops, IdempotencyKey: "sound-key-1",
	})
	if err != nil || !replay.Replayed {
		t.Fatalf("%v %+v", err, replay)
	}

	if _, err := e.svc.SoundEdit(e.as(ui), service.SoundEditRequest{
		SoundID: id, BaseRevision: 2, Operations: []command.Operation{
			op("clip.set_gain", `{"clip_id": "`+created.ClipID+`", "gain_db": -3}`),
		},
	}); err != nil {
		t.Fatal(err)
	}

	_, err = e.svc.SoundEdit(ctx, service.SoundEditRequest{
		SoundID: id, BaseRevision: 2, Operations: []command.Operation{
			op("clip.set_fade", `{"clip_id": "`+created.ClipID+`", "fade_out": 480}`),
		},
	})
	if code(err) != command.CodeRevisionConflict {
		t.Fatalf("want a conflict: %v", err)
	}

	// An error names the operation, and the batch changes nothing.
	_, err = e.svc.SoundEdit(ctx, service.SoundEditRequest{
		SoundID: id, BaseRevision: 3, Operations: []command.Operation{
			op("marker.add", `{"at": 5, "name": "ok"}`), op("clip.delete", `{"clip_id": "acl_0000000000"}`),
		},
	})

	var se *service.Error
	if !errors.As(err, &se) || se.Code != command.CodeNotFound || se.OpIndex == nil || *se.OpIndex != 1 {
		t.Fatalf("%v", err)
	}

	// Undo and redo of one actor.
	undone, err := e.svc.SoundUndo(ctx, service.SoundStepRequest{SoundID: id})
	if err != nil || !undone.Applied || undone.Step != 2 {
		t.Fatalf("%v %+v", err, undone)
	}

	if _, err := e.svc.SoundRedo(ctx, service.SoundStepRequest{SoundID: id}); err != nil {
		t.Fatal(err)
	}

	// Checkpoint, revert, diff and the history.
	if _, err := e.svc.SoundCheckpointCreate(ctx, service.SoundCheckpointCreateRequest{
		SoundID: id, Name: "after the cut", Revision: 2,
	}); err != nil {
		t.Fatal(err)
	}

	diff, err := e.svc.SoundDiff(ctx, service.SoundDiffRequest{SoundID: id, FromCheckpoint: "after the cut"})
	if err != nil || diff.Count == 0 {
		t.Fatalf("%v %+v", err, diff)
	}

	rev, err := e.svc.SoundRevert(ctx, service.SoundRevertRequest{SoundID: id, Checkpoint: "after the cut"})
	if err != nil || !rev.Applied {
		t.Fatalf("%v %+v", err, rev)
	}

	cps, err := e.svc.SoundCheckpointList(ctx, service.SoundCheckpointListRequest{SoundID: id})
	if err != nil || len(cps.Checkpoints) == 0 {
		t.Fatalf("%v %+v", err, cps)
	}

	hist, err := e.svc.SoundHistory(ctx, service.SoundHistoryRequest{SoundID: id})
	if err != nil || len(hist.Entries) < 5 {
		t.Fatalf("%v %+v", err, hist)
	}

	list, err := e.svc.SoundList(ctx, service.SoundListRequest{})
	if err != nil || len(list.Sounds) != 1 || list.Sounds[0].SoundID != id {
		t.Fatalf("%v %+v", err, list)
	}
}

func TestSoundAnalysisOfTheMix(t *testing.T) {
	e := newEnvWith(t, func(e *env, o *service.Options) { o.Workspace = string(e.dir) })
	ctx := e.as(agent)

	created, err := e.svc.SoundCreate(ctx, service.SoundCreateRequest{Hash: soundAsset(t, e, "cd", 6)})
	if err != nil {
		t.Fatal(err)
	}

	id := created.SoundID

	if _, err := e.svc.SoundEdit(ctx, service.SoundEditRequest{
		SoundID: id, BaseRevision: 1, Operations: []command.Operation{
			op("loudness.normalize", `{"target_lufs": -16}`),
			op(
				"fx.add",
				`{"target": "master", "kind": "eq", "params": {"b1_hz": 1000, "b1_gain_db": 3}, "id": "afx_0000000001"}`,
			),
		},
	}); err != nil {
		t.Fatal(err)
	}

	an, err := e.svc.SoundAnalyze(ctx, service.SoundAnalyzeRequest{SoundID: id, Series: true, FxID: "afx_0000000001"})
	if err != nil {
		t.Fatal(err)
	}

	if l := an.Loudness.IntegratedLUFS; l == nil || math.Abs(*l+16) > 0.5 {
		t.Fatalf("the mix is at %v LUFS", l)
	}

	if tp := an.Loudness.TruePeakDBTP; tp == nil || *tp > -1.0 {
		t.Fatalf("the true peak is %v", tp)
	}

	if len(an.Series) < 55 || len(an.Series[10].Spectrum) != 64 || len(an.Response) != 128 {
		t.Fatalf("series %d, response %d", len(an.Series), len(an.Response))
	}

	wf, err := e.svc.SoundWaveform(ctx, service.SoundWaveformRequest{SoundID: id, Buckets: 100})
	if err != nil || len(wf.Max) != 100 || wf.Max[50] == 0 {
		t.Fatalf("%v %+v", err, wf)
	}

	clipWF, err := e.svc.SoundWaveform(
		ctx,
		service.SoundWaveformRequest{SoundID: id, ClipID: created.ClipID, Buckets: 50},
	)
	if err != nil || len(clipWF.Max) != 50 || clipWF.Max[10] < 10 {
		t.Fatalf("%v %+v", err, clipWF)
	}

	sp, err := e.svc.SoundSpectrogram(ctx, service.SoundSpectrogramRequest{SoundID: id, Columns: 20, Bins: 64})
	if err != nil || len(sp.Data) != 20 || len(sp.Data[0]) != 64 {
		t.Fatalf("%v %+v", err, sp)
	}

	f, err := e.svc.SoundPreview(ctx, service.SoundPreviewRequest{SoundID: id})
	if err != nil || f.ContentType != "audio/wav" || f.Size < 1000 {
		t.Fatalf("%v %+v", err, f)
	}

	// A render that lost its preview file (an edit dropped the folder while a request was reading it) is made
	// again, not served as a failure.
	if err := os.Remove(filepath.Join(string(e.dir), filepath.FromSlash(f.Path))); err != nil {
		t.Fatal(err)
	}

	if again, err := e.svc.SoundPreview(ctx, service.SoundPreviewRequest{SoundID: id}); err != nil ||
		again.Size != f.Size {
		t.Fatalf("a preview whose file vanished: %v %+v", err, again)
	}

	if _, err := e.svc.SoundPreview(
		ctx,
		service.SoundPreviewRequest{SoundID: id, Revision: 1},
	); code(
		err,
	) != command.CodeRevisionConflict {
		t.Fatalf("a preview of another revision: %v", err)
	}

	// An edit makes the render of the old revision obsolete: the next analysis is of the new mix.
	if _, err := e.svc.SoundEdit(ctx, service.SoundEditRequest{
		SoundID:      id,
		BaseRevision: 2,
		Operations:   []command.Operation{op("track.mute", `{"track_id": "`+created.TrackID+`", "mute": true}`)},
	}); err != nil {
		t.Fatal(err)
	}

	muted, err := e.svc.SoundAnalyze(ctx, service.SoundAnalyzeRequest{SoundID: id})
	if err != nil || muted.Loudness.IntegratedLUFS != nil {
		t.Fatalf("a muted mix has loudness: %v %+v", err, muted.Loudness)
	}

	empty, err := e.svc.SoundCreate(ctx, service.SoundCreateRequest{Name: "Blank"})
	if err != nil {
		t.Fatal(err)
	}

	if a, err := e.svc.SoundAnalyze(
		ctx,
		service.SoundAnalyzeRequest{SoundID: empty.SoundID},
	); err != nil ||
		len(a.Findings) != 1 ||
		a.Findings[0].Code != coreaudio.CodeEmpty {
		t.Fatalf("a blank sound: %v %+v", err, a)
	}
}

// TestSecurity_T185_SoundOfAnotherUserIsAsUnknownAsOneThatDoesNotExist: in network mode every read, edit and export
// of a sound another user made is E_NOT_FOUND, and a client never picks the id of a document.
func TestSecurity_T185_SoundOfAnotherUserIsAsUnknownAsOneThatDoesNotExist(t *testing.T) {
	e := newEnvWith(t, func(e *env, o *service.Options) { o.Workspace = string(e.dir) })

	member := func(user string) service.Caller {
		return service.Caller{Actor: "user:" + user, Scopes: service.RoleScopes(service.RoleMember), OwnerUserID: user}
	}
	alice, bob := service.WithCaller(t.Context(), member("alice")), service.WithCaller(t.Context(), member("bob"))

	made, err := e.svc.SoundCreate(alice, service.SoundCreateRequest{Name: "Mine"})
	if err != nil {
		t.Fatal(err)
	}

	id := made.SoundID

	if _, err := e.svc.SoundCreate(
		alice,
		service.SoundCreateRequest{ID: "aud_zzzzzzzzzz"},
	); code(
		err,
	) != command.CodeValidation {
		t.Fatalf("a client picks an id: %v", err)
	}

	for name, call := range map[string]func() error{
		"describe": func() error {
			_, err := e.svc.SoundDescribe(bob, service.SoundDescribeRequest{SoundID: id})
			return err
		},
		"edit": func() error {
			_, err := e.svc.SoundEdit(bob, service.SoundEditRequest{
				SoundID: id, BaseRevision: 1, Operations: []command.Operation{op("audio.set", `{"name": "x"}`)},
			})

			return err
		},
		"undo": func() error { _, err := e.svc.SoundUndo(bob, service.SoundStepRequest{SoundID: id}); return err },
		"diff": func() error {
			_, err := e.svc.SoundDiff(bob, service.SoundDiffRequest{SoundID: id, From: 1})
			return err
		},
		"history": func() error { _, err := e.svc.SoundHistory(bob, service.SoundHistoryRequest{SoundID: id}); return err },
		"analyze": func() error { _, err := e.svc.SoundAnalyze(bob, service.SoundAnalyzeRequest{SoundID: id}); return err },
		"waveform": func() error {
			_, err := e.svc.SoundWaveform(bob, service.SoundWaveformRequest{SoundID: id})
			return err
		},
		"preview": func() error { _, err := e.svc.SoundPreview(bob, service.SoundPreviewRequest{SoundID: id}); return err },
		"export":  func() error { _, err := e.svc.SoundExport(bob, service.SoundExportRequest{SoundID: id}); return err },
		"checkpoint": func() error {
			_, err := e.svc.SoundCheckpointList(bob, service.SoundCheckpointListRequest{SoundID: id})
			return err
		},
		"file": func() error {
			_, err := e.svc.SoundFile(bob, service.SoundFileRequest{SoundID: id, Name: "1-aaaaaaaaaaaa.wav"})
			return err
		},
	} {
		if got := code(call()); got != command.CodeNotFound {
			t.Errorf("%s of another user's sound: %q, want E_NOT_FOUND", name, got)
		}
	}

	list, err := e.svc.SoundList(bob, service.SoundListRequest{})
	if err != nil || len(list.Sounds) != 0 {
		t.Fatalf("bob lists %d sounds: %v", len(list.Sounds), err)
	}

	// A key limited to a project reaches no sound.
	limited := service.WithCaller(t.Context(), service.Caller{
		Actor: "key:limited", Scopes: service.AllScopes, OwnerUserID: "alice", ProjectID: "prj_0000000001",
	})
	if _, err := e.svc.SoundList(limited, service.SoundListRequest{}); code(err) != service.CodeForbidden {
		t.Fatalf("a project key lists sounds: %v", err)
	}

	// keepSoundExport relies on this refusal to never keep a file in the library for a project key.
	if _, err := e.svc.SoundExport(
		limited, service.SoundExportRequest{SoundID: id, ToLibrary: true},
	); code(err) != service.CodeForbidden {
		t.Fatalf("a project key exports a sound to the library: %v", err)
	}
}

func TestSoundFileNamesAreChecked(t *testing.T) {
	e := newEnvWith(t, func(e *env, o *service.Options) { o.Workspace = string(e.dir) })
	ctx := e.as(agent)

	made, err := e.svc.SoundCreate(ctx, service.SoundCreateRequest{Name: "Files"})
	if err != nil {
		t.Fatal(err)
	}

	for _, name := range []string{"../../db.sqlite", "1-aaaaaaaaaaaa.exe", "x.wav", "..", "1-AAAAAAAAAAAA.wav", "1-aaaaaaaaaaaa.wav"} {
		if _, err := e.svc.SoundFile(
			ctx,
			service.SoundFileRequest{SoundID: made.SoundID, Name: name},
		); code(
			err,
		) != command.CodeNotFound {
			t.Errorf("%q: %v", name, err)
		}
	}

	if _, err := e.svc.SoundExport(
		ctx,
		service.SoundExportRequest{SoundID: made.SoundID, Format: "ogg"},
	); code(
		err,
	) != command.CodeValidation {
		t.Errorf("a format that is not one: %v", err)
	}

	if _, err := e.svc.SoundExport(
		ctx,
		service.SoundExportRequest{SoundID: made.SoundID, Format: "mp3", BitrateKbps: 5},
	); code(
		err,
	) != command.CodeValidation {
		t.Errorf("a bit rate of 5: %v", err)
	}
}

// soundRunner is the pinned FFmpeg of the tests (STUARTY_TEST_FFMPEG_DIR, as in engine/export), or a skip.
func soundRunner(t *testing.T, dir string) *ffmpeg.Runner {
	t.Helper()

	bin := os.Getenv("STUARTY_TEST_FFMPEG_DIR")
	if bin == "" {
		t.Skip("no pinned FFmpeg: set STUARTY_TEST_FFMPEG_DIR to the bin folder of the LGPL build")
	}

	exe := "ffmpeg"
	if runtime.GOOS == "windows" {
		exe += ".exe"
	}

	in, err := ffmpeg.Discover(
		t.Context(),
		ffmpeg.Config{FFmpegPath: filepath.Join(bin, exe), CPUCount: runtime.NumCPU()},
	)
	if err != nil {
		t.Skip("FFmpeg: " + err.Error())
	}

	r, err := ffmpeg.NewRunner(in, dir)
	if err != nil {
		t.Fatal(err)
	}

	return r
}

func TestSoundExportOverTheRealStore(t *testing.T) {
	var runner *ffmpeg.Runner

	e := newEnvWith(t, func(e *env, o *service.Options) {
		o.Workspace = string(e.dir)
		runner = soundRunner(t, string(e.dir))
		o.SoundRunner = runner
		o.Limits.MaxExportBytes = 1 << 30
	})
	ctx := e.as(agent)

	created, err := e.svc.SoundCreate(ctx, service.SoundCreateRequest{Hash: soundAsset(t, e, "ef", 5)})
	if err != nil {
		t.Fatal(err)
	}

	id := created.SoundID

	if _, err := e.svc.SoundEdit(ctx, service.SoundEditRequest{
		SoundID: id, BaseRevision: 1, Operations: []command.Operation{
			op("loudness.normalize", `{"preset": "podcast_stereo"}`),
			op("marker.add", `{"at": 0, "name": "Intro", "chapter": true}`),
			op("marker.add", `{"at": 96000, "name": "Second", "chapter": true}`),
		},
	}); err != nil {
		t.Fatal(err)
	}

	for _, req := range []service.SoundExportRequest{
		{Format: "wav", BitDepth: 24},
		{Format: "flac", BitDepth: 16},
		{Format: "mp3", BitrateKbps: 128},
		{Format: "aac"},
		{Format: "opus", Title: "Pilot", Artist: "A"},
	} {
		req.SoundID = id

		res, err := e.svc.SoundExport(ctx, req)
		if err != nil {
			t.Fatalf("%s: %v", req.Format, err)
		}

		if l := res.Final.IntegratedLUFS; l == nil || math.Abs(*l+16) > 0.5 {
			t.Errorf("%s: %v LUFS", req.Format, l)
		}

		if tp := res.Final.TruePeakDBTP; tp == nil || *tp > -1.0 {
			t.Errorf("%s: %v dBTP", req.Format, tp)
		}

		if res.Bytes == 0 || res.Verified.Codec == "" ||
			(req.Format != "wav" && req.Format != "flac" && res.Chapters != 2) {
			t.Errorf("%s: %+v", req.Format, res)
		}

		f, err := e.svc.SoundFile(ctx, service.SoundFileRequest{SoundID: id, Name: res.File})
		if err != nil || f.Size != res.Bytes {
			t.Errorf("%s: the file: %v %+v", req.Format, err, f)
		}
	}
}
