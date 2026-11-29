package service

import (
	"encoding/json"
	"slices"
	"time"

	core "github.com/AlexGalhardo/stuarty/core/approval"
)

// Job kinds (SDD-000 section 6).
const (
	JobIngest = "ingest"
	JobExport = "export"
	// JobExportBatch is the parent of an ExportBatch; its children are export jobs (SDD-004 section 8.4).
	JobExportBatch = "export_batch"
	JobFrame       = "frame"
	// JobImageExport records an ImageExport: an image belongs to no project, so the job has none (D-111).
	JobImageExport = "image.export"
)

// JobKindsInClear are the kinds whose input and result hold only ids, paths and options, so they are never sealed
// (SDD-005 section 5.17.2). The input of every other kind may hold the words of the person, and with an account it
// cannot be read while the studio is locked: such a job waits for the sign-in (SDD-005 section 14.9).
var JobKindsInClear = []string{JobIngest, JobExport, JobExportBatch, JobFrame, JobImageExport}

// JobSealed says whether the input of a job of the kind is sealed when the workspace has an account.
func JobSealed(kind string) bool { return !slices.Contains(JobKindsInClear, kind) }

// Job states.
const (
	JobQueued    = "queued"
	JobRunning   = "running"
	JobSucceeded = "succeeded"
	JobFailed    = "failed"
	JobCancelled = "cancelled"
)

// Codes that describe the outcome of a job (SDD-000 section 8); they travel
// inside the Job, not as the error of a call.
const (
	CodeIngestFailed = "E_INGEST_FAILED"
	CodeExportFailed = "E_EXPORT_FAILED"
	CodeVerifyFailed = "E_VERIFY_FAILED"
	CodeCancelled    = "E_CANCELLED"
)

// JobStartRequest starts a job of a project; only the kind "export" exists in
// this build.
type JobStartRequest struct {
	ProjectID  string          `json:"project_id"`
	TimelineID string          `json:"timeline_id,omitempty"` // SDD-003 section 1.7
	Kind       string          `json:"kind"`
	Args       json.RawMessage `json:"args,omitempty"`
	WaitMS     int             `json:"wait_ms,omitempty"`
	DryRun     bool            `json:"dry_run,omitempty"`
}

// ExportArgs are the arguments of an export job.
type ExportArgs struct {
	Start string `json:"start,omitempty"`
	End   string `json:"end,omitempty"`
	// Format is mp4 (the default), gif, wav or aac (SDD-004 section 8.1).
	Format string `json:"format,omitempty"`
	// At is the time of the frame of a png export, "0s" when absent; only for format png (VV-037).
	At string `json:"at,omitempty"`
	// Preset is a platform preset of SDD-004 section 8.2; it needs the format mp4.
	Preset string `json:"preset,omitempty"`
	// Codec is h264 (the default), hevc or av1, for the format mp4 (SDD-004 section 8.3).
	Codec string `json:"codec,omitempty"`
}

// JobGetRequest reads a job.
type JobGetRequest struct {
	JobID  string `json:"job_id"`
	WaitMS int    `json:"wait_ms,omitempty"`
}

// JobCancelRequest asks for the cancellation of a job.
type JobCancelRequest struct {
	JobID string `json:"job_id"`
}

// JobListRequest lists the jobs of a project. State empty is the queued and
// running jobs plus the 10 most recent final ones; "active", "all" and each
// state filter.
type JobListRequest struct {
	ProjectID  string `json:"project_id"`
	TimelineID string `json:"timeline_id,omitempty"` // SDD-003 section 1.7
	State      string `json:"state,omitempty"`
	Page
}

// JobListResult is a page of jobs, newest first.
type JobListResult struct {
	ProjectID  string  `json:"project_id"`
	Jobs       []Job   `json:"jobs"`
	NextCursor *string `json:"next_cursor"`
	Text       string  `json:"text"`
}

// VerifyCheck is one check of the verification of an export (ADR-0018 item 6).
type VerifyCheck struct {
	Name   string `json:"name"` // streams, duration, dimensions, pixel_format, faststart
	OK     bool   `json:"ok"`
	Detail string `json:"detail"`
}

// ExportResult is the result of a succeeded export (SDD-003 section 2.8).
type ExportResult struct {
	Revision     int64         `json:"revision"`
	Format       string        `json:"format,omitempty"` // mp4, gif, wav or aac; empty on a result stored before formats
	Path         string        `json:"path,omitempty"`   // absolute; local callers only
	DownloadURL  string        `json:"download_url"`
	Bytes        int64         `json:"bytes"`
	SHA256       string        `json:"sha256,omitempty"`
	Duration     TimeValue     `json:"duration"`
	Width        int           `json:"width"`
	Height       int           `json:"height"`
	FPS          string        `json:"fps"`
	VideoCodec   string        `json:"video_codec"`
	AudioCodec   string        `json:"audio_codec"`
	LoudnessLUFS *float64      `json:"loudness_lufs,omitempty"`
	Checks       []VerifyCheck `json:"checks"`
	// Preset is the platform preset the export was made for, when there was one.
	Preset string `json:"preset,omitempty"`
	// CodecFallback is the codec the preset preferred when this machine could not write it and the video
	// is H.264 instead; Notes say so in words (SDD-004 section 8.3).
	CodecFallback string   `json:"codec_fallback,omitempty"`
	Notes         []string `json:"notes,omitempty"`
}

// JobResult has exactly one member set.
type JobResult struct {
	Export     *ExportResult     `json:"export,omitempty"`
	Publish    *PublishResult    `json:"publish,omitempty"`
	Transcribe *TranscribeResult `json:"transcribe,omitempty"`
	// FaceTrack is the result of a face_track job (SDD-024 section 6).
	FaceTrack *FaceTrackResult `json:"face_track,omitempty"`
	// VideoAnalysis is the result of a video_analysis job (SDD-004 section 3.19).
	VideoAnalysis *VideoAnalysisResult `json:"video_analysis,omitempty"`
	// Batch is the state of the children of an export_batch job, read from them whenever the job is read.
	Batch *BatchResult `json:"batch,omitempty"`
	Text  *TextResult  `json:"text,omitempty"`
	// Generated is the files an image.generate or voice.generate job stored as assets (SDD-016 section 6.1).
	Generated *GeneratedResult `json:"generated,omitempty"`
	// Image is the file an image.export job wrote (SDD-021 section 6).
	Image *ImageExportResult `json:"image,omitempty"`
}

// Job is the job object of SDD-003 section 2.8.
type Job struct {
	JobID     string      `json:"job_id"`
	Kind      string      `json:"kind"`
	ProjectID *string     `json:"project_id"` // null for an ingest job
	State     string      `json:"state"`
	Progress  float64     `json:"progress"`
	Message   string      `json:"message,omitempty"`
	Result    *JobResult  `json:"result,omitempty"`
	Error     *Error      `json:"error,omitempty"`
	Lint      *LintTotals `json:"lint,omitempty"`
	// ApprovalID is the approval request of a job of a kind that needs approval (SDD-015 section 5).
	ApprovalID string `json:"approval_id,omitempty"`
	// Estimate is the cost estimated before a text generation runs (SDD-016 section 6); it is on the job from the
	// moment the job exists, also for a dry run and for a job that waits for approval.
	Estimate *core.Money `json:"estimate,omitempty"`
	// Warnings are notes about an accepted export that are not a reason to refuse it, such as a huge GIF.
	Warnings []string `json:"warnings,omitempty"`
	// DryRun marks the answer to a dry run: nothing was created, so JobID is empty and there is no job to read
	// with job_get; State is the one the job would start in (VV-303).
	DryRun     bool       `json:"dry_run,omitempty"`
	Actor      string     `json:"actor"`
	CreatedAt  time.Time  `json:"created_at"`
	StartedAt  *time.Time `json:"started_at,omitempty"`
	FinishedAt *time.Time `json:"finished_at,omitempty"`
	Text       string     `json:"text"`
}

// exportInput is the input column of an export job.
type exportInput struct {
	Revision int64       `json:"revision"`
	Start    int64       `json:"start_frame"`
	End      int64       `json:"end_frame"`
	Lint     *LintTotals `json:"lint,omitempty"`
	// Warnings are the notes of the start (VV-056), shown on the job.
	Warnings []string `json:"warnings,omitempty"`
	// Document is the canonical document of Revision, kept with the job so
	// that the export renders what was asked for even when edits land while
	// the job waits (SDD-003 section 2.8 rule 9).
	Document json.RawMessage `json:"document,omitempty"`
	// Nested are the canonical documents of the timelines the compositions of Document use, by id, taken at
	// the same moment (SDD-004 section 3.16).
	Nested map[string]json.RawMessage `json:"nested,omitempty"`
	// Format is "bundle" for the export of a .vvbundle (SDD-005 section 16); empty is a video.
	Format string `json:"format,omitempty"`
	// IncludeLog false leaves the operation log out of a bundle; nil means true.
	IncludeLog *bool `json:"include_log,omitempty"`
	// Preset and Codec are those of the export arguments (SDD-004 sections 8.2 and 8.3).
	Preset string `json:"preset,omitempty"`
	Codec  string `json:"codec,omitempty"`
	// Whole makes the bundle of the whole project (version 2) instead of one timeline; the job is kept on the
	// first active timeline.
	Whole bool `json:"whole,omitempty"`
}
