package service

import (
	"context"
	"encoding/json"
	"io"

	"github.com/AlexGalhardo/stuarty/core/command"
	"github.com/AlexGalhardo/stuarty/core/lint"
	"github.com/AlexGalhardo/stuarty/engine/audio"
	"github.com/AlexGalhardo/stuarty/engine/export"
)

// The sound operations of SDD-026 section 9: an audio document of tracks and clips edited with the commands of the
// audio registry, in batches that have a base revision, an idempotency key, a dry run, a log and undo.

// SoundRow is an audio document as stored (SDD-005 section 5.13.1).
type SoundRow struct {
	SoundHead
	Document  json.RawMessage
	DocSHA256 string
}

// SoundHead is an audio row without its document.
type SoundHead struct {
	ID              string
	Name            string
	Revision        int64
	SchemaVersion   int
	SampleRate      int
	DurationSamples int64
	Tracks          int
	ProjectID       *string
	CreatedMs       int64
	UpdatedMs       int64
	CreatedBy       string
	OwnerUserID     *string // network mode only
}

// SoundUpdate is what a commit writes into the row.
type SoundUpdate struct {
	Name            string
	SchemaVersion   int
	Document        json.RawMessage
	DocSHA256       string
	SampleRate      int
	DurationSamples int64
	Tracks          int
	UpdatedMs       int64
}

// SoundOpRow is one committed batch of an audio document, the log row of SDD-005 section 5.13.1.
type SoundOpRow struct {
	SoundID        string
	Revision       int64
	Kind           OperationKind
	Actor          string
	BaseRevision   int64
	TargetRevision *int64
	AtMs           int64
	Ops            json.RawMessage
	Inverse        json.RawMessage
	Diff           json.RawMessage
	Skipped        json.RawMessage
	DocSHA256      string
	ClosedBy       *int64
	IdempotencyKey *string
	RequestHash    string
	Result         json.RawMessage
}

// SoundQuery lists audio documents: newest first, from Offset, at most Limit (and one more to tell there is a next
// page).
type SoundQuery struct {
	OwnerUserID string // network mode: only this owner's documents; empty means all
	ProjectID   string // only the documents linked to this project; empty means all
	Offset      int
	Limit       int
}

// SoundRepo is the store of audio documents. Every method that writes runs inside Store.Write, whose one
// transaction serializes the writers of a document.
type SoundRepo interface {
	// Create inserts a row; ErrExists when the id is taken.
	Create(ctx context.Context, row SoundRow) error
	// Get returns the row; ErrNotFound when there is none.
	Get(ctx context.Context, id string) (SoundRow, error)
	// List returns up to q.Limit+1 heads.
	List(ctx context.Context, q SoundQuery) ([]SoundHead, error)
	// Commit sets the document and the revision to fromRevision+1; ErrStale when the row is no longer at fromRevision.
	Commit(ctx context.Context, id string, fromRevision int64, u SoundUpdate) error
	AppendOp(ctx context.Context, op SoundOpRow) error
	// OpsSince returns the batches after a revision, oldest first.
	OpsSince(ctx context.Context, id string, revision int64) ([]SoundOpRow, error)
	// OpsPage is OpsSince with a limit.
	OpsPage(ctx context.Context, id string, revision int64, limit int) ([]SoundOpRow, error)
	// LastOpen returns the latest batch of the actor, after the first revision, of one of the kinds, that no undo
	// or redo has consumed; ErrNotFound when there is none.
	LastOpen(ctx context.Context, id, actor string, kinds []OperationKind) (SoundOpRow, error)
	// Close marks a batch as consumed by the revision that undid or redid it.
	Close(ctx context.Context, id string, revision, by int64) error
	// CloseOpenRedo ends the redo chain of the actor: the undos still open are closed by the new revision.
	CloseOpenRedo(ctx context.Context, id, actor string, by int64) error
	// ByKey returns the batch the actor made with an idempotency key; ErrNotFound when there is none.
	ByKey(ctx context.Context, id, actor, key string) (SoundOpRow, error)
}

// SoundCreateRequest makes a document: blank, or with one clip of a file of the workspace (Hash, or Path of the
// machine of the server). SampleRate is 48000 by default.
type SoundCreateRequest struct {
	Name       string `json:"name,omitempty"`
	SampleRate int    `json:"sample_rate,omitempty"`
	Hash       string `json:"hash,omitempty"`
	Path       string `json:"path,omitempty"`
	ProjectID  string `json:"project_id,omitempty"`
	WaitMS     int    `json:"wait_ms,omitempty"` // how long to wait for the ingest of a path; 0 is 10,000
	ID         string `json:"id,omitempty"`
}

// The states of a SoundCreateResult.
const (
	SoundReady   = "ready"   // the document was made
	SoundPending = "pending" // the ingest of the file outlived wait_ms: nothing was made, create again with the Hash
)

// SoundCreateResult answers SoundCreate and SoundImportFile.
type SoundCreateResult struct {
	Envelope
	State     string         `json:"state"`
	SoundID   string         `json:"sound_id,omitempty"`
	Revision  int64          `json:"revision,omitempty"`
	ClipID    string         `json:"clip_id,omitempty"`  // the clip a file or a take became
	TrackID   string         `json:"track_id,omitempty"` // the track that holds it
	Hash      string         `json:"hash,omitempty"`
	JobID     string         `json:"job_id,omitempty"` // the ingest of a pending file
	Applied   bool           `json:"applied"`
	ProjectID string         `json:"project_id,omitempty"`
	Findings  []lint.Finding `json:"findings"`
	Lint      LintTotals     `json:"lint"`
	Text      string         `json:"text"                 untrusted:"true"`
}

// SoundListRequest lists the documents.
type SoundListRequest struct {
	ProjectID string `json:"project_id,omitempty"`
	Page
}

// SoundSummary is one line of the list.
type SoundSummary struct {
	SoundID         string  `json:"sound_id"`
	Name            string  `json:"name"             untrusted:"true"`
	Revision        int64   `json:"revision"`
	SampleRate      int     `json:"sample_rate"`
	DurationSamples int64   `json:"duration_samples"`
	DurationMS      int64   `json:"duration_ms"`
	Tracks          int     `json:"tracks"`
	ProjectID       *string `json:"project_id"`
	UpdatedMs       int64   `json:"updated_ms"`
}

// SoundListResult answers SoundList.
type SoundListResult struct {
	Envelope
	Sounds     []SoundSummary `json:"sounds"`
	NextCursor *string        `json:"next_cursor"`
	Text       string         `json:"text"        untrusted:"true"`
}

// SoundDescribeRequest reads one document.
type SoundDescribeRequest struct {
	SoundID string `json:"sound_id"`
}

// SoundDescribeResult is the text view and the structure of a document.
type SoundDescribeResult struct {
	Envelope
	SoundID    string          `json:"sound_id"`
	Revision   int64           `json:"revision"`
	Name       string          `json:"name"        untrusted:"true"`
	SampleRate int             `json:"sample_rate"`
	DurationMS int64           `json:"duration_ms"`
	ProjectID  *string         `json:"project_id"`
	Document   json.RawMessage `json:"document"    untrusted:"true"`
	Findings   []lint.Finding  `json:"findings"`
	Lint       LintTotals      `json:"lint"`
	Text       string          `json:"text"        untrusted:"true"`
}

// SoundEditRequest is a batch of audio operations.
type SoundEditRequest struct {
	SoundID        string              `json:"sound_id"`
	BaseRevision   int64               `json:"base_revision"`
	Operations     []command.Operation `json:"operations"` // 1 to 200
	IdempotencyKey string              `json:"idempotency_key,omitempty"`
	DryRun         bool                `json:"dry_run,omitempty"`
}

// SoundEditResult is the outcome of a batch.
type SoundEditResult struct {
	Envelope
	SoundID      string           `json:"sound_id"`
	Revision     int64            `json:"revision"`
	BaseRevision int64            `json:"base_revision"`
	Applied      bool             `json:"applied"`
	DryRun       bool             `json:"dry_run"`
	Replayed     bool             `json:"replayed"`
	Actor        string           `json:"actor"`
	Created      []string         `json:"created"`
	Effective    []OpEffect       `json:"effective"`
	Diff         []command.Change `json:"diff"`
	Findings     []lint.Finding   `json:"findings"`
	Lint         LintTotals       `json:"lint"`
	Description  string           `json:"description"   untrusted:"true"`
}

// SoundStepRequest undoes or redoes the last step of the caller.
type SoundStepRequest struct {
	SoundID string `json:"sound_id"`
	DryRun  bool   `json:"dry_run,omitempty"`
}

// SoundStepResult is an edit result plus the step undone or redone and what was skipped.
type SoundStepResult struct {
	SoundEditResult
	Kind    string            `json:"kind"` // "undo" | "redo"
	Step    int64             `json:"step"` // the revision undone or redone
	Skipped []command.Skipped `json:"skipped"`
}

// SoundRevertRequest takes a document back to an earlier revision. Exactly one of Revision and Checkpoint names the
// target.
type SoundRevertRequest struct {
	SoundID      string `json:"sound_id"`
	Revision     int64  `json:"revision,omitempty"`
	Checkpoint   string `json:"checkpoint,omitempty"`
	BaseRevision int64  `json:"base_revision,omitempty"`
	DryRun       bool   `json:"dry_run,omitempty"`
}

// SoundRevertResult is a SoundEditResult (its diff is the change the revert makes) with the target.
type SoundRevertResult struct {
	SoundEditResult
	Kind   string `json:"kind"`   // "revert"
	Target int64  `json:"target"` // the revision the document was taken back to
	Same   bool   `json:"same"`   // the document already equals that revision: nothing was written
	Text   string `json:"text"`
}

// SoundCheckpointCreateRequest names a revision of a document, the current one when Revision is 0.
type SoundCheckpointCreateRequest struct {
	SoundID  string `json:"sound_id"`
	Name     string `json:"name"`
	Note     string `json:"note,omitempty"`
	Revision int64  `json:"revision,omitempty"`
}

// SoundCheckpointListRequest lists the checkpoints of a document.
type SoundCheckpointListRequest struct {
	SoundID string `json:"sound_id"`
}

// SoundCheckpointRenameRequest changes the name of a checkpoint, and its note when Note is present.
type SoundCheckpointRenameRequest struct {
	SoundID string  `json:"sound_id"`
	Name    string  `json:"name"`
	NewName string  `json:"new_name"`
	Note    *string `json:"note,omitempty"`
}

// SoundCheckpointRemoveRequest removes a checkpoint, never a revision.
type SoundCheckpointRemoveRequest struct {
	SoundID string `json:"sound_id"`
	Name    string `json:"name"`
}

// SoundCheckpointListResult is the checkpoints of a document, newest revision first.
type SoundCheckpointListResult struct {
	Envelope
	SoundID     string       `json:"sound_id"`
	Revision    int64        `json:"revision"`
	Checkpoints []Checkpoint `json:"checkpoints"`
	Text        string       `json:"text"        untrusted:"true"`
}

// SoundDiffRequest asks for the difference between two revisions. From is a revision or, as FromCheckpoint, the
// name of a checkpoint; Until is a revision, the current one when 0.
type SoundDiffRequest struct {
	SoundID        string `json:"sound_id"`
	From           int64  `json:"from,omitempty"`
	FromCheckpoint string `json:"from_checkpoint,omitempty"`
	Until          int64  `json:"until,omitempty"`
}

// SoundDiffResult is the difference between two revisions of a document.
type SoundDiffResult struct {
	Envelope
	SoundID  string      `json:"sound_id"`
	Revision int64       `json:"revision"` // the current revision of the document
	From     int64       `json:"from"`
	To       int64       `json:"to"`
	Count    int         `json:"count"`
	Entries  []DiffEntry `json:"entries"`
	Text     string      `json:"text"     untrusted:"true"`
}

// SoundExportRequest renders a document to a file (SDD-026 section 7).
type SoundExportRequest struct {
	SoundID     string `json:"sound_id"`
	Format      string `json:"format,omitempty"`       // wav (default), flac, mp3, aac or opus
	BitDepth    int    `json:"bit_depth,omitempty"`    // wav 16, 24 or 32; flac 16 or 24
	BitrateKbps int    `json:"bitrate_kbps,omitempty"` // mp3, aac and opus
	VBRQuality  *int   `json:"vbr_quality,omitempty"`  // mp3, 0 (best) to 9, instead of a bit rate
	Title       string `json:"title,omitempty"`
	Artist      string `json:"artist,omitempty"`
	Album       string `json:"album,omitempty"`
	Date        string `json:"date,omitempty"`
	Comment     string `json:"comment,omitempty"`
	ToLibrary   bool   `json:"to_library,omitempty"` // also keep the file as a Sound Asset
}

// SoundExportResult describes the file written and the loudness of the mix.
type SoundExportResult struct {
	Envelope
	SoundID    string               `json:"sound_id"`
	Revision   int64                `json:"revision"`
	Format     string               `json:"format"`
	File       string               `json:"file"`
	Path       string               `json:"path"`
	Bytes      int64                `json:"bytes"`
	SHA256     string               `json:"sha256"`
	DurationMS int64                `json:"duration_ms"`
	Chapters   int                  `json:"chapters"`
	Measured   audio.MixLoudness    `json:"measured"` // the mix before the loudness stage
	Final      audio.MixLoudness    `json:"final"`    // the mix as written, before the encoder
	GainDB     float64              `json:"gain_db"`
	Passes     int                  `json:"passes"`
	Verified   export.SoundVerified `json:"verified"`
	Asset      string               `json:"asset,omitempty"` // the hash, with ToLibrary
	Findings   []lint.Finding       `json:"findings"`
	Text       string               `json:"text"            untrusted:"true"`
}

// SoundAnalyzeRequest measures the mix of a document as it is. FxID asks for the response of an equaliser.
type SoundAnalyzeRequest struct {
	SoundID string `json:"sound_id"`
	From    int64  `json:"from,omitempty"`  // samples of the document
	Until   int64  `json:"until,omitempty"` // 0 is the end
	Series  bool   `json:"series,omitempty"`
	FxID    string `json:"fx_id,omitempty"`
}

// SoundAnalyzeResult is the measurement of the mix.
type SoundAnalyzeResult struct {
	Envelope
	SoundID    string            `json:"sound_id"`
	Revision   int64             `json:"revision"`
	DurationMS int64             `json:"duration_ms"`
	Loudness   audio.MixLoudness `json:"loudness"`
	Series     []SoundPoint      `json:"series,omitempty"`
	Response   []float64         `json:"response,omitempty"`
	Frequency  []float64         `json:"frequency,omitempty"`
	Findings   []lint.Finding    `json:"findings"`
	Text       string            `json:"text"                untrusted:"true"`
}

// SoundPoint is one point of the series of the screen: the meters and the spectrum of 100 ms of the mix.
type SoundPoint struct {
	audio.LevelPoint
	Spectrum []float64 `json:"spectrum,omitempty"`
}

// SoundImportFileRequest brings a file or a microphone take that arrives as the bytes of a request into a new
// audio document, or onto a track of one.
type SoundImportFileRequest struct {
	SoundCreateRequest

	SoundID        string    `json:"sound_id,omitempty"`
	TrackID        string    `json:"track_id,omitempty"`
	Start          int64     `json:"start,omitempty"` // samples of the document
	BaseRevision   int64     `json:"base_revision,omitempty"`
	IdempotencyKey string    `json:"idempotency_key,omitempty"`
	FileName       string    `json:"-"`
	Body           io.Reader `json:"-"`
	Size           int64     `json:"-"`
}

// SoundWaveformRequest asks for the peaks of the clips of a document.
type SoundWaveformRequest struct {
	SoundID string `json:"sound_id"`
	TrackID string `json:"track_id,omitempty"`
	ClipID  string `json:"clip_id,omitempty"`
	From    int64  `json:"from"`  // samples of the document
	Until   int64  `json:"until"` // samples of the document
	Buckets int    `json:"buckets"`
}

// SoundWaveformResult is the peaks of the mix, or of one track or one clip, over a range.
type SoundWaveformResult struct {
	Envelope
	SoundID  string `json:"sound_id"`
	Revision int64  `json:"revision"`
	From     int64  `json:"from"`
	Until    int64  `json:"until"`
	audio.PeakBuckets
}

// SoundSpectrogramRequest asks for the spectrogram of the mix over a range.
type SoundSpectrogramRequest struct {
	SoundID string `json:"sound_id"`
	From    int64  `json:"from"`
	Until   int64  `json:"until"`
	Columns int    `json:"columns"`
	Bins    int    `json:"bins"`
}

// SoundSpectrogramResult is the columns of bytes of the spectrogram, base64 in JSON.
type SoundSpectrogramResult struct {
	Envelope
	SoundID  string   `json:"sound_id"`
	Revision int64    `json:"revision"`
	From     int64    `json:"from"`
	Until    int64    `json:"until"`
	Columns  int      `json:"columns"`
	Bins     int      `json:"bins"`
	Data     [][]byte `json:"data"` // one slice per column, the lowest frequency first
}

// SoundPreviewRequest asks for the rendered mix as a WAV, from a revision.
type SoundPreviewRequest struct {
	SoundID string `json:"sound_id"`
	// Revision is the one the caller expects; 0 is the current one. A different one is E_REVISION_CONFLICT.
	Revision int64 `json:"revision,omitempty"`
}

// SoundHistoryRequest lists the latest batches of a document, newest first.
type SoundHistoryRequest struct {
	SoundID string `json:"sound_id"`
	Limit   int    `json:"limit,omitempty"`
}

// SoundHistoryResult is the latest batches of a document.
type SoundHistoryResult struct {
	Envelope
	SoundID  string              `json:"sound_id"`
	Revision int64               `json:"revision"`
	Entries  []SoundHistoryEntry `json:"entries"`
}

// SoundHistoryEntry is one batch of the log.
type SoundHistoryEntry struct {
	Revision    int64  `json:"revision"`
	Kind        string `json:"kind"`
	Actor       string `json:"actor"`
	AtMs        int64  `json:"at_ms"`
	Description string `json:"description" untrusted:"true"`
}

// SoundFileRequest names a file that an export wrote.
type SoundFileRequest struct {
	SoundID string `json:"sound_id"`
	Name    string `json:"name"`
}
