package service

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"path/filepath"
	"strings"
	"time"

	"github.com/AlexGalhardo/stuarty/core/command"
	"github.com/AlexGalhardo/stuarty/core/timeline"
	"github.com/AlexGalhardo/stuarty/core/videoanalysis"
	"github.com/AlexGalhardo/stuarty/engine/analysis"
	"github.com/AlexGalhardo/stuarty/engine/ffmpeg"
)

// JobVideoAnalysis is the kind of a video analysis job (SDD-004 section 3.19): the motion of the camera, the path
// of a box or the levels of the picture, by Stuarty's own code.
const JobVideoAnalysis = "video_analysis"

const analysisKind = "videoanalysis"

// defaultAnalysisFPS are the most pictures a second each analysis reads when the job names none: the first that
// keeps the range inside the limit, or the last one.
var defaultAnalysisFPS = map[string][]int{
	videoanalysis.AnalysisStabilize: {analysis.MaxRate, 15},
	videoanalysis.AnalysisTrack:     {analysis.MaxRate, 15, 5},
	videoanalysis.AnalysisColor:     {5, 1},
}

// VideoAnalysisArgs are the arguments of JobStart for a video analysis.
type VideoAnalysisArgs struct {
	AssetID string `json:"asset_id"`
	// Analysis is stabilize, track or color.
	Analysis string `json:"analysis"`
	// FPS is the most pictures analysed per second, 1 to 30 (the rate of the video divided by a whole number). When
	// zero it is 30, or lower for a range too long for that (5 for color).
	FPS int `json:"fps,omitempty"`
	// StartMS and EndMS are the range of the asset; an EndMS of zero is the end of the asset.
	StartMS int `json:"start_ms,omitempty"`
	EndMS   int `json:"end_ms,omitempty"`
	// Box and AtMS are the patch of a track: a rectangle in ten-thousandths of the frame, drawn on the picture at
	// AtMS (the start of the range when zero).
	Box  *videoanalysis.Box `json:"box,omitempty"`
	AtMS int                `json:"at_ms,omitempty"`
}

// VideoAnalysisResult is the result of a finished video analysis job.
type VideoAnalysisResult struct {
	AssetID  string `json:"asset_id"`
	Analysis string `json:"analysis"`
	// Track names the stored analysis: item.attach_track takes it as `track`.
	Track   string `json:"track"`
	Samples int    `json:"samples"`
	FPS     int    `json:"fps"`
}

// VideoAnalyzer runs one analysis. The product's one decodes with FFmpeg and works in engine/analysis; a test
// supplies a fake.
type VideoAnalyzer interface {
	Analyze(ctx context.Context, in *analysis.Input) (*videoanalysis.Artifact, error)
}

type ffmpegAnalyzer struct{ runner *ffmpeg.Runner }

func (a ffmpegAnalyzer) Analyze(ctx context.Context, in *analysis.Input) (*videoanalysis.Artifact, error) {
	return analysis.Run(ctx, a.runner, in)
}

type videoAnalysisInput struct {
	VideoAnalysisArgs
	Key string `json:"key"`
}

// analysisKey names a stored analysis: what it is, how it was sampled, the range and the box.
func analysisKey(a *VideoAnalysisArgs) string {
	key := fmt.Sprintf("%s-%d-%d-%d", a.Analysis, a.FPS, a.StartMS, a.EndMS)
	if a.Box != nil {
		key += fmt.Sprintf("-%d-%d-%d-%d-%d", a.Box.X, a.Box.Y, a.Box.Width, a.Box.Height, a.AtMS)
	}

	return key
}

func decodeVideoAnalysisArgs(raw json.RawMessage) (VideoAnalysisArgs, *Error) {
	var a VideoAnalysisArgs

	if len(bytes.TrimSpace(raw)) == 0 {
		return a, newError(command.CodeValidation, "args.asset_id and args.analysis are required.").
			withPath("args.asset_id").withHint("name the asset and the analysis: stabilize, track or color")
	}

	dec := json.NewDecoder(bytes.NewReader(raw))
	dec.DisallowUnknownFields()

	if err := dec.Decode(&a); err != nil {
		return a, newError(command.CodeValidation, "the arguments of a video analysis are not valid: %s.",
			command.JSONProblem(err)).withPath("args")
	}

	switch {
	case a.AssetID == "":
		return a, newError(command.CodeValidation, "args.asset_id is required.").withPath("args.asset_id")
	case a.Analysis != videoanalysis.AnalysisStabilize && a.Analysis != videoanalysis.AnalysisTrack &&
		a.Analysis != videoanalysis.AnalysisColor:
		return a, newError(command.CodeValidation, "args.analysis %q is not an analysis.", a.Analysis).
			withPath("args.analysis").withHint("use stabilize, track or color")
	case a.Analysis != videoanalysis.AnalysisTrack && (a.Box != nil || a.AtMS != 0):
		return a, newError(command.CodeValidation, "args.box and args.at_ms are for the track analysis only.").
			withPath("args.box")
	case a.Analysis == videoanalysis.AnalysisTrack && a.Box == nil:
		return a, newError(command.CodeValidation, "args.box is required for a track: the rectangle to follow.").
			withPath("args.box").withHint("give {x, y, width, height} in ten-thousandths of the frame")
	}

	if a.FPS < 0 || a.FPS > analysis.MaxRate {
		return a, newError(command.CodeValidation, "args.fps is %d; it must be 1 to 30.", a.FPS).
			withPath("args.fps").withHint("leave it out for the default of the analysis")
	}

	if a.StartMS < 0 || a.EndMS < 0 || a.EndMS != 0 && a.EndMS <= a.StartMS {
		return a, newError(command.CodeValidation, "args.start_ms and args.end_ms do not make a range.").
			withPath("args.end_ms").withHint("give end_ms after start_ms, or neither for the whole asset")
	}

	if b := a.Box; b != nil && (b.Width < 1 || b.Height < 1 || b.X < 0 || b.Y < 0 ||
		b.X+b.Width > videoanalysis.Unit || b.Y+b.Height > videoanalysis.Unit) {
		return a, newError(command.CodeValidation, "args.box is not inside the frame.").
			withPath("args.box").withHint("x, y, width and height are 0 to 10000 and the box stays inside")
	}

	return a, nil
}

// analysisInput is what engine/analysis needs of a job, and completes its arguments: the default fps, the start of
// the range moved back to the start of a picture, so that every sample is one picture of the video, and the
// picture of the box. The camera is measured on every picture up to 30 a second, or 15 when the range is too
// long for that; a shake between two samples cannot be seen.
func analysisInput(args *VideoAnalysisArgs, facts *AssetFacts) *analysis.Input {
	var rate timeline.Rational
	if facts.FrameRateNum != nil && facts.FrameRateDen != nil {
		rate = timeline.Rational{Num: *facts.FrameRateNum, Den: *facts.FrameRateDen}
	}

	if rate.Num > 0 && rate.Den > 0 {
		num, den := int64(rate.Num), int64(rate.Den)*1000
		frame := (int64(args.StartMS)*num + den - 1) / den // the first picture at or after the start

		if frame*den/num > int64(args.StartMS) {
			frame-- // not even its start rounded down to a millisecond is the start: the one on screen
		}

		args.StartMS = int(frame * den / num)
	}

	if args.Analysis == videoanalysis.AnalysisTrack && args.AtMS == 0 {
		args.AtMS = args.StartMS
	}

	in := &analysis.Input{
		Analysis: args.Analysis, SrcW: *facts.Width, SrcH: *facts.Height,
		StartMS: args.StartMS, EndMS: args.EndMS, Box: args.Box, AtMS: args.AtMS,
	}

	if facts.DurationMs == nil { // a still picture
		args.FPS, in.Rate = analysis.StillRate.Num, analysis.StillRate

		return in
	}

	if args.FPS > 0 {
		in.Rate = analysis.SampleRate(rate, args.FPS)

		return in
	}

	for _, fps := range defaultAnalysisFPS[args.Analysis] {
		args.FPS, in.Rate = fps, analysis.SampleRate(rate, fps)
		if in.Frames() <= in.Limit() {
			break
		}
	}

	return in
}

func (s *svc) analyzer() (VideoAnalyzer, error) {
	if s.analyzers != nil {
		return s.analyzers, nil
	}

	if s.media.Runner == nil {
		return nil, newError(command.CodeInvalidState, "video analysis needs FFmpeg, and none is installed.").
			withHint("run the setup of the media tools")
	}

	return ffmpegAnalyzer{runner: s.media.Runner}, nil
}

// startVideoAnalysis is JobStart for kind video_analysis.
func (s *svc) startVideoAnalysis(ctx context.Context, c Caller, req JobStartRequest) (*Job, error) {
	args, aerr := decodeVideoAnalysisArgs(req.Args)
	if aerr != nil {
		return nil, aerr
	}

	project, lerr := s.loadProject(ctx, c, req.ProjectID)
	if lerr != nil {
		return nil, lerr
	}

	if project.State == ProjectTrashed {
		return nil, projectInTrash(project.ID)
	}

	pa, err := s.store.Assets().GetProjectAsset(ctx, project.ID, args.AssetID)
	if err != nil || pa.State == ProjectAssetTrashed {
		return nil, newError(command.CodeNotFound, "the project has no asset %s.", args.AssetID).
			withPath("args.asset_id").withHint("list the assets with media_inspect and no asset_id")
	}

	ar, err := s.store.Assets().Get(ctx, pa.AssetHash)
	if err != nil {
		return nil, asError(err)
	}

	if ar.IngestState != IngestReady {
		return nil, newError("E_ASSET_NOT_READY", "the asset is %s; it cannot be analysed yet.", ar.IngestState).
			withHint("wait for the asset to be ready")
	}

	// A picture has levels and no motion.
	still := ar.Kind == "image" && args.Analysis == videoanalysis.AnalysisColor
	if !still && (ar.Kind != "video" || ar.Facts.DurationMs == nil) || ar.Facts.Width == nil || ar.Facts.Height == nil {
		return nil, newError(command.CodeInvalidState, "the asset %s is not a video with a known size.", args.AssetID).
			withPath("args.asset_id").withHint("use a video, or a picture for the color analysis")
	}

	duration := analysis.StillMS
	if still {
		args.StartMS, args.EndMS = 0, duration
	} else {
		duration = int(*ar.Facts.DurationMs)
	}

	if args.EndMS == 0 {
		args.EndMS = duration
	}

	args.EndMS = min(args.EndMS, duration)
	if args.StartMS >= args.EndMS {
		return nil, newError(
			command.CodeValidation,
			"args.start_ms is past the end of the asset.",
		).withPath("args.start_ms")
	}

	in := analysisInput(&args, &ar.Facts)
	in.Source, in.WorkDir = "x", &ffmpeg.RunDir{}

	if frames, limit := in.Frames(), in.Limit(); frames > limit {
		return nil, newError("E_LIMIT_EXCEEDED", "The range is %d pictures at %d a second; the limit is %d.",
			frames, args.FPS, limit).
			withLimit("analysis_frames", int64(frames), int64(limit)).
			withHint("analyse a shorter range with start_ms and end_ms, or a lower fps")
	}

	if verr := in.Validate(); verr != nil {
		return nil, newError(command.CodeValidation, "%s.", verr.Error()).withPath("args")
	}

	if _, aerr := s.analyzer(); aerr != nil {
		return nil, aerr
	}

	key := analysisKey(&args)
	projectID, hash := project.ID, pa.AssetHash

	job := JobRow{
		ID:        s.newIDs("job"),
		Kind:      JobVideoAnalysis,
		ProjectID: &projectID,
		AssetHash: &hash,
		Actor:     c.Actor,
		State:     JobQueued,
		Input:     marshalOrNull(videoAnalysisInput{VideoAnalysisArgs: args, Key: key}),
	}

	if req.DryRun {
		return s.dryRunView(c, job), nil
	}

	lim := &JobLimit{Kind: JobVideoAnalysis, Max: 1, Actor: c.Actor, MaxPerActor: 1}

	err = s.store.Write(ctx, func(ctx context.Context, tx Tx) error {
		now := s.nowMs()
		job.CreatedMs, job.UpdatedMs = now, now

		if err := tx.Jobs().CreateLimited(ctx, job, lim); err != nil {
			return err
		}

		if err := tx.Audit().Append(ctx, AuditRow{
			AtMs: now, Actor: c.Actor, Action: "job.start", ProjectID: &projectID, SubjectID: &job.ID,
		}); err != nil {
			return err
		}

		queued := job
		tx.AfterCommit(func() { s.emitJob(ctx, &queued) })

		if s.enqueue != nil {
			return s.enqueue.Enqueue(ctx, tx, queueKindFor(job.Kind), job.ID)
		}

		return nil
	})
	if err != nil {
		return nil, callerError(c, asError(err))
	}

	if req.WaitMS > 0 {
		s.waitJob(ctx, job.ID, time.Duration(req.WaitMS)*time.Millisecond)
	}

	row, gerr := s.store.Jobs().Get(ctx, job.ID)
	if gerr != nil {
		return nil, asError(gerr)
	}

	return s.jobView(c, row, req.WaitMS > 0), nil
}

// runVideoAnalysis is the handler of a video analysis job: find the stored artifact or analyse, validate, write,
// record. The same asset, analysis, range, fps and box give the same artifact, so a repeated job returns at once.
func (s *svc) runVideoAnalysis(ctx context.Context, job *JobRow, pw *progress) (json.RawMessage, error) {
	var in videoAnalysisInput
	if job.AssetHash == nil || json.Unmarshal(job.Input, &in) != nil {
		return nil, internalError()
	}

	hash := *job.AssetHash
	hexHash := strings.TrimPrefix(hash, "sha256:")

	arts, err := s.store.Assets().Artifacts(ctx, hash)
	if err != nil {
		return nil, err
	}

	if body := s.readArtifact(arts, analysisKind, in.Key); body != nil {
		return analysisResult(&in, body)
	}

	runner, aerr := s.analyzer()
	if aerr != nil {
		return nil, aerr
	}

	ar, err := s.store.Assets().Get(ctx, hash)
	if err != nil {
		return nil, err
	}

	video, ok := faceVideoArtifact(arts)
	if !ok || ar.Facts.Width == nil || ar.Facts.Height == nil {
		return nil, newError(command.CodeInvalidState, "the asset has no video to analyse yet.")
	}

	source, ok := s.artifactPath(video.RelPath)
	if !ok {
		return nil, internalError()
	}

	if cerr := s.checkDisk(); cerr != nil {
		return nil, cerr
	}

	var runDir *ffmpeg.RunDir

	if s.media.Runner != nil {
		if runDir, err = s.media.Runner.NewJobRunDir("videoanalysis-" + job.ID); err != nil {
			return nil, err
		}

		defer func() { _ = runDir.Remove() }()
	}

	pw.report(ctx, 0.03, "reading the video")

	run := analysisInput(&in.VideoAnalysisArgs, &ar.Facts)
	run.Source, run.WorkDir = source, runDir
	run.InputDirs = []string{filepath.Join(s.workspace, "artifacts", hexHash)}
	run.Progress = func(done, total int) {
		if total > 0 {
			pw.report(ctx, 0.05+0.9*float64(min(done, total))/float64(total), "analysing the pictures")
		}
	}

	artifact, aerr2 := runner.Analyze(ctx, run)
	if aerr2 != nil {
		return nil, analysisFailure(aerr2)
	}

	if verr := artifact.Validate(); verr != nil {
		return nil, newError(command.CodeInternal, "the analysis failed verification.").withDetail("reason", "protocol")
	}

	pw.report(ctx, 0.97, "writing the analysis")

	body, merr := json.Marshal(artifact)
	if merr != nil || len(body) > videoanalysis.MaxBytes {
		return nil, internalError()
	}

	rel := "artifacts/" + hexHash + "/" + analysisKind + "-1-" + in.Key + ".json"
	if werr := writeFileAtomic(filepath.Join(s.workspace, filepath.FromSlash(rel)), body); werr != nil {
		return nil, internalError()
	}

	sum := sha256.Sum256(body)

	if perr := s.store.Assets().PutArtifact(ctx, ArtifactRow{
		AssetHash: hash, Kind: analysisKind, Profile: 1, Variant: in.Key, Ext: "json", RelPath: rel,
		SizeBytes: int64(len(body)), SHA256: hex.EncodeToString(sum[:]), CreatedMs: s.nowMs(),
	}); perr != nil {
		return nil, perr
	}

	return analysisResult(&in, body)
}

// analysisFailure turns an error of the analysis itself into a service error. A cancellation, an error of FFmpeg
// and an error of the service keep their own code and hint.
func analysisFailure(err error) error {
	_, own := errors.AsType[*Error](err)
	_, fromFFmpeg := errors.AsType[*ffmpeg.Error](err)

	if own || fromFFmpeg || errors.Is(err, context.Canceled) {
		return err
	}

	if errors.Is(err, context.DeadlineExceeded) {
		return newError(command.CodeInternal, "The video analysis took too long and was stopped.").
			withDetail("reason", "timeout").withHint("analyse a shorter range with start_ms and end_ms, or a lower fps")
	}

	return newError(
		command.CodeInternal,
		"The video analysis failed: %s.",
		err.Error(),
	).withDetail("reason", "analysis")
}

func analysisResult(in *videoAnalysisInput, body []byte) (json.RawMessage, error) {
	var a videoanalysis.Artifact
	if json.Unmarshal(body, &a) != nil || a.Validate() != nil {
		return nil, newError(command.CodeInternal, "the stored analysis cannot be read.").
			withDetail("reason", "output_missing")
	}

	n := len(a.Camera) + len(a.Path)
	if a.Levels != nil {
		n = a.Levels.Samples
	}

	raw, err := json.Marshal(JobResult{VideoAnalysis: &VideoAnalysisResult{
		AssetID: in.AssetID, Analysis: a.Analysis, Track: in.Key, Samples: n, FPS: in.FPS,
	}})
	if err != nil {
		return nil, internalError()
	}

	return raw, nil
}
