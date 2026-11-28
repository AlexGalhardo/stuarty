package export

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"math"
	"os"
	"strconv"
	"strings"
	"time"

	"github.com/AlexGalhardo/stuarty/engine/audio"
	"github.com/AlexGalhardo/stuarty/engine/ffmpeg"
	"github.com/AlexGalhardo/stuarty/engine/ffmpeg/ffargs"
)

// SoundFormat is a file format of the Sound Editor (SDD-026 section 7).
type SoundFormat string

// The formats of SoundExport.
const (
	SoundWAV  SoundFormat = "wav"
	SoundFLAC SoundFormat = "flac"
	SoundMP3  SoundFormat = "mp3"
	SoundAAC  SoundFormat = "aac"
	SoundOpus SoundFormat = "opus"
)

// SoundFormats lists them in the order of SDD-000 section 21.
var SoundFormats = []SoundFormat{SoundWAV, SoundFLAC, SoundMP3, SoundAAC, SoundOpus}

// Ext is the extension of a file of the format.
func (f SoundFormat) Ext() string {
	switch f {
	case SoundAAC:
		return ".m4a"
	case SoundOpus:
		return ".opus"
	case SoundWAV, SoundFLAC, SoundMP3:
		return "." + string(f)
	}

	return ""
}

// Lossy reports whether the encoder drops information, so the loudness stage leaves room for its overshoot.
func (f SoundFormat) Lossy() bool { return f == SoundMP3 || f == SoundAAC || f == SoundOpus }

// LossyHeadroomDB is how much lower than the ceiling of the document the loudness stage limits the true peak for a
// lossy format: an encoder overshoots the peak of what it is given by up to a third of a dB, and the file must
// stay under the ceiling (SDD-026 section 6).
const LossyHeadroomDB = 0.5

// SoundTags are the metadata written to the file.
type SoundTags struct {
	Title, Artist, Album, Date, Comment string
}

// SoundChapter is a chapter: a name and where it starts, in milliseconds.
type SoundChapter struct {
	StartMS int64
	Title   string
}

// The limits of the options (SDD-026 section 7).
const (
	MinBitrateKbps = 24
	MaxBitrateKbps = 320
	maxTagBytes    = 512
)

// SoundJob is one encode of the float WAV a render made.
type SoundJob struct {
	Runner *ffmpeg.Runner
	Dir    *ffmpeg.RunDir
	// Input is the 48 kHz stereo 32-bit float WAV, a file of Dir; Out the file to make, also in Dir.
	Input, Out string
	Format     SoundFormat
	// Rate is the sample rate of the document: 44100 or 48000.
	Rate int
	// BitDepth is 16, 24 or 32 for a WAV, 16 or 24 for a FLAC.
	BitDepth int
	// BitrateKbps is for the lossy formats; VBRQuality (0 best to 9) replaces it for an MP3.
	BitrateKbps int
	VBRQuality  *int
	Tags        SoundTags
	Chapters    []SoundChapter
	DurationMS  int64 // the length of the render, for the check of the file
	JobID       string
	MaxBytes    int64
	Deadline    time.Duration
}

// SoundVerified is what the check of the file found.
type SoundVerified struct {
	DurationMS int64  `json:"duration_ms"`
	Bytes      int64  `json:"bytes"`
	Codec      string `json:"codec"`
	SampleRate int    `json:"sample_rate"`
	Chapters   int    `json:"chapters"`
}

// escapeMeta escapes a value of an ffmetadata file: = ; # \ and the line break.
func escapeMeta(s string) string {
	var b strings.Builder

	for _, r := range s {
		switch r {
		case '=', ';', '#', '\\':
			b.WriteByte('\\')
			b.WriteRune(r)
		case '\n', '\r':
			b.WriteString("\\\n")
		default:
			b.WriteRune(r)
		}
	}

	return b.String()
}

func cutTag(s string) string {
	if len(s) <= maxTagBytes {
		return s
	}

	return strings.ToValidUTF8(s[:maxTagBytes], "")
}

// vorbisTime is a chapter time as the Vorbis comment convention writes it: hh:mm:ss.mmm.
func vorbisTime(ms int64) string {
	return fmt.Sprintf("%02d:%02d:%02d.%03d", ms/3600000, ms/60000%60, ms/1000%60, ms%1000)
}

// SoundMetadata is the ffmetadata file of the tags and the chapters of a job: the text goes into a file, never into
// the argument list (SDD-007). The FLAC muxer has no chapters, so for it they are Vorbis comments (CHAPTER001 and
// CHAPTER001NAME), the convention of the other players.
func SoundMetadata(tags SoundTags, chapters []SoundChapter, durationMS int64) string {
	return soundMetadata(tags, chapters, durationMS, false)
}

func soundMetadata(tags SoundTags, chapters []SoundChapter, durationMS int64, asComments bool) string {
	var b strings.Builder

	b.WriteString(";FFMETADATA1\n")

	for _, kv := range [][2]string{
		{"title", tags.Title},
		{"artist", tags.Artist},
		{"album", tags.Album},
		{"date", tags.Date},
		{"comment", tags.Comment},
	} {
		if kv[1] != "" {
			fmt.Fprintf(&b, "%s=%s\n", kv[0], escapeMeta(cutTag(kv[1])))
		}
	}

	if asComments {
		for i, c := range chapters {
			n := fmt.Sprintf("CHAPTER%03d", i+1)
			fmt.Fprintf(&b, "%s=%s\n%sNAME=%s\n", n, vorbisTime(c.StartMS), n, escapeMeta(cutTag(c.Title)))
		}

		return b.String()
	}

	for i, c := range chapters {
		end := durationMS
		if i+1 < len(chapters) {
			end = chapters[i+1].StartMS
		}

		fmt.Fprintf(&b, "[CHAPTER]\nTIMEBASE=1/1000\nSTART=%d\nEND=%d\ntitle=%s\n", c.StartMS, max(end, c.StartMS+1),
			escapeMeta(cutTag(c.Title)))
	}

	return b.String()
}

func (j *SoundJob) codec() (codec, container string, opts []ffargs.Opt) {
	switch j.Format {
	case SoundWAV:
		return map[int]string{16: "pcm_s16le", 24: "pcm_s24le", 32: "pcm_f32le"}[j.BitDepth], "wav", nil
	case SoundFLAC:
		fmtName := "s16"
		if j.BitDepth == 24 {
			fmtName = "s32"
		}

		return "flac", "flac", []ffargs.Opt{ffargs.Int("-compression_level", 8), ffargs.Enum("-sample_fmt", fmtName)}
	case SoundMP3:
		if j.VBRQuality != nil {
			return "libmp3lame", "mp3", []ffargs.Opt{ffargs.Int("-q:a", *j.VBRQuality)}
		}

		return "libmp3lame", "mp3", []ffargs.Opt{ffargs.Bitrate("-b:a", strconv.Itoa(j.BitrateKbps)+"k")}
	case SoundAAC:
		return "aac", "mp4", []ffargs.Opt{
			ffargs.Bitrate("-b:a", strconv.Itoa(j.BitrateKbps)+"k"), ffargs.Enum("-movflags", "+faststart"),
		}
	case SoundOpus:
		return "libopus", "ogg", []ffargs.Opt{ffargs.Bitrate("-b:a", strconv.Itoa(j.BitrateKbps)+"k")}
	}

	return "", "", nil
}

// Validate checks the options of a job against the limits of SDD-026 section 7.
func (j *SoundJob) Validate() error {
	switch j.Format {
	case SoundWAV:
		if j.BitDepth != 16 && j.BitDepth != 24 && j.BitDepth != 32 {
			return fmt.Errorf("a WAV is 16, 24 or 32 bit, not %d", j.BitDepth)
		}
	case SoundFLAC:
		if j.BitDepth != 16 && j.BitDepth != 24 {
			return fmt.Errorf("a FLAC is 16 or 24 bit, not %d", j.BitDepth)
		}
	case SoundMP3, SoundAAC, SoundOpus:
		if j.VBRQuality != nil && j.Format != SoundMP3 {
			return errors.New("a variable quality is for an MP3")
		}

		if j.VBRQuality != nil && (*j.VBRQuality < 0 || *j.VBRQuality > 9) {
			return fmt.Errorf("the variable quality %d is not 0 to 9", *j.VBRQuality)
		}

		if j.VBRQuality == nil && (j.BitrateKbps < MinBitrateKbps || j.BitrateKbps > MaxBitrateKbps) {
			return fmt.Errorf("the bit rate %d is not %d to %d kbps", j.BitrateKbps, MinBitrateKbps, MaxBitrateKbps)
		}
	default:
		return fmt.Errorf("%q is not a sound format", j.Format)
	}

	if j.Rate != 44100 && j.Rate != 48000 {
		return fmt.Errorf("the rate %d is not 44100 or 48000", j.Rate)
	}

	return nil
}

// EncodeSound encodes the render with the separate FFmpeg process, writes the tags and the chapters, reads the
// file back with ffprobe and checks it (SDD-026 section 7). The encoders are bit exact, so the same input and
// options give the same bytes.
func EncodeSound(ctx context.Context, j SoundJob) (SoundVerified, error) {
	if err := j.Validate(); err != nil {
		return SoundVerified{}, exportErr(ReasonAudio, "The sound export options are not valid.", err, "")
	}

	metaPath, err := j.Dir.Path(j.JobID + ".sound.ffmeta")
	if err != nil {
		return SoundVerified{}, exportErr(ReasonEncoder, "The metadata file could not be placed.", err, "")
	}

	if err := os.WriteFile(
		metaPath,
		[]byte(soundMetadata(j.Tags, j.Chapters, j.DurationMS, j.Format == SoundFLAC)),
		0o600,
	); err != nil {
		return SoundVerified{}, exportErr(ReasonEncoder, "The metadata file could not be written.", err, "")
	}

	codec, container, extra := j.codec()
	opts := []ffargs.Opt{ffargs.Enum("-c:a", codec), ffargs.Int("-ac", 2)}

	if j.Format != SoundOpus { // the Opus encoder always runs at 48 kHz
		opts = append(opts, ffargs.Int("-ar", j.Rate))
	}

	opts = append(append(opts, extra...), ffargs.Bitexact()...)

	argv, err := ffargs.Cmd{
		Progress: true,
		Inputs:   []ffargs.Input{ffargs.FileInput(j.Input), ffargs.MetadataInput(metaPath)},
		Outputs: []ffargs.Output{{
			Format: container, Path: j.Out, Maps: []string{"0:a:0"}, NoVideo: true, Chapters: 1, Tags: true, Opts: opts,
		}},
	}.Argv(j.Runner.Policy(j.Dir))
	if err != nil {
		return SoundVerified{}, exportErr(ReasonAudio, "The audio encoder command was refused.", err, "")
	}

	res, err := j.Runner.RunFFmpeg(ctx, ffmpeg.Request{
		Dir: j.Dir, Argv: argv, Deadline: j.Deadline, DeadlineCeiling: ffmpeg.ExportDeadlineCeiling,
		OutputPath: j.Out, MaxOutputBytes: j.MaxBytes,
	})
	if err != nil {
		return SoundVerified{}, wrapRun(err, ReasonAudio, "The audio encoder failed.", res.Stderr)
	}

	return verifySound(ctx, &j, codec)
}

type soundProbe struct {
	Streams []probedAudioStream `json:"streams"`
	Format  struct {
		Duration string `json:"duration"`
		Size     string `json:"size"`
	} `json:"format"`
}

// lossyDurationSlackMS is how far the length of a lossy file may be from the render: the encoders add a delay and
// pad the last frame.
const (
	lossyDurationSlackMS = 80
	exactDurationSlackMS = 20
)

func verifySound(ctx context.Context, j *SoundJob, codec string) (SoundVerified, error) {
	pol := j.Runner.Policy(j.Dir)

	argv, err := ffargs.ProbeJSON(pol, j.Out)
	if err != nil {
		return SoundVerified{}, exportErr(ReasonRender, "The verification command was refused.", err, "")
	}

	raw, res, err := j.Runner.RunFFprobe(ctx, j.Dir, argv, verifyTimeout)
	if err != nil {
		return SoundVerified{}, wrapRun(err, ReasonRender, "The exported file could not be read back.", res.Stderr)
	}

	var pf soundProbe
	if err := json.Unmarshal(raw, &pf); err != nil {
		return SoundVerified{}, verifyError([]Check{{Name: "readable", Expected: "ffprobe JSON", Got: err.Error()}})
	}

	var failed []Check

	want := codec
	if j.Format == SoundOpus {
		want = "opus"
	}

	if j.Format == SoundMP3 {
		want = "mp3"
	}

	out := SoundVerified{Codec: want}

	var media []probedAudioStream

	for _, x := range pf.Streams {
		if x.CodecType != "data" { // the MP4 muxer writes the chapters as a data track too
			media = append(media, x)
		}
	}

	if len(media) != 1 || media[0].CodecType != "audio" || media[0].CodecName != want {
		failed = append(failed, Check{"audio_stream", "one " + want + " stream", fmt.Sprintf("%d streams", len(media))})
	} else {
		a := media[0]
		out.SampleRate, _ = strconv.Atoi(a.SampleRate)

		wantRate := j.Rate
		if j.Format == SoundOpus {
			wantRate = audio.SampleRate
		}

		if out.SampleRate != wantRate || a.Channels != 2 {
			failed = append(failed, Check{
				"audio_format", fmt.Sprintf("%d Hz, 2 channels", wantRate),
				fmt.Sprintf("%s Hz, %d channels", a.SampleRate, a.Channels),
			})
		}
	}

	slack := float64(exactDurationSlackMS)
	if j.Format.Lossy() {
		slack = lossyDurationSlackMS
	}

	if d, err := strconv.ParseFloat(
		pf.Format.Duration,
		64,
	); err != nil ||
		math.Abs(d*1000-float64(j.DurationMS)) > slack {
		failed = append(failed, Check{"audio_duration", fmt.Sprintf("%d ms", j.DurationMS), pf.Format.Duration + " s"})
	} else {
		out.DurationMS = int64(math.Round(d * 1000))
	}

	if fi, err := os.Stat(j.Out); err == nil {
		out.Bytes = fi.Size()
	}

	if len(j.Chapters) > 0 && j.Format != SoundWAV && j.Format != SoundFLAC {
		n, err := probeChapterCount(ctx, j, pol)
		if err != nil {
			return SoundVerified{}, err
		}

		out.Chapters = n

		if n != len(j.Chapters) {
			failed = append(
				failed,
				Check{"chapters", fmt.Sprintf("%d chapters", len(j.Chapters)), fmt.Sprintf("%d chapters", n)},
			)
		}
	}

	if len(failed) > 0 {
		return SoundVerified{}, verifyError(failed)
	}

	return out, nil
}

func probeChapterCount(ctx context.Context, j *SoundJob, pol ffargs.Policy) (int, error) {
	argv, err := ffargs.ProbeChapters(pol, j.Out)
	if err != nil {
		return 0, exportErr(ReasonRender, "The verification command was refused.", err, "")
	}

	raw, res, err := j.Runner.RunFFprobe(ctx, j.Dir, argv, verifyTimeout)
	if err != nil {
		return 0, wrapRun(err, ReasonRender, "The exported file could not be read back.", res.Stderr)
	}

	var pc probedChapters
	if err := json.Unmarshal(raw, &pc); err != nil {
		return 0, verifyError([]Check{{Name: "chapters", Expected: "ffprobe JSON", Got: err.Error()}})
	}

	return len(pc.Chapters), nil
}
