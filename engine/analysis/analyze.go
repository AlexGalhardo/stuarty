// Package analysis is Stuarty's own analysis of video pixels for epic 115 (SDD-004 §3.19): the motion of the camera
// (stabilization), the path of a box (tracking) and the levels of the picture (auto colour). FFmpeg, the LGPL
// build and a separate process, decodes the frames; everything after that is plain Go with the standard library,
// no model and nothing GPL (libvidstab is forbidden by ADR-0011).
package analysis

import (
	"context"
	"errors"
	"fmt"
	"time"

	"github.com/AlexGalhardo/stuarty/core/timeline"
	"github.com/AlexGalhardo/stuarty/core/videoanalysis"
	"github.com/AlexGalhardo/stuarty/engine/ffmpeg"
	"github.com/AlexGalhardo/stuarty/engine/ffmpeg/ffargs"
)

// The longest side of the analysed pictures. The camera is measured on larger ones, one at a time; a track keeps
// all of its pictures in memory, because it goes backward too.
const (
	CameraSide = 576
	TrackSide  = 320
	ColorSide  = 192
)

const (
	// MaxFrames bounds one analysis: two minutes at 30 frames a second.
	MaxFrames = 3600
	// MaxTrackBytes bounds the pictures a track keeps in memory.
	MaxTrackBytes = 256 << 20
	// MaxRate is the most pictures a second an analysis reads.
	MaxRate = 30
)

// StillMS and StillRate are the range and the rate that read a still picture once: FFmpeg gives it a 25th of a
// second, and a lower rate would round that to no picture.
const StillMS = 1000

// StillRate goes with StillMS.
var StillRate = timeline.Rational{Num: 25, Den: 1}

// Input is one analysis.
type Input struct {
	Analysis string // videoanalysis.AnalysisStabilize, AnalysisTrack or AnalysisColor
	Source   string // the video file the analysis reads: the proxy of the asset
	// InputDirs are the artifact folders the argv may read.
	InputDirs []string
	WorkDir   *ffmpeg.RunDir
	// SrcW and SrcH are the size of the original video, which fixes the aspect of the analysed frames.
	SrcW, SrcH     int
	StartMS, EndMS int
	// Rate is the pictures analysed a second (SampleRate).
	Rate timeline.Rational
	// Box and AtMS are the patch of a track: the box in ten-thousandths of the frame, drawn on the picture at AtMS.
	Box  *videoanalysis.Box
	AtMS int
	// Progress is told how many steps were done of how many: a picture read, and for a track a picture searched.
	Progress func(done, total int)
}

// SampleRate is the rate at which a video of rate src is analysed with at most limit pictures a second: src
// divided by the smallest whole number that brings it within limit, so that every sample is one picture of the
// video and none is a repeat or a mix. A video of no known rate is read at limit.
func SampleRate(src timeline.Rational, limit int) timeline.Rational {
	if src.Num < 1 || src.Den < 1 || limit < 1 {
		return timeline.Rational{Num: max(limit, 1), Den: 1}
	}

	k := max((src.Num+limit*src.Den-1)/(limit*src.Den), 1)
	num, den := src.Num, src.Den*k

	a, b := num, den
	for b != 0 {
		a, b = b, a%b
	}

	return timeline.Rational{Num: num / a, Den: den / a}
}

// Validate checks what Run relies on.
func (in *Input) Validate() error {
	switch {
	case in.WorkDir == nil || in.Source == "":
		return errors.New("analysis: a source and a run directory are required")
	case in.SrcW < 1 || in.SrcH < 1 || in.SrcW > videoanalysis.MaxSide || in.SrcH > videoanalysis.MaxSide:
		return errors.New("analysis: the source size is outside the limits")
	case !timeline.ValidSampleRate(in.Rate):
		return errors.New("analysis: the rate is above 0 and at most 30")
	case in.StartMS < 0 || in.EndMS <= in.StartMS:
		return errors.New("analysis: the range is empty")
	}

	switch in.Analysis {
	case videoanalysis.AnalysisStabilize, videoanalysis.AnalysisColor:
	case videoanalysis.AnalysisTrack:
		b := in.Box
		if b == nil || b.Width < 1 || b.Height < 1 || b.X < 0 || b.Y < 0 || b.X+b.Width > videoanalysis.Unit ||
			b.Y+b.Height > videoanalysis.Unit {
			return errors.New("analysis: the box is not inside the frame")
		}

		if in.AtMS < in.StartMS || in.AtMS >= in.EndMS {
			return errors.New("analysis: the picture of the box is outside the range")
		}
	default:
		return fmt.Errorf("analysis: %q is not an analysis", in.Analysis)
	}

	if in.Frames() > in.Limit() {
		return fmt.Errorf("analysis: %d frames are more than the limit of %d", in.Frames(), in.Limit())
	}

	return nil
}

// Frames is the number of frames the range holds at its rate.
func (in *Input) Frames() int {
	return int(int64(in.EndMS-in.StartMS)*int64(in.Rate.Num)/(1000*int64(in.Rate.Den))) + 1
}

// Limit is the most frames the analysis may read: for a track also what MaxTrackBytes holds.
func (in *Input) Limit() int {
	if in.Analysis != videoanalysis.AnalysisTrack {
		return MaxFrames
	}

	w, h := in.Size()

	return min(MaxFrames, MaxTrackBytes/(w*h))
}

// Size is the size of the analysed frames: the aspect of the source with the longest side of the analysis, even
// numbers, never larger than the source. The memory of a frame is therefore bounded whatever the aspect.
func (in *Input) Size() (w, h int) {
	side := map[string]int{
		videoanalysis.AnalysisStabilize: CameraSide, videoanalysis.AnalysisTrack: TrackSide,
	}[in.Analysis]
	if side == 0 {
		side = ColorSide
	}

	long := max(in.SrcW, in.SrcH)
	side = min(side, long)
	even := func(v int) int { return max((v*side+long/2)/long/2*2, 2) }

	return even(in.SrcW), even(in.SrcH)
}

// Deadline bounds a run: the range and a minute of start-up, at most an hour.
func (in *Input) Deadline() time.Duration {
	return min(time.Duration(in.EndMS-in.StartMS)*time.Millisecond+time.Minute, time.Hour)
}

func (in *Input) pixFmt() (name string, bytes int) {
	if in.Analysis == videoanalysis.AnalysisColor {
		return "rgb24", 3
	}

	return "gray", 1
}

// timeOf is the instant of sample i in the asset, in milliseconds.
func (in *Input) timeOf(i int) int {
	return in.StartMS + int(int64(i)*1000*int64(in.Rate.Den)/int64(in.Rate.Num))
}

// argv is the FFmpeg command that writes the analysis frames: the range sampled at the rate and scaled, one
// picture after the other on a pipe.
func (in *Input) argv(r *ffmpeg.Runner) ([]string, error) {
	w, h := in.Size()
	pix, _ := in.pixFmt()
	vf := ffargs.Chain1(
		ffargs.Filter(fmt.Sprintf("fps=%d/%d", in.Rate.Num, in.Rate.Den)),
		ffargs.Filter(fmt.Sprintf("scale=%d:%d:flags=bilinear", w, h)),
	)

	return ffargs.Cmd{
		LogErrorOnly: true,
		Threads:      r.In.ThreadLimit(),
		Inputs:       []ffargs.Input{ffargs.FileInput(in.Source).At(int64(in.StartMS))},
		Outputs: []ffargs.Output{{
			Format: "rawvideo", Pipe: true, Maps: []string{"0:v:0"}, NoAudio: true, NoSubs: true, NoData: true, VF: vf,
			Opts: []ffargs.Opt{
				ffargs.Enum("-pix_fmt", pix),
				ffargs.Enum("-t", fmt.Sprintf("%.3f", float64(in.EndMS-in.StartMS)/1000)),
			},
		}},
	}.Argv(r.Policy(in.WorkDir, in.InputDirs...))
}

// Run decodes the range and analyses it. The same frames and the same input give the same artifact. It stops at
// the first picture after ctx ends, in the search of a track too.
func Run(ctx context.Context, r *ffmpeg.Runner, in *Input) (*videoanalysis.Artifact, error) {
	if err := in.Validate(); err != nil {
		return nil, err
	}

	argv, err := in.argv(r)
	if err != nil {
		return nil, err
	}

	ctx, cancel := context.WithTimeout(ctx, in.Deadline())
	defer cancel()

	an := newAnalyser(ctx, in)

	if _, err := r.RunFFmpeg(
		ctx,
		ffmpeg.Request{Dir: in.WorkDir, Argv: argv, InputDirs: in.InputDirs, Deadline: in.Deadline(), Stdout: an},
	); err != nil {
		if ctx.Err() != nil {
			return nil, ctx.Err()
		}

		return nil, err
	}

	return an.artifact()
}

// analyser takes the frames FFmpeg writes on a pipe, one whole picture at a time. Only a track keeps them: the
// camera needs the picture before, and the levels none.
type analyser struct {
	//nolint:containedctx // the writer of one run, which has no other way to learn that it ended
	ctx    context.Context
	in     *Input
	w, h   int
	size   int
	buf    []byte
	n      int
	camera cameraTracker
	hist   Histogram
	frames []*Gray
}

func newAnalyser(ctx context.Context, in *Input) *analyser {
	w, h := in.Size()
	_, bytes := in.pixFmt()

	return &analyser{ctx: ctx, in: in, w: w, h: h, size: w * h * bytes}
}

func (a *analyser) Write(p []byte) (int, error) {
	n := len(p)

	for len(p) > 0 {
		take := min(a.size-len(a.buf), len(p))
		a.buf, p = append(a.buf, p[:take]...), p[take:]

		if len(a.buf) < a.size {
			break
		}

		if err := a.ctx.Err(); err != nil {
			return 0, err
		}

		if a.n >= a.in.Frames()+2 {
			return 0, errors.New("analysis: the video gave more frames than the range holds")
		}

		a.picture()

		a.buf = a.buf[:0]
		a.n++
		a.report(a.n)
	}

	return n, nil
}

// picture takes the whole picture in buf, which is overwritten by the next one.
func (a *analyser) picture() {
	switch a.in.Analysis {
	case videoanalysis.AnalysisColor:
		a.hist.AddRGB24(a.buf)
	case videoanalysis.AnalysisStabilize:
		a.camera.add(&Gray{W: a.w, H: a.h, Pix: append([]byte(nil), a.buf...)}, a.in.timeOf(a.n))
	default:
		a.frames = append(a.frames, &Gray{W: a.w, H: a.h, Pix: append([]byte(nil), a.buf...)})
	}
}

func (a *analyser) report(done int) {
	if a.in.Progress == nil {
		return
	}

	total := a.in.Frames()
	if a.in.Analysis == videoanalysis.AnalysisTrack {
		total *= 2
	}

	a.in.Progress(min(done, total), total)
}

// artifact turns what was read into the artifact.
func (a *analyser) artifact() (*videoanalysis.Artifact, error) {
	in := a.in

	if a.n < 1 || a.n < 2 && in.Analysis != videoanalysis.AnalysisColor {
		return nil, errors.New("analysis: the video gave fewer than 2 frames in the range")
	}

	out := &videoanalysis.Artifact{
		Version: videoanalysis.Version, Analysis: in.Analysis, Provider: videoanalysis.Provider,
		Source:  videoanalysis.Source{Width: in.SrcW, Height: in.SrcH},
		StartMS: in.StartMS, EndMS: max(in.EndMS, in.timeOf(a.n-1)), Rate: in.Rate,
	}

	switch in.Analysis {
	case videoanalysis.AnalysisColor:
		out.Levels = a.hist.Levels()
	case videoanalysis.AnalysisStabilize:
		out.Camera = a.camera.samples
	default:
		times := make([]int, a.n)
		for i := range times {
			times[i] = in.timeOf(i)
		}

		// The picture of the box is the one shown at AtMS; the artifact keeps the instant the person chose.
		at := int(int64(in.AtMS-in.StartMS) * int64(in.Rate.Num) / (1000 * int64(in.Rate.Den)))

		path, err := TrackBox(
			a.ctx,
			a.frames,
			times,
			min(max(at, 0), a.n-1),
			*in.Box,
			func(done int) { a.report(a.n + done) },
		)
		if err != nil {
			return nil, err
		}

		out.Box, out.AtMS, out.Path = in.Box, in.AtMS, path
	}

	return out, nil
}
