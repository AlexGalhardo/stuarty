package export

import (
	"bytes"
	"context"
	"encoding/binary"
	"math"
	"math/rand/v2"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"testing"

	coreaudio "github.com/AlexGalhardo/stuarty/core/audio"
	"github.com/AlexGalhardo/stuarty/engine/audio"
)

type voiceSource map[string][2][]float32

func (m voiceSource) Frames(h string) (int64, bool) {
	s, ok := m[h]

	return int64(len(s[0])), ok
}

func (m voiceSource) ReadAt(h string, at int64, l, r []float32) error {
	s := m[h]

	for i := range l {
		p := at + int64(i)
		if p < 0 || p >= int64(len(s[0])) {
			l[i], r[i] = 0, 0

			continue
		}

		l[i], r[i] = s[0][p], s[1][p]
	}

	return nil
}

// voice is bursts of low-passed noise with pauses and a loud click every two seconds: a signal with a crest
// factor and a loudness range like a voice, from a seeded generator.
func voice(seconds int) [2][]float32 {
	rng := rand.New(rand.NewPCG(3, 5))
	n := seconds * audio.SampleRate
	l := make([]float32, n)

	var lp, peak float64

	for i := range n {
		sec := float64(i) / audio.SampleRate

		env := 0.0
		if math.Mod(sec, 1.6) < 1.1 {
			env = 0.5 + 0.5*math.Sin(2*math.Pi*3.5*sec)
		}

		lp += 0.25 * ((rng.Float64()*2 - 1) - lp)
		l[i] = float32(lp * env)
		peak = math.Max(peak, math.Abs(float64(l[i])))
	}

	g := 0.06 / peak
	for i := range l {
		l[i] *= float32(g)
	}

	for at := audio.SampleRate; at+8 < n; at += 2 * audio.SampleRate {
		for k := range 6 {
			l[at+k] = float32(0.7 * math.Sin(math.Pi*float64(k)/5))
		}
	}

	return [2][]float32{l, append([]float32(nil), l...)}
}

// decodeMeasure decodes a file with the FFmpeg of the tests and measures it as a listener would.
func decodeMeasure(t *testing.T, path string) audio.MixLoudness {
	t.Helper()

	bin := filepath.Join(os.Getenv(envTestFFmpegDir), exe("ffmpeg"))

	out, err := exec.Command(bin, "-v", "error", "-i", path, "-f", "f32le", "-ar", "48000", "-ac", "2", "-").Output()
	if err != nil {
		t.Fatalf("decode %s: %v", path, err)
	}

	m := audio.NewMeter()
	samples := make([]float32, len(out)/4)

	for i := range samples {
		samples[i] = math.Float32frombits(binary.LittleEndian.Uint32(out[i*4:]))
	}

	m.Write(samples)

	return audio.MixLoudness{Measurement: m.Result(), LRA: m.LRA()}
}

func TestSoundExportEveryFormat(t *testing.T) {
	setup(t)

	sig := voice(12)
	frames := len(sig[0])
	doc := coreaudio.New("aud_test000001", "Pilot: Episode 1", coreaudio.Rate48k)
	doc.Assets = map[string]coreaudio.AssetRef{"sha256:v": {Name: "v.wav", Samples: int64(frames), Channels: 2}}
	doc.Tracks = []coreaudio.Track{{
		ID: "atk_a000000001", Name: "V", Kind: coreaudio.TrackVoice, Clips: []coreaudio.Clip{{
			ID: "acl_c000000001", Asset: "sha256:v", Length: int64(frames), Speed: coreaudio.NormalSpeed,
		}},
	}}
	doc.Markers = []coreaudio.Marker{
		{ID: "amk_m000000001", At: 0, Name: "Intro = start; #1", Chapter: true},
		{ID: "amk_m000000002", At: 5 * audio.SampleRate, Name: "Second\nchapter", Chapter: true},
		{ID: "amk_m000000003", At: 8 * audio.SampleRate, Name: "just a marker"},
	}

	var raw bytes.Buffer

	n, err := audio.RenderMix(context.Background(), doc, voiceSource{"sha256:v": sig}, &raw)
	if err != nil || n != int64(frames) {
		t.Fatalf("render: %d %v", n, err)
	}

	target := -16.0
	chapters := []SoundChapter{{0, "Intro = start; #1"}, {5000, "Second\nchapter"}}

	cases := []struct {
		format SoundFormat
		depth  int
		kbps   int
		codec  string
	}{
		{SoundWAV, 16, 0, "pcm_s16le"},
		{SoundWAV, 24, 0, "pcm_s24le"},
		{SoundWAV, 32, 0, "pcm_f32le"},
		{SoundFLAC, 16, 0, "flac"},
		{SoundFLAC, 24, 0, "flac"},
		{SoundMP3, 0, 192, "mp3"},
		{SoundAAC, 0, 192, "aac"},
		{SoundOpus, 0, 96, "opus"},
	}

	for _, c := range cases {
		t.Run(string(c.format)+"-"+strconv.Itoa(c.depth), func(t *testing.T) {
			ceiling := -1.0
			if c.format.Lossy() {
				ceiling = -1.0 - LossyHeadroomDB
			}

			dir, err := shared.runner.NewJobRunDir("job_sound" + string(c.format) + strconv.Itoa(c.depth))
			if err != nil {
				t.Fatal(err)
			}

			defer func() { _ = dir.Remove() }()

			in, _ := dir.Path("master.wav")

			var wav bytes.Buffer

			head, _ := audio.FloatWAVHeader(n)
			wav.Write(head)

			bits := 0
			if c.format == SoundFLAC || c.format == SoundWAV {
				bits = c.depth
			}

			if bits == 32 {
				bits = 0
			}

			res, err := audio.Finish(bytes.NewReader(raw.Bytes()), n, &wav, audio.FinishOptions{
				TargetLUFS: &target, CeilingDBTP: ceiling, DitherBits: min(bits, 16), Seed: 1,
			})
			if err != nil {
				t.Fatal(err)
			}

			if err := os.WriteFile(in, wav.Bytes(), 0o600); err != nil {
				t.Fatal(err)
			}

			out, _ := dir.Path("out" + c.format.Ext())

			v, err := EncodeSound(context.Background(), SoundJob{
				Runner:      shared.runner,
				Dir:         dir,
				Input:       in,
				Out:         out,
				Format:      c.format,
				Rate:        48000,
				BitDepth:    c.depth,
				BitrateKbps: c.kbps,
				Tags:        SoundTags{Title: "Pilot", Artist: "A; B = C", Comment: "line\none"},
				Chapters:    chapters,
				DurationMS:  int64(frames) * 1000 / audio.SampleRate,
				JobID:       "job_sound",
				MaxBytes:    1 << 30,
				Deadline:    5 * 60 * 1e9,
			})
			if err != nil {
				t.Fatalf("%v %#v (%+v)", err, err, res)
			}

			if v.Codec != c.codec || v.SampleRate != 48000 || v.Bytes == 0 {
				t.Fatalf("verified %+v", v)
			}

			if c.format != SoundWAV && c.format != SoundFLAC && v.Chapters != 2 {
				t.Fatalf("chapters %d", v.Chapters)
			}

			got := decodeMeasure(t, out)

			if got.IntegratedLUFS == nil || math.Abs(*got.IntegratedLUFS-target) > 0.5 {
				t.Fatalf("the file is at %v LUFS, want %v within 0.5", deref(got.IntegratedLUFS), target)
			}

			if got.TruePeakDBTP == nil || *got.TruePeakDBTP > -1.0 {
				t.Fatalf("the file peaks at %v dBTP, want at most -1.0", deref(got.TruePeakDBTP))
			}

			t.Logf("%s %d: %.2f LUFS, %.2f dBTP, %d bytes, %d passes", c.format, c.depth, *got.IntegratedLUFS,
				*got.TruePeakDBTP, v.Bytes, res.Passes)
		})
	}
}

func deref(p *float64) float64 {
	if p == nil {
		return math.NaN()
	}

	return *p
}

func TestSoundJobOptionsAreChecked(t *testing.T) {
	vbr := 12

	for name, j := range map[string]SoundJob{
		"a 20 bit WAV":              {Format: SoundWAV, BitDepth: 20, Rate: 48000},
		"a 32 bit FLAC":             {Format: SoundFLAC, BitDepth: 32, Rate: 48000},
		"an MP3 of 8 kbps":          {Format: SoundMP3, BitrateKbps: 8, Rate: 48000},
		"an Opus of 1000 kbps":      {Format: SoundOpus, BitrateKbps: 1000, Rate: 48000},
		"an AAC with a vbr quality": {Format: SoundAAC, BitrateKbps: 128, VBRQuality: &vbr, Rate: 48000},
		"an MP3 with quality 12":    {Format: SoundMP3, VBRQuality: &vbr, Rate: 48000},
		"a rate of 22050":           {Format: SoundMP3, BitrateKbps: 128, Rate: 22050},
		"a format that is not one":  {Format: "ogg", Rate: 48000},
	} {
		if err := j.Validate(); err == nil {
			t.Errorf("%s was accepted", name)
		}
	}

	ok := SoundJob{Format: SoundMP3, BitrateKbps: 192, Rate: 44100}
	if err := ok.Validate(); err != nil {
		t.Errorf("a good job was refused: %v", err)
	}
}

func TestSoundMetadataEscapesAndNumbersChapters(t *testing.T) {
	got := SoundMetadata(
		SoundTags{Title: "a=b;c#d\\e", Comment: "one\ntwo"},
		[]SoundChapter{{0, "Intro"}, {5000, "Next"}}, 9000,
	)

	for _, want := range []string{
		";FFMETADATA1\n", "title=a\\=b\\;c\\#d\\\\e\n", "comment=one\\\ntwo\n",
		"[CHAPTER]\nTIMEBASE=1/1000\nSTART=0\nEND=5000\ntitle=Intro\n",
		"[CHAPTER]\nTIMEBASE=1/1000\nSTART=5000\nEND=9000\ntitle=Next\n",
	} {
		if !strings.Contains(got, want) {
			t.Errorf("missing %q in:\n%s", want, got)
		}
	}

	if strings.Contains(got, "artist") {
		t.Error("an empty tag was written")
	}

	long := SoundMetadata(SoundTags{Title: strings.Repeat("é", 600)}, nil, 1)
	if len(long) > 600 {
		t.Errorf("a title of %d bytes was written whole", len(long))
	}
}

// logicalLines reads an ffmetadata file as FFmpeg does: a line break after an odd run of backslashes continues the
// value of the line.
func logicalLines(text string) []string {
	var (
		lines []string
		cur   strings.Builder
	)

	for line := range strings.SplitSeq(strings.TrimSuffix(text, "\n"), "\n") {
		trailing := len(line) - len(strings.TrimRight(line, "\\"))
		cur.WriteString(line)

		if trailing%2 == 1 {
			cur.WriteString("\n")

			continue
		}

		lines = append(lines, cur.String())
		cur.Reset()
	}

	return lines
}

// TestSecurity_T188_SoundTagsCannotInjectMetadataSections: a title or a comment that carries a line break and the
// head of a section stays inside its own tag: the file has the sections and the tags that the job wrote, no more.
func TestSecurity_T188_SoundTagsCannotInjectMetadataSections(t *testing.T) {
	hostile := "x\n[CHAPTER]\nSTART=0\nEND=1\ntitle=forged\nartist=forged"
	chapters := []SoundChapter{{0, "Intro"}, {5000, hostile}}

	for _, comments := range []bool{false, true} {
		got := soundMetadata(SoundTags{Title: hostile, Comment: hostile}, chapters, 9000, comments)

		var sections, artists int

		for _, line := range logicalLines(got) {
			switch {
			case line == "[CHAPTER]":
				sections++
			case strings.HasPrefix(line, "artist="):
				artists++
			}
		}

		want := 2
		if comments {
			want = 0
		}

		if sections != want || artists != 0 {
			t.Errorf("comments=%v: %d sections, %d artists, want %d and 0:\n%s", comments, sections, artists, want, got)
		}
	}
}

func TestSoundFormats(t *testing.T) {
	want := map[SoundFormat]string{
		SoundWAV:  ".wav",
		SoundFLAC: ".flac",
		SoundMP3:  ".mp3",
		SoundAAC:  ".m4a",
		SoundOpus: ".opus",
	}
	for _, f := range SoundFormats {
		if f.Ext() != want[f] {
			t.Errorf("%s has extension %q", f, f.Ext())
		}
	}

	if SoundWAV.Lossy() || SoundFLAC.Lossy() || !SoundMP3.Lossy() || !SoundAAC.Lossy() || !SoundOpus.Lossy() {
		t.Error("the lossy formats are wrong")
	}
}

func TestSoundExportIsByteIdentical(t *testing.T) {
	setup(t)

	sig := voice(3)
	frames := int64(len(sig[0]))
	doc := coreaudio.New("aud_test000001", "x", coreaudio.Rate48k)
	doc.Assets = map[string]coreaudio.AssetRef{"sha256:v": {Name: "v.wav", Samples: frames, Channels: 2}}
	doc.Tracks = []coreaudio.Track{{
		ID: "atk_a000000001", Name: "V", Kind: coreaudio.TrackVoice, Clips: []coreaudio.Clip{{
			ID: "acl_c000000001", Asset: "sha256:v", Length: frames, Speed: coreaudio.NormalSpeed,
		}},
	}}

	for _, f := range SoundFormats {
		var files [2][]byte

		for run := range 2 {
			var raw, wav bytes.Buffer

			if _, err := audio.RenderMix(context.Background(), doc, voiceSource{"sha256:v": sig}, &raw); err != nil {
				t.Fatal(err)
			}

			head, _ := audio.FloatWAVHeader(frames)
			wav.Write(head)

			target := -16.0
			if _, err := audio.Finish(bytes.NewReader(raw.Bytes()), frames, &wav, audio.FinishOptions{
				TargetLUFS: &target, CeilingDBTP: -1.5, Seed: 9,
			}); err != nil {
				t.Fatal(err)
			}

			dir, err := shared.runner.NewJobRunDir("job_soundrep" + string(f) + strconv.Itoa(run))
			if err != nil {
				t.Fatal(err)
			}

			in, _ := dir.Path("master.wav")
			out, _ := dir.Path("out" + f.Ext())

			if err := os.WriteFile(in, wav.Bytes(), 0o600); err != nil {
				t.Fatal(err)
			}

			if _, err := EncodeSound(context.Background(), SoundJob{
				Runner: shared.runner, Dir: dir, Input: in, Out: out, Format: f, Rate: 48000, BitDepth: 16,
				BitrateKbps: 128, Tags: SoundTags{Title: "same"}, Chapters: []SoundChapter{{0, "One"}},
				DurationMS: 3000, JobID: "job_soundrep", MaxBytes: 1 << 30, Deadline: 5 * 60 * 1e9,
			}); err != nil {
				t.Fatalf("%s: %v", f, err)
			}

			if files[run], err = os.ReadFile(out); err != nil {
				t.Fatal(err)
			}

			_ = dir.Remove()
		}

		if !bytes.Equal(files[0], files[1]) {
			t.Errorf("%s: two exports of the same sound differ", f)
		}
	}
}
