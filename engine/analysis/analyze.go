// Package analysis is Stuarty's own analysis of video pixels for epic 115 (SDD-004 §3.19): the motion of the camera
// (stabilization), the path of a box (tracking) and the levels of the picture (auto colour). FFmpeg, the LGPL
// build and a separate process, decodes the frames; everything after that is plain Go with the standard library,
// no model and nothing GPL (libvidstab is forbidden by ADR-0011).
package analysis

import (
	"context"
	"errors"
	"fmt"
	"strconv"
	"time"

	"github.com/AlexGalhardo/stuarty/core/videoanalysis"
	"github.com/AlexGalhardo/stuarty/engine/ffmpeg"
	"github.com/AlexGalhardo/stuarty/engine/ffmpeg/ffargs"
)

const (
	// Width is the width the frames are analysed at.
	Width = 192
	// MaxFrames bounds one analysis: two minutes at 30 frames a second.
	MaxFrames = 3600
)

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
	FPS            int
	// Box and AtMS are the patch of a track: the box in ten-thousandths of the frame, drawn on the picture at AtMS.
	Box  *videoanalysis.Box
	AtMS int
	// Progress is told how many frames were read of how many.
	Progress func(done, total int)
}

// Validate checks what Run relies on.
func (in *Input) Validate() error {
	switch {
	case in.WorkDir == nil || in.Source == "":
		return errors.New("analysis: a source and a run directory are required")
	case in.SrcW < 1 || in.SrcH < 1 || in.SrcW > videoanalysis.MaxSide || in.SrcH > videoanalysis.MaxSide:
		return errors.New("analysis: the source size is outside the limits")
	case in.FPS < 1 || in.FPS > 30:
		return errors.New("analysis: fps is from 1 to 30")
	case in.StartMS < 0 || in.EndMS <= in.StartMS:
		return errors.New("analysis: the range is empty")
	case in.Frames() > MaxFrames:
		return fmt.Errorf("analysis: %d frames are more than the limit of %d", in.Frames(), MaxFrames)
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

	return nil
}

// Frames is the number of frames the range holds at its fps.
func (in *Input) Frames() int {
	return (in.EndMS-in.StartMS)*in.FPS/1000 + 1
}

// Height is the height of the analysed frames: the aspect of the source, rounded to an even number.
func (in *Input) Height() int {
	h := (in.SrcH*Width + in.SrcW/2) / in.SrcW

	return max(h-h%2, 2)
}

// Deadline bounds a run: the range and a minute of start-up, at most an hour.
func (in *Input) Deadline() time.Duration {
	return min(time.Duration(in.EndMS-in.StartMS)*time.Millisecond+time.Minute, time.Hour)
}

func (in *Input) pixFmt() string {
	if in.Analysis == videoanalysis.AnalysisColor {
		return "rgb24"
	}

	return "gray"
}

// argv is the FFmpeg command that writes the analysis frames: the range sampled at fps, scaled to Width, one
// picture after the other on a pipe.
func (in *Input) argv(r *ffmpeg.Runner) ([]string, error) {
	vf := ffargs.Chain1(
		ffargs.Filter("fps="+strconv.Itoa(in.FPS)+"/1"),
		ffargs.Filter(fmt.Sprintf("scale=%d:%d:flags=bilinear", Width, in.Height())),
	)
	secs := strconv.FormatFloat(float64(in.EndMS-in.StartMS)/1000, 'f', 3, 64)

	return ffargs.Cmd{
		LogErrorOnly: true,
		Threads:      r.In.ThreadLimit(),
		Inputs:       []ffargs.Input{ffargs.FileInput(in.Source).At(int64(in.StartMS))},
		Outputs: []ffargs.Output{{
			Format: "rawvideo", Pipe: true, Maps: []string{"0:v:0"}, NoAudio: true, NoSubs: true, NoData: true, VF: vf,
			Opts: []ffargs.Opt{ffargs.Enum("-pix_fmt", in.pixFmt()), ffargs.Enum("-t", secs)},
		}},
	}.Argv(r.Policy(in.WorkDir, in.InputDirs...))
}

// Run decodes the range and analyses it. The same frames and the same input give the same artifact.
func Run(ctx context.Context, r *ffmpeg.Runner, in *Input) (*videoanalysis.Artifact, error) {
	if err := in.Validate(); err != nil {
		return nil, err
	}

	argv, err := in.argv(r)
	if err != nil {
		return nil, err
	}

	bytesPer := Width * in.Height()
	if in.Analysis == videoanalysis.AnalysisColor {
		bytesPer *= 3
	}

	sink := &frameSink{size: bytesPer, max: in.Frames() + 2, progress: in.Progress, total: in.Frames()}

	if _, err := r.RunFFmpeg(
		ctx,
		ffmpeg.Request{Dir: in.WorkDir, Argv: argv, InputDirs: in.InputDirs, Deadline: in.Deadline(), Stdout: sink},
	); err != nil {
		return nil, err
	}

	if len(sink.frames) < 2 {
		return nil, errors.New("analysis: the video gave fewer than 2 frames in the range")
	}

	return in.analyse(sink.frames), nil
}

// analyse turns the decoded frames into the artifact.
func (in *Input) analyse(raw [][]byte) *videoanalysis.Artifact {
	h := in.Height()
	times := make([]int, len(raw))

	for i := range times {
		times[i] = in.StartMS + i*1000/in.FPS
	}

	a := &videoanalysis.Artifact{
		Version: videoanalysis.Version, Analysis: in.Analysis, Provider: videoanalysis.Provider,
		Source:  videoanalysis.Source{Width: in.SrcW, Height: in.SrcH},
		StartMS: in.StartMS, EndMS: in.EndMS, FPS: in.FPS,
	}

	if in.Analysis == videoanalysis.AnalysisColor {
		var hist Histogram
		for _, f := range raw {
			hist.AddRGB24(f)
		}

		a.Levels = hist.Levels()

		return a
	}

	frames := make([]*Gray, len(raw))
	for i, f := range raw {
		frames[i] = &Gray{W: Width, H: h, Pix: f}
	}

	if in.Analysis == videoanalysis.AnalysisStabilize {
		a.Camera = CameraTrack(frames, times)

		return a
	}

	// The picture of the box is the frame nearest to AtMS; the artifact keeps the instant the person chose.
	at := min(max((in.AtMS-in.StartMS)*in.FPS/1000, 0), len(frames)-1)
	a.Box, a.AtMS = in.Box, in.AtMS
	a.Path = TrackBox(frames, times, at, *in.Box)

	return a
}

// frameSink collects the frames FFmpeg writes on a pipe: size bytes each, at most max of them.
type frameSink struct {
	size, max, total int
	progress         func(done, total int)
	buf              []byte
	frames           [][]byte
}

func (s *frameSink) Write(p []byte) (int, error) {
	n := len(p)
	s.buf = append(s.buf, p...)

	for len(s.buf) >= s.size {
		if len(s.frames) >= s.max {
			return 0, errors.New("analysis: the video gave more frames than the range holds")
		}

		s.frames = append(s.frames, append([]byte(nil), s.buf[:s.size]...))
		s.buf = s.buf[s.size:]

		if s.progress != nil {
			s.progress(len(s.frames), s.total)
		}
	}

	return n, nil
}
