package store

import (
	"bytes"
	"errors"
	"testing"

	"github.com/AlexGalhardo/stuarty/service"
	"github.com/AlexGalhardo/stuarty/service/account"
)

// The words of an audio document (SDD-026 section 8): a chapter name in the document and the columns of its log.
const (
	soundChapter = "CANARY-CHAPTER-of-the-episode"
	soundOp      = "CANARY-SOUNDOP-a-batch-the-log-repeats"
	soundInverse = "CANARY-SOUNDINVERSE-what-undo-restores"
	soundDiff    = "CANARY-SOUNDDIFF-the-change"
	soundSkipped = "CANARY-SOUNDSKIPPED-reason"
	soundResult  = "CANARY-SOUNDRESULT-of-a-batch"
)

func writeSound(t *testing.T, s *Store) {
	t.Helper()

	row := service.SoundRow{Document: js(soundChapter), DocSHA256: "sha-aud"}
	row.ID, row.Name, row.Revision, row.SchemaVersion, row.SampleRate = "aud_0000000001", "s", 1, 1, 48000
	row.CreatedMs, row.UpdatedMs, row.CreatedBy = 1, 1, "local:ui"

	if err := s.Sounds().Create(ctx, row); err != nil {
		t.Fatalf("sound: %v", err)
	}

	if err := s.Sounds().AppendOp(ctx, service.SoundOpRow{
		SoundID: "aud_0000000001", Revision: 1, Kind: service.OpEdit, Actor: "local:ui", AtMs: 5, Ops: js(soundOp),
		Inverse: js(soundInverse), Diff: js(soundDiff), Skipped: js(soundSkipped), DocSHA256: "sha-aud",
		Result: js(soundResult),
	}); err != nil {
		t.Fatalf("sound op: %v", err)
	}
}

// With an account the audio document and its log are not in the database file, read back as they were, and a
// locked account refuses to read or write them (ADR-0053, SDD-026 section 8).
func TestSecurity_T132_TheAudioDocumentAndItsLogHoldNoPlaintextInTheDatabaseFile(t *testing.T) {
	canaries := []string{soundChapter, soundOp, soundInverse, soundDiff, soundSkipped, soundResult}

	// The control: with no account the scan finds every word, so it can see what it looks for.
	controlDir := newDir(t)
	control := openStore(t, controlDir, Options{})
	writeSound(t, control)

	found := bytesOfTheWorkspace(t, control, string(controlDir))
	for _, w := range canaries {
		if !bytes.Contains(found, []byte(w)) {
			t.Fatalf("the control does not see %q: the scan is blind", w)
		}
	}

	st, l, dir := sealedStore(t)
	writeSound(t, st)

	got, err := st.Sounds().Get(ctx, "aud_0000000001")
	if err != nil || string(got.Document) != string(js(soundChapter)) {
		t.Fatalf("sound: %q %v", got.Document, err)
	}

	ops, err := st.Sounds().OpsSince(ctx, "aud_0000000001", 0)
	if err != nil || len(ops) != 1 || string(ops[0].Ops) != string(js(soundOp)) ||
		string(ops[0].Inverse) != string(js(soundInverse)) || string(ops[0].Diff) != string(js(soundDiff)) ||
		string(ops[0].Skipped) != string(js(soundSkipped)) || string(ops[0].Result) != string(js(soundResult)) {
		t.Fatalf("sound op: %+v %v", ops, err)
	}

	l.locked = true

	if _, err := st.Sounds().Get(ctx, "aud_0000000001"); !errors.Is(err, account.ErrLocked) {
		t.Errorf("a sound read while locked: %v", err)
	}

	if _, err := st.Sounds().OpsSince(ctx, "aud_0000000001", 0); !errors.Is(err, account.ErrLocked) {
		t.Errorf("the log of a sound read while locked: %v", err)
	}

	if err := st.Sounds().Commit(ctx, "aud_0000000001", 1, service.SoundUpdate{
		Name: "x", SchemaVersion: 1, Document: []byte(`{}`), SampleRate: 48000,
	}); !errors.Is(err, account.ErrLocked) {
		t.Errorf("a commit of a sound while locked: %v", err)
	}

	l.locked = false

	raw := bytesOfTheWorkspace(t, st, dir)
	for _, w := range canaries {
		if bytes.Contains(raw, []byte(w)) {
			t.Errorf("the database file holds %q in clear", w)
		}
	}

	for _, readable := range []string{"aud_0000000001", "sha-aud"} {
		if !bytes.Contains(raw, []byte(readable)) {
			t.Errorf("%q is not readable in the file: the queries need it", readable)
		}
	}
}

// A sealed audio document copied into another row does not open (ADR-0053: a cell is bound to its row).
func TestSecurity_T133_AnAudioDocumentCopiedToAnotherRowDoesNotOpen(t *testing.T) {
	st, _, _ := sealedStore(t)
	writeSound(t, st)

	other := service.SoundRow{Document: js("other"), DocSHA256: "sha"}
	other.ID, other.Name, other.Revision, other.SchemaVersion, other.SampleRate = "aud_0000000002", "o", 1, 1, 48000
	other.CreatedMs, other.UpdatedMs, other.CreatedBy = 1, 1, "local:ui"

	if err := st.Sounds().Create(ctx, other); err != nil {
		t.Fatal(err)
	}

	if _, err := st.DB().ExecContext(ctx, `UPDATE audio_documents SET document =
 (SELECT document FROM audio_documents WHERE id = 'aud_0000000001') WHERE id = 'aud_0000000002'`); err != nil {
		t.Fatal(err)
	}

	if _, err := st.Sounds().Get(ctx, "aud_0000000002"); !errors.Is(err, account.ErrUnsealed) {
		t.Errorf("a sound copied to another row opened: %v", err)
	}

	if _, err := st.Sounds().Get(ctx, "aud_0000000001"); err != nil {
		t.Errorf("the untouched row stopped opening: %v", err)
	}
}
