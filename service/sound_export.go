package service

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path"
	"path/filepath"
	"regexp"
	"slices"
	"time"

	coreaudio "github.com/AlexGalhardo/stuarty/core/audio"
	"github.com/AlexGalhardo/stuarty/core/command"
	"github.com/AlexGalhardo/stuarty/engine/audio"
	"github.com/AlexGalhardo/stuarty/engine/export"
)

const (
	defaultSoundBuckets = 800
	defaultSoundColumns = 400
	defaultSoundBins    = 128
	seriesBands         = 64
	responsePoints      = 128
)

// SoundExport renders the current revision of a sound to a file in the workspace (SDD-026 section 7): the mix, the
// loudness stage, then the encoder of the format, and the check of the file.
func (s *svc) SoundExport(ctx context.Context, req SoundExportRequest) (*SoundExportResult, error) {
	c, err := s.soundAuthorize(ctx, "SoundExport")
	if err != nil {
		return nil, err
	}

	job, verr := s.soundJob(&req)
	if verr != nil {
		return nil, verr
	}

	row, doc, lerr := s.loadSound(ctx, s.store.Sounds(), c, req.SoundID)
	if lerr != nil {
		return nil, lerr
	}

	if s.workspace == "" {
		return nil, internalError()
	}

	if rerr := s.needSoundRunner(); rerr != nil {
		return nil, rerr
	}

	if derr := s.checkDisk(); derr != nil {
		return nil, forCaller(c, derr)
	}

	if coreaudio.Duration(doc) == 0 {
		return nil, newError(command.CodeInvalidState, "the sound has no clip, so there is nothing to export.").
			withHint("add a clip with sound:edit or import a file")
	}

	if audio.RenderFrames(doc) > s.maxRenderFrames() {
		return nil, newError("E_LIMIT_EXCEEDED", "the sound is longer than the %d seconds an export takes.",
			s.maxRenderFrames()/audio.SampleRate).withDetail("limit", "sound_seconds")
	}

	src, serr := s.soundSources(ctx, c, doc)
	if serr != nil {
		return nil, serr
	}

	defer src.Close()

	lock := s.soundRenders.of(row.ID)

	lock.Lock()
	defer lock.Unlock()

	res, xerr := s.exportSound(ctx, c, &row, doc, src, job, req.ToLibrary)
	if xerr != nil {
		return nil, xerr
	}

	return res, nil
}

// soundJob checks the options of an export and makes the job they describe, without the files.
func (s *svc) soundJob(req *SoundExportRequest) (*export.SoundJob, error) {
	format := export.SoundFormat(req.Format)
	if req.Format == "" {
		format = export.SoundWAV
	}

	if !slices.Contains(export.SoundFormats, format) {
		return nil, newError(command.CodeValidation, "the format %q is not wav, flac, mp3, aac or opus.", req.Format).
			withPath("format").withHint("use wav, flac, mp3, aac or opus")
	}

	j := &export.SoundJob{
		Format:      format,
		BitDepth:    req.BitDepth,
		BitrateKbps: req.BitrateKbps,
		VBRQuality:  req.VBRQuality,
		Tags: export.SoundTags{
			Title:   req.Title,
			Artist:  req.Artist,
			Album:   req.Album,
			Date:    req.Date,
			Comment: req.Comment,
		},
		Rate: coreaudio.Rate48k,
	}

	switch format {
	case export.SoundWAV, export.SoundFLAC:
		if j.BitDepth == 0 {
			j.BitDepth = 24
		}
	case export.SoundMP3, export.SoundAAC, export.SoundOpus:
		if j.BitrateKbps == 0 && j.VBRQuality == nil {
			j.BitrateKbps = map[export.SoundFormat]int{export.SoundMP3: 192, export.SoundAAC: 192, export.SoundOpus: 96}[format]
		}
	}

	if err := j.Validate(); err != nil {
		return nil, newError(command.CodeValidation, "%s.", err.Error()).withPath("format").
			withHint("a WAV is 16, 24 or 32 bit, a FLAC 16 or 24; a lossy file is 24 to 320 kbps")
	}

	return j, nil
}

var soundFileName = regexp.MustCompile(`^\d{1,18}-[0-9a-f]{12}\.(wav|flac|mp3|m4a|opus)$`)

func (s *svc) exportSound(
	ctx context.Context,
	c Caller,
	row *SoundRow,
	doc *coreaudio.Document,
	src audio.Source,
	job *export.SoundJob,
	toLibrary bool,
) (*SoundExportResult, error) {
	run, err := s.soundRunner.NewJobRunDir(s.newIDs("job"))
	if err != nil {
		return nil, internalError()
	}

	defer func() { _ = run.Remove() }()

	mixPath, _ := run.Path("mix.f32")
	masterPath, _ := run.Path("master.wav")

	mix, err := os.Create(mixPath)
	if err != nil {
		return nil, internalError()
	}

	frames, rerr := audio.RenderMix(ctx, doc, src, mix)
	if rerr != nil {
		_ = mix.Close()

		return nil, newError(command.CodeInvalidState, "the sound could not be rendered: %v.", rerr)
	}

	master, err := os.Create(masterPath)
	if err != nil {
		_ = mix.Close()

		return nil, internalError()
	}

	head, _ := audio.FloatWAVHeader(frames)
	_, _ = master.Write(head)

	ceiling := doc.Master.CeilingDB
	if job.Format.Lossy() {
		ceiling -= export.LossyHeadroomDB
	}

	dither := 0
	if (job.Format == export.SoundWAV || job.Format == export.SoundFLAC) && job.BitDepth == 16 {
		dither = 16
	}

	fin, ferr := audio.Finish(mix, frames, master, audio.FinishOptions{
		TargetLUFS: doc.Master.TargetLUFS, CeilingDBTP: ceiling, DitherBits: dither, Seed: seedOf(doc.ID),
	})

	_ = mix.Close()

	if cerr := master.Close(); ferr == nil {
		ferr = cerr
	}

	if ferr != nil {
		return nil, newError(command.CodeInvalidState, "the loudness of the sound could not be set: %v.", ferr)
	}

	_ = os.Remove(mixPath)

	outPath, _ := run.Path("out" + job.Format.Ext())

	var chapters []export.SoundChapter

	for _, m := range doc.Markers {
		if m.Chapter {
			chapters = append(
				chapters,
				export.SoundChapter{StartMS: m.At * 1000 / int64(doc.SampleRate), Title: m.Name},
			)
		}
	}

	durMS := frames * 1000 / audio.SampleRate
	j := *job
	j.Runner, j.Dir, j.Input, j.Out, j.Rate = s.soundRunner, run, masterPath, outPath, doc.SampleRate
	j.Chapters, j.DurationMS, j.JobID = chapters, durMS, s.newIDs("job")
	j.MaxBytes, j.Deadline = s.limits.MaxExportBytes, max(5*time.Minute, 4*time.Duration(durMS)*time.Millisecond)

	if j.Tags.Title == "" {
		j.Tags.Title = doc.Name
	}

	verified, xerr := export.EncodeSound(ctx, j)
	if xerr != nil {
		return nil, fromEngine(xerr)
	}

	return s.placeSoundExport(ctx, c, row, doc, &j, outPath, &fin, &verified, toLibrary)
}

func seedOf(id string) uint64 {
	sum := sha256.Sum256([]byte(id))

	var v uint64
	for _, b := range sum[:8] {
		v = v<<8 | uint64(b)
	}

	return v
}

// placeSoundExport moves the encoded file to its place under exports/sound and builds the result.
func (s *svc) placeSoundExport(
	ctx context.Context,
	c Caller,
	row *SoundRow,
	doc *coreaudio.Document,
	j *export.SoundJob,
	outPath string,
	fin *audio.FinishResult,
	verified *export.SoundVerified,
	toLibrary bool,
) (*SoundExportResult, error) {
	format := j.Format
	data, err := os.ReadFile(outPath)
	if err != nil {
		return nil, internalError()
	}

	sum := sha256.Sum256(data)
	digest := hex.EncodeToString(sum[:])
	name := fmt.Sprintf("%d-%s%s", row.Revision, digest[:12], format.Ext())

	dir := filepath.Join(s.workspace, "exports", "sound", row.ID)
	if err := os.MkdirAll(dir, 0o750); err != nil {
		return nil, internalError()
	}

	final := filepath.Join(dir, name)
	if err := os.WriteFile(final, data, 0o600); err != nil { //nolint:gosec // name built here
		return nil, internalError()
	}

	findings := coreaudio.Lint(doc, coreaudio.LintEnv{Measure: func(*coreaudio.Document) (coreaudio.Levels, bool) {
		return coreaudio.Levels{IntegratedLUFS: fin.Final.IntegratedLUFS, TruePeakDBTP: fin.Final.TruePeakDBTP}, true
	}})

	res := &SoundExportResult{
		UntrustedNotice: UntrustedNotice,
		SoundID:         row.ID,
		Revision:        row.Revision,
		Format:          string(format),
		File:            name,
		Path:            final,
		Bytes:           int64(len(data)),
		SHA256:          digest,
		DurationMS:      verified.DurationMS,
		Chapters:        len(j.Chapters),
		Measured:        fin.Measured,
		Final:           fin.Final,
		GainDB:          fin.GainDB,
		Passes:          fin.Passes,
		Verified:        *verified,
		Findings:        findings,
	}

	if c.OwnerUserID != "" {
		res.Path = path.Join("exports", "sound", row.ID, name)
	}

	res.Text = withNote(fmt.Sprintf("exported %s r%d as %s, %s, %d bytes, %.1f LUFS, %.1f dBTP", row.ID, row.Revision,
		format, coreaudio.Seconds(1000, verified.DurationMS), len(data), deref(res.Final.IntegratedLUFS),
		deref(res.Final.TruePeakDBTP)))

	if toLibrary {
		hash, lerr := s.keepSoundExport(ctx, c, data, soundFileLabel(doc.Name)+format.Ext())
		if lerr != nil {
			return nil, lerr
		}

		res.Asset = hash
	}

	return res, nil
}

func deref(p *float64) float64 {
	if p == nil {
		return 0
	}

	return *p
}

// SoundAnalyze measures the mix of a sound as it would be exported: the loudness, the true peak, and for the
// screen one point per 100 ms of the meters and the spectrum, and the response of an equaliser.
func (s *svc) SoundAnalyze(ctx context.Context, req SoundAnalyzeRequest) (*SoundAnalyzeResult, error) {
	c, err := s.soundAuthorize(ctx, "SoundAnalyze")
	if err != nil {
		return nil, err
	}

	row, doc, lerr := s.loadSound(ctx, s.store.Sounds(), c, req.SoundID)
	if lerr != nil {
		return nil, lerr
	}

	res := &SoundAnalyzeResult{
		UntrustedNotice: UntrustedNotice, SoundID: row.ID, Revision: row.Revision, DurationMS: durationMS(doc),
		Findings: coreaudio.Lint(doc, coreaudio.LintEnv{}),
	}

	if req.FxID != "" {
		if rerr := responseOf(doc, req.FxID, res); rerr != nil {
			return nil, rerr
		}
	}

	if coreaudio.Duration(doc) == 0 {
		res.Text = withNote("the sound has no clip")

		return res, nil
	}

	r, rerr := s.renderSound(ctx, c, row.ID, doc)
	if rerr != nil {
		return nil, rerr
	}

	res.Loudness = r.Result.Final
	res.Findings = coreaudio.Lint(doc, coreaudio.LintEnv{Measure: func(*coreaudio.Document) (coreaudio.Levels, bool) {
		return coreaudio.Levels{
			IntegratedLUFS: r.Result.Final.IntegratedLUFS,
			TruePeakDBTP:   r.Result.Final.TruePeakDBTP,
			MonoLossDB:     r.MonoDB,
		}, true
	}})

	if req.Series {
		series, serr := soundSeries(r, doc, req.From, req.Until)
		if serr != nil {
			return nil, serr
		}

		res.Series = series
	}

	res.Text = withNote(fmt.Sprintf(
		"%s r%d: %.1f LUFS integrated, %.1f dBTP true peak, range %.1f LU",
		row.ID,
		row.Revision,
		deref(r.Result.Final.IntegratedLUFS),
		deref(r.Result.Final.TruePeakDBTP),
		r.Result.Final.LRA,
	))

	return res, nil
}

// responseOf is the response of the equaliser an effect id names, in dB at 128 log-spaced frequencies.
func responseOf(doc *coreaudio.Document, fxID string, res *SoundAnalyzeResult) error {
	chain, i, _, ok := coreaudio.FindFx(doc, fxID)
	if !ok {
		return newError(command.CodeNotFound, "the effect %s does not exist.", fxID).withPath("fx_id")
	}

	fx := (*chain)[i]
	if fx.Kind != coreaudio.FxEQ {
		return newError(command.CodeTypeMismatch, "the effect %s is a %s, not an eq.", fxID, fx.Kind).withPath("fx_id")
	}

	res.Frequency = audio.LogFrequencies(responsePoints, audio.MinSpectrumHz, audio.MaxSpectrumHz)
	res.Response = audio.EQResponse(fx.FullParams(), res.Frequency)

	return nil
}

// soundSeries is a point per 100 ms of the final mix with the spectrum of that instant.
func soundSeries(r *soundRender, doc *coreaudio.Document, from, until int64) ([]SoundPoint, error) {
	f, err := os.Open(r.raw)
	if err != nil {
		return nil, internalError()
	}

	defer func() { _ = f.Close() }()

	read := audio.RawReader(f, r.Frames)

	m := audio.NewMeter()
	buf := make([]float32, 0, 2*audio.RenderBlock)
	l, rr := make([]float32, audio.RenderBlock), make([]float32, audio.RenderBlock)

	for at := int64(0); at < r.Frames; at += audio.RenderBlock {
		n := int(min(int64(audio.RenderBlock), r.Frames-at))
		if err := read(at, l[:n], rr[:n]); err != nil {
			return nil, internalError()
		}

		buf = buf[:0]
		for i := range n {
			buf = append(buf, l[i], rr[i])
		}

		m.Write(buf)
	}

	pts := m.Series()
	first, last := 0, len(pts)

	if from > 0 {
		first = min(int(audio.ToRenderFrames(doc.SampleRate, from)/(audio.SampleRate/10)), len(pts))
	}

	if until > 0 {
		last = min(int(audio.ToRenderFrames(doc.SampleRate, until)/(audio.SampleRate/10))+1, len(pts))
	}

	out := make([]SoundPoint, 0, max(last-first, 0))

	for i := first; i < last; i++ {
		spec, serr := audio.Spectrum(read, int64(i)*(audio.SampleRate/10)+audio.SampleRate/20, seriesBands)
		if serr != nil {
			return nil, internalError()
		}

		out = append(out, SoundPoint{LevelPoint: pts[i], Spectrum: spec})
	}

	return out, nil
}

// SoundWaveform gives the peaks of the mix, or of the part of a file that a clip plays, over a range.
func (s *svc) SoundWaveform(ctx context.Context, req SoundWaveformRequest) (*SoundWaveformResult, error) {
	c, err := s.soundAuthorize(ctx, "SoundWaveform")
	if err != nil {
		return nil, err
	}

	row, doc, lerr := s.loadSound(ctx, s.store.Sounds(), c, req.SoundID)
	if lerr != nil {
		return nil, lerr
	}

	buckets := req.Buckets
	if buckets == 0 {
		buckets = defaultSoundBuckets
	}

	if buckets < 1 || buckets > audio.MaxBuckets {
		return nil, newError(command.CodeValidation, "buckets is %d; it must be 1 to %d.", buckets, audio.MaxBuckets).
			withPath("buckets")
	}

	res := &SoundWaveformResult{UntrustedNotice: UntrustedNotice, SoundID: row.ID, Revision: row.Revision}

	if req.ClipID != "" {
		return s.clipWaveform(ctx, c, doc, &req, buckets, res)
	}

	total := coreaudio.Duration(doc)
	if total == 0 {
		res.PeakBuckets = audio.PeakBuckets{Min: make([]int8, buckets), Max: make([]int8, buckets)}

		return res, nil
	}

	from, until, rerr := soundRange(doc, req.From, req.Until, total)
	if rerr != nil {
		return nil, rerr
	}

	r, err := s.renderSound(ctx, c, row.ID, doc)
	if err != nil {
		return nil, err
	}

	f, oerr := os.Open(r.raw)
	if oerr != nil {
		return nil, internalError()
	}

	defer func() { _ = f.Close() }()

	peaks, perr := audio.Peaks(audio.RawReader(f, r.Frames), from, until, buckets)
	if perr != nil {
		return nil, newError(command.CodeValidation, "the range is empty.").withPath("until")
	}

	res.From, res.Until, res.PeakBuckets = audio.FromRenderFrames(
		doc.SampleRate,
		from,
	), audio.FromRenderFrames(
		doc.SampleRate,
		until,
	), peaks

	return res, nil
}

// clipWaveform is the peaks of the part of its file that a clip plays: what the timeline draws inside the clip.
func (s *svc) clipWaveform(
	ctx context.Context, c Caller, doc *coreaudio.Document, req *SoundWaveformRequest, buckets int,
	res *SoundWaveformResult,
) (*SoundWaveformResult, error) {
	clip, _, ok := coreaudio.FindClip(doc, req.ClipID)
	if !ok {
		return nil, newError(command.CodeNotFound, "the clip %s does not exist.", req.ClipID).withPath("clip_id")
	}

	if _, _, allowed := s.imageAssetAccess(ctx, c)(clip.Asset); !allowed {
		return nil, newError(command.CodeNotFound, "the file of the clip is not available to you.").withPath("clip_id")
	}

	row, err := s.store.Assets().Get(ctx, clip.Asset)
	if err != nil {
		return nil, newError(command.CodeNotFound, "the file of the clip is not available.").withPath("clip_id")
	}

	p, found := s.soundWAVPath(&row)
	if !found {
		return nil, newError(command.CodeInvalidState, "the sound of the file is not prepared.").withPath("clip_id")
	}

	f, oerr := audio.OpenWAVFile(p)
	if oerr != nil {
		return nil, internalError()
	}

	defer func() { _ = f.Close() }()

	rate := doc.SampleRate
	from := audio.ToRenderFrames(rate, clip.SourceIn)
	to := min(from+audio.ToRenderFrames(rate, clip.SourceSpan()), f.Frames())

	if to <= from {
		return nil, newError(command.CodeInvalidState, "the clip is outside its file.").withPath("clip_id")
	}

	peaks, perr := audio.Peaks(f.Reader(), from, to, buckets)
	if perr != nil {
		return nil, internalError()
	}

	if clip.Reverse {
		slices.Reverse(peaks.Min)
		slices.Reverse(peaks.Max)
		peaks.Min, peaks.Max = negate(peaks.Max), negate(peaks.Min)
	}

	res.From, res.Until, res.PeakBuckets = clip.Start, clip.End(), peaks

	return res, nil
}

func negate(v []int8) []int8 {
	out := make([]int8, len(v))
	for i, x := range v {
		out[i] = -x
	}

	return out
}

// SoundSpectrogram gives the spectrogram of the mix over a range.
func (s *svc) SoundSpectrogram(ctx context.Context, req SoundSpectrogramRequest) (*SoundSpectrogramResult, error) {
	c, err := s.soundAuthorize(ctx, "SoundSpectrogram")
	if err != nil {
		return nil, err
	}

	row, doc, lerr := s.loadSound(ctx, s.store.Sounds(), c, req.SoundID)
	if lerr != nil {
		return nil, lerr
	}

	columns, bins := req.Columns, req.Bins
	if columns == 0 {
		columns = defaultSoundColumns
	}

	if bins == 0 {
		bins = defaultSoundBins
	}

	if columns < 1 || columns > audio.MaxColumns || bins < 1 || bins > audio.MaxBins {
		return nil, newError(
			command.CodeValidation,
			"columns is 1 to %d and bins 1 to %d.",
			audio.MaxColumns,
			audio.MaxBins,
		).
			withPath("columns")
	}

	total := coreaudio.Duration(doc)
	res := &SoundSpectrogramResult{
		UntrustedNotice: UntrustedNotice, SoundID: row.ID, Revision: row.Revision, Columns: columns, Bins: bins,
	}

	if total == 0 {
		res.Data = make([][]byte, columns)
		for i := range res.Data {
			res.Data[i] = make([]byte, bins)
		}

		return res, nil
	}

	from, until, rerr := soundRange(doc, req.From, req.Until, total)
	if rerr != nil {
		return nil, rerr
	}

	r, err := s.renderSound(ctx, c, row.ID, doc)
	if err != nil {
		return nil, err
	}

	f, oerr := os.Open(r.raw)
	if oerr != nil {
		return nil, internalError()
	}

	defer func() { _ = f.Close() }()

	data, serr := audio.Spectrogram(audio.RawReader(f, r.Frames), from, until, columns, bins)
	if serr != nil {
		return nil, newError(command.CodeValidation, "the range is empty.").withPath("until")
	}

	res.From, res.Until = audio.FromRenderFrames(doc.SampleRate, from), audio.FromRenderFrames(doc.SampleRate, until)
	res.Data = make([][]byte, len(data))

	copy(res.Data, data)

	return res, nil
}

// SoundPreview resolves the rendered mix of the current revision as a 16-bit WAV for the browser to play: the mix
// with the loudness target applied, the sound that an export of the same revision has.
func (s *svc) SoundPreview(ctx context.Context, req SoundPreviewRequest) (*File, error) {
	c, err := s.soundAuthorize(ctx, "SoundPreview")
	if err != nil {
		return nil, err
	}

	row, doc, lerr := s.loadSound(ctx, s.store.Sounds(), c, req.SoundID)
	if lerr != nil {
		return nil, lerr
	}

	if req.Revision != 0 && req.Revision != row.Revision {
		return nil, newError(
			command.CodeRevisionConflict,
			"the sound is at revision %d, not %d.",
			row.Revision,
			req.Revision,
		).
			withDetail("current_revision", row.Revision)
	}

	// An edit that commits between the render and the stat drops the renders of the document (dropSoundRenders):
	// the render is made again once, for the revision that was asked for, before it is called a failure.
	var (
		r    *soundRender
		info os.FileInfo
	)

	for attempt := range 2 {
		var rerr error

		if r, rerr = s.renderSound(ctx, c, row.ID, doc); rerr != nil {
			return nil, rerr
		}

		var serr error

		if info, serr = os.Stat(r.preview); serr == nil {
			break
		} else if attempt == 1 || !errors.Is(serr, fs.ErrNotExist) {
			return nil, internalError()
		}
	}

	rel, _ := filepath.Rel(s.workspace, r.preview)

	return &File{
		Path: filepath.ToSlash(rel), DownloadName: row.ID + ".wav", ContentType: "audio/wav", Size: info.Size(),
		ETag: fmt.Sprintf(`"r%d-%s"`, row.Revision, soundKey(doc)), ModTime: info.ModTime().UTC().Truncate(time.Second),
		MaxAge: 0,
	}, nil
}

// SoundFile resolves a file of exports/sound/<id>/ for download. The name is checked against the shape SoundExport
// gives, and the path is built from the id of a document the caller may see, never from the request alone.
func (s *svc) SoundFile(ctx context.Context, req SoundFileRequest) (*File, error) {
	c, err := s.soundAuthorize(ctx, "SoundFile")
	if err != nil {
		return nil, err
	}

	row, _, lerr := s.loadSound(ctx, s.store.Sounds(), c, req.SoundID)
	if lerr != nil {
		return nil, lerr
	}

	missing := newError(command.CodeNotFound, "there is no such export of %s.", row.ID).
		withHint("export the sound, then download the file it names")

	if !soundFileName.MatchString(req.Name) {
		return nil, missing
	}

	rel := path.Join("exports", "sound", row.ID, req.Name)

	info, serr := os.Stat(filepath.Join(s.workspace, filepath.FromSlash(rel)))
	if serr != nil {
		return nil, missing
	}

	types := map[string]string{
		".wav": "audio/wav", ".flac": "audio/flac", ".mp3": "audio/mpeg", ".m4a": "audio/mp4", ".opus": "audio/ogg",
	}

	return &File{
		Path: rel, DownloadName: fmt.Sprintf("%s-%s", row.ID, req.Name), ContentType: types[path.Ext(req.Name)],
		Size: info.Size(), ETag: `"` + req.Name + `"`, ModTime: info.ModTime().UTC().Truncate(time.Second),
		Immutable: true, MaxAge: 31536000,
	}, nil
}

// SoundImportFile brings a file or a microphone take, as the bytes of a request, into a new sound or onto a track of
// one (SDD-026 section 9).
func (s *svc) SoundImportFile(ctx context.Context, req SoundImportFileRequest) (*SoundCreateResult, error) {
	c, err := s.soundAuthorize(ctx, "SoundImportFile")
	if err != nil {
		return nil, err
	}

	if req.Body == nil {
		return nil, newError(command.CodeValidation, "the request carries no file.").
			withPath("body").withHint("send the bytes of the file as the body of the request")
	}

	if req.Hash != "" || req.Path != "" {
		return nil, newError(command.CodeValidation, "an upload carries its own file: path and hash are not given.").
			withPath("path").withHint("use sound:create for a file of the server or of the workspace")
	}

	if cerr := s.checkSoundCreate(c, &req.SoundCreateRequest); cerr != nil {
		return nil, cerr
	}

	if req.SoundID == "" {
		if req.TrackID != "" || req.Start != 0 || req.BaseRevision != 0 {
			return nil, newError(
				command.CodeValidation,
				"track_id, start and base_revision are for an existing sound.",
			).
				withPath("track_id").
				withHint("give sound_id, or leave them out for a new sound")
		}

		return s.createFromFile(ctx, c, &req.SoundCreateRequest, &req)
	}

	return s.takeIntoSound(ctx, c, &req)
}

// takeIntoSound puts the file of a request on a track of a sound as one clip, through SoundEdit, so the base
// revision, the idempotency key and the conflict check are the ones of an edit.
func (s *svc) takeIntoSound(ctx context.Context, c Caller, req *SoundImportFileRequest) (*SoundCreateResult, error) {
	if !validSoundID(req.SoundID) {
		return nil, newError(command.CodeValidation, "the id %q is not a sound id.", req.SoundID).withPath("sound_id")
	}

	if _, _, lerr := s.loadSound(ctx, s.store.Sounds(), c, req.SoundID); lerr != nil {
		return nil, lerr
	}

	hash, name, err := s.storeSoundBody(ctx, c, req)
	if err != nil {
		return nil, err
	}

	imp := ImageImportRequest{WaitMS: req.WaitMS}

	row, pending, err := s.awaitImage(ctx, c, hash, &imp)
	if err != nil {
		return nil, err
	}

	if pending != nil {
		return &SoundCreateResult{
			UntrustedNotice: UntrustedNotice,
			State:           SoundPending,
			SoundID:         req.SoundID,
			Hash:            hash,
			JobID:           pending.JobID,
			Text:            pending.Text,
		}, nil
	}

	if perr := s.prepareSoundAsset(ctx, &row); perr != nil {
		return nil, perr
	}

	ops, track := s.takeOps(ctx, req, hash)
	_ = name

	edit, err := s.SoundEdit(ctx, SoundEditRequest{
		SoundID: req.SoundID, BaseRevision: req.BaseRevision, Operations: ops, IdempotencyKey: req.IdempotencyKey,
	})
	if err != nil {
		return nil, err
	}

	res := &SoundCreateResult{
		UntrustedNotice: UntrustedNotice, State: SoundReady, SoundID: edit.SoundID, Revision: edit.Revision, Hash: hash,
		Applied: edit.Applied, Findings: edit.Findings, Lint: edit.Lint, TrackID: track, Text: edit.Description,
	}

	for _, e := range edit.Effective {
		if id, ok := e.Effective["clip_id"].(string); ok {
			res.ClipID = id
		}

		if id, ok := e.Effective["track_id"].(string); ok && track == "" {
			res.TrackID = id
		}
	}

	return res, nil
}

// takeOps are the operations that put a take on a track: a clip.add, preceded by a track.add when no track is named.
func (s *svc) takeOps(ctx context.Context, req *SoundImportFileRequest, hash string) ([]command.Operation, string) {
	track := req.TrackID

	var ops []command.Operation

	if track == "" {
		track = s.newIDs(coreaudio.PrefixTrack)
		ops = append(ops, command.Operation{Op: "track.add", Args: marshalOr(map[string]any{
			"kind": "voice", "name": "Voice", "id": track,
		})})
	}

	ops = append(ops, command.Operation{Op: "clip.add", Args: marshalOr(map[string]any{
		"track_id": track, "asset": hash, "start": req.Start,
	})})

	_ = ctx

	return ops, track
}
