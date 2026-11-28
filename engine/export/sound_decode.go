package export

import (
	"context"
	"time"

	"github.com/AlexGalhardo/stuarty/engine/audio"
	"github.com/AlexGalhardo/stuarty/engine/ffmpeg"
	"github.com/AlexGalhardo/stuarty/engine/ffmpeg/ffargs"
)

// DecodeSoundWAV writes the audio of a prepared file of the workspace (the normalized video of an asset) as a 48 kHz
// stereo 16-bit WAV, the form the Sound Editor reads (SDD-026 section 5). in must be a file under inputDir, out a file
// of dir, the run directory of the job. A file with no audio is an error.
func DecodeSoundWAV(
	ctx context.Context, r *ffmpeg.Runner, dir *ffmpeg.RunDir, in, inputDir, out string, deadline time.Duration,
) error {
	argv, err := ffargs.Cmd{
		Progress: true,
		Inputs:   []ffargs.Input{ffargs.FileInput(in)},
		Outputs: []ffargs.Output{{
			Format: "wav", Path: out, Maps: []string{"0:a:0"}, NoVideo: true,
			Opts: append([]ffargs.Opt{
				ffargs.Enum(
					"-c:a",
					"pcm_s16le",
				),
				ffargs.Int("-ar", audio.SampleRate),
				ffargs.Int("-ac", audio.Channels),
			}, ffargs.Bitexact()...),
		}},
	}.Argv(r.Policy(dir, inputDir))
	if err != nil {
		return exportErr(ReasonAudio, "The audio decoder command was refused.", err, "")
	}

	res, err := r.RunFFmpeg(ctx, ffmpeg.Request{
		Dir: dir, Argv: argv, InputDirs: []string{inputDir}, Deadline: deadline,
		DeadlineCeiling: ffmpeg.ExportDeadlineCeiling, OutputPath: out,
	})
	if err != nil {
		return wrapRun(err, ReasonAudio, "The sound of the file could not be decoded.", res.Stderr)
	}

	return nil
}
