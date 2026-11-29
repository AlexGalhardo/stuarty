package service

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"io"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"

	coreaudio "github.com/AlexGalhardo/stuarty/core/audio"
	"github.com/AlexGalhardo/stuarty/core/command"
	"github.com/AlexGalhardo/stuarty/engine/audio"
	"github.com/AlexGalhardo/stuarty/engine/export"
	"github.com/AlexGalhardo/stuarty/engine/ffmpeg"
	"github.com/AlexGalhardo/stuarty/engine/ingest"
)

// The files and the renders of the sound operations (SDD-026 sections 5 and 9): the sound of a file of the
// workspace, as a WAV the engine reads at random, and the render of a revision, kept in the cache folder so that
// the waveform, the spectrogram, the meters and the preview of one revision cost one render.

// MaxSoundFileBytes is the largest file the browser may send into a sound: 1 GiB, or STUARTY_MAX_IMPORT_BYTES when
// that is smaller. A longer recording is put on the server and created by its path.
const MaxSoundFileBytes int64 = 1 << 30

const (
	soundDecodeDeadline = 30 * time.Minute
	soundCacheDir       = "cache/sound"
)

// soundFile is what a document needs of the file of a clip.
type soundFile struct {
	hash string
	name string
}

// soundLocks serializes the renders of one document: two requests for the same revision share the first render.
type soundLocks struct {
	mu    sync.Mutex
	locks map[string]*soundRenders
	// after runs a function later; nil is time.AfterFunc. A test runs the function itself.
	after func(time.Duration, func())
}

// soundRenders is what the service knows of the renders of one document. Its lock is held while one is made or
// removed.
type soundRenders struct {
	sync.Mutex

	state     sync.Mutex           // guards what follows, and is never held while a render is made
	current   string               // the render of the last revision this process committed, "" before the first
	used      map[string]time.Time // when a request last asked for each render
	scheduled bool                 // a prune is waiting for its time
}

func (l *soundLocks) of(id string) *soundRenders {
	l.mu.Lock()
	defer l.mu.Unlock()

	if l.locks == nil {
		l.locks = map[string]*soundRenders{}
	}

	m, ok := l.locks[id]
	if !ok {
		m = &soundRenders{used: map[string]time.Time{}}
		l.locks[id] = m
	}

	return m
}

// touch says that a request reads a render from now on.
func (r *soundRenders) touch(key string, now time.Time) {
	r.state.Lock()
	defer r.state.Unlock()

	r.used[key] = now
}

func hexOf(hash string) string { return strings.TrimPrefix(hash, "sha256:") }

// soundWAVPath is the file whose sound a clip of an asset plays: the normalized audio of an audio asset, or the
// decoded sound of a video, made by prepareSoundAsset. ok is false when it does not exist yet.
func (s *svc) soundWAVPath(row *AssetRow) (string, bool) {
	h := hexOf(row.Hash)

	var p string

	switch row.Kind {
	case "audio":
		p = filepath.Join(
			s.workspace,
			"artifacts",
			h,
			ingest.ArtifactName("normalized", ingest.ProfileNormalized, "", "wav"),
		)
	case "video":
		p = filepath.Join(s.workspace, filepath.FromSlash(soundCacheDir), "source-"+h+".wav")
	default:
		return "", false
	}

	_, err := os.Stat(p)

	return p, err == nil
}

// prepareSoundAsset makes sure the sound of an asset can be read: a video has its audio decoded to a WAV once.
func (s *svc) prepareSoundAsset(ctx context.Context, row *AssetRow) error {
	if row.Kind != "audio" && row.Kind != "video" {
		return newError("E_UNSUPPORTED_MEDIA", "the file is not a sound or a video, so it has no sound to edit.").
			withHint("use a WAV, an MP3 or another audio file, or a video whose audio you want").
			withDetail("reason", "not_a_sound").withDetail("kind", row.Kind)
	}

	if row.Kind == "video" && !row.Facts.HasAudio {
		return newError(command.CodeInvalidState, "the video has no sound.").withPath("asset").
			withHint("choose a file that has audio")
	}

	if _, ok := s.soundWAVPath(row); ok {
		return nil
	}

	if row.Kind == "audio" {
		return newError(
			command.CodeInvalidState,
			"the prepared sound of the file is missing; it must be imported again.",
		).
			withPath("asset")
	}

	if s.soundRunner == nil {
		return fromEngine(s.media.FFmpegMissing)
	}

	h := hexOf(row.Hash)
	dir := filepath.Join(s.workspace, "artifacts", h)
	in := filepath.Join(dir, ingest.ArtifactName("normalized", ingest.ProfileNormalized, "", "mov"))

	run, err := s.soundRunner.NewJobRunDir(s.newIDs("job"))
	if err != nil {
		return internalError()
	}

	defer func() { _ = run.Remove() }()

	out, err := run.Path("source.wav")
	if err != nil {
		return internalError()
	}

	if err := export.DecodeSoundWAV(ctx, s.soundRunner, run, in, dir, out, soundDecodeDeadline); err != nil {
		return fromEngine(err)
	}

	target := filepath.Join(s.workspace, filepath.FromSlash(soundCacheDir), "source-"+h+".wav")
	if err := os.MkdirAll(filepath.Dir(target), 0o750); err != nil {
		return internalError()
	}

	if err := moveFile(out, target); err != nil {
		return internalError()
	}

	return nil
}

// prepareSoundAssets makes ready the files that the clip.add operations of a batch name, before the transaction.
func (s *svc) prepareSoundAssets(ctx context.Context, c Caller, ops []command.Operation) error {
	allowed := s.imageAssetAccess(ctx, c)
	seen := map[string]bool{}

	for _, op := range ops {
		if op.Op != "clip.add" {
			continue
		}

		var a struct {
			Asset string `json:"asset"`
		}

		if json.Unmarshal(op.Args, &a) != nil || a.Asset == "" || seen[a.Asset] {
			continue
		}

		seen[a.Asset] = true

		if _, _, ok := allowed(a.Asset); !ok {
			continue // clip.add answers E_NOT_FOUND for it
		}

		row, err := s.store.Assets().Get(ctx, a.Asset)
		if err != nil || row.IngestState != IngestReady || row.Kind != "video" {
			continue
		}

		if err := s.prepareSoundAsset(ctx, &row); err != nil {
			return err
		}
	}

	return nil
}

// soundEnv is the environment of a batch inside a transaction: ids, the files of the workspace and the levels of a
// file. rate is the rate of the document, since the core counts in its samples.
func (s *svc) soundEnv(ctx context.Context, tx Repos, c Caller, rate int, ids func(string) string) coreaudio.Env {
	allowed := s.imageAssetAccess(ctx, c)

	open := func(hash string) (*audio.WAVFile, *AssetRow, string, bool) {
		scopedName, scoped, ok := allowed(hash)
		if !ok {
			return nil, nil, "", false
		}

		row, err := tx.Assets().Get(ctx, hash)
		if err != nil || row.IngestState != IngestReady {
			return nil, nil, "", false
		}

		path, found := s.soundWAVPath(&row)
		if !found {
			return nil, nil, "", false
		}

		f, err := audio.OpenWAVFile(path)
		if err != nil {
			return nil, nil, "", false
		}

		name := row.OriginalName
		if scoped {
			name = scopedName
		}

		if name == "" {
			name = "Sound"
		}

		return f, &row, filepath.Base(name), true
	}

	return coreaudio.Env{
		NewIDs: ids,
		Asset: func(hash string) (coreaudio.AssetRef, bool) {
			f, _, name, ok := open(hash)
			if !ok {
				return coreaudio.AssetRef{}, false
			}

			defer func() { _ = f.Close() }()

			return coreaudio.AssetRef{
				Name: name, Samples: audio.FromRenderFrames(rate, f.Frames()), Channels: 2,
			}, true
		},
		Silences: func(hash string, from, to int64, thresholdDB float64, minSamples int64) []coreaudio.Range {
			f, _, _, ok := open(hash)
			if !ok {
				return nil
			}

			defer func() { _ = f.Close() }()

			spans, err := audio.FindSilences(
				f.Reader(),
				audio.ToRenderFrames(rate, from),
				audio.ToRenderFrames(rate, to),
				thresholdDB,
				audio.ToRenderFrames(rate, minSamples),
			)
			if err != nil {
				return nil
			}

			out := make([]coreaudio.Range, len(spans))
			for i, sp := range spans {
				out[i] = coreaudio.Range{
					From: audio.FromRenderFrames(rate, sp.From),
					To:   audio.FromRenderFrames(rate, sp.To),
				}
			}

			return out
		},
	}
}

// createFromFile makes a document from a file: the bytes of a request (file), a path of the server, or the hash of
// a file of the workspace.
func (s *svc) createFromFile(
	ctx context.Context,
	c Caller,
	req *SoundCreateRequest,
	file *SoundImportFileRequest,
) (*SoundCreateResult, error) {
	var (
		hash, name string
		err        error
	)

	imp := ImageImportRequest{Path: req.Path, WaitMS: req.WaitMS}

	switch {
	case file != nil:
		hash, name, err = s.storeSoundBody(ctx, c, file)
	case req.Path != "":
		var early *ImageImportResult

		if hash, name, early, err = s.storeImageFile(ctx, c, &imp); err == nil && early != nil {
			return nil, newError(command.CodeInvalidState, "nothing was imported.")
		}
	default:
		hash, name, err = s.libraryImageFile(ctx, c, req.Hash)
	}

	if err != nil {
		return nil, err
	}

	row, pending, err := s.awaitImage(ctx, c, hash, &imp)
	if err != nil {
		return nil, err
	}

	if pending != nil {
		return &SoundCreateResult{
			UntrustedNotice: UntrustedNotice, State: SoundPending, Hash: hash, JobID: pending.JobID,
			Findings: nil, Text: pending.Text,
		}, nil
	}

	if perr := s.prepareSoundAsset(ctx, &row); perr != nil {
		return nil, perr
	}

	return s.createSound(ctx, c, req, hash, &soundFile{hash: hash, name: soundTitle(name)})
}

// soundTitle is the name a document gets from its file: the file name without its extension.
func soundTitle(name string) string {
	base := filepath.Base(name)

	if ext := filepath.Ext(base); ext != "" && len(base) > len(ext) {
		base = strings.TrimSuffix(base, ext)
	}

	r := []rune(base)
	if len(r) > coreaudio.MaxName {
		r = r[:coreaudio.MaxName]
	}

	return string(r)
}

// storeSoundBody reads the bytes of a request into the content store.
func (s *svc) storeSoundBody(
	ctx context.Context,
	c Caller,
	file *SoundImportFileRequest,
) (hash, name string, err error) {
	if s.media.Content == nil {
		return "", "", internalError()
	}

	name = displayName(file.FileName)
	if name == "" {
		name = "recording"
	}

	limit := min(s.limits.MaxImportBytes, MaxSoundFileBytes)

	if file.Size > limit {
		return "", "", s.fileTooLarge(c, file.Size, limit)
	}

	if file.Size >= 0 {
		if lerr := s.checkImportSize(file.Size); lerr != nil {
			return "", "", forCaller(c, lerr)
		}
	}

	// The take or the file belongs to the document; it is kept in the library only by the export's to_library.
	hash, err = s.putImageFile(ctx, c, file.Body, name, limit, false)
	if err != nil {
		if se, ok := errors.AsType[*Error](
			err,
		); ok && se.Code == "E_LIMIT_EXCEEDED" &&
			limit < s.limits.MaxImportBytes {
			return "", "", s.fileTooLarge(c, limit+1, limit)
		}

		return "", "", err
	}

	return hash, name, nil
}

// soundSources opens the files of a document, and says what the caller may not read.
func (s *svc) soundSources(ctx context.Context, c Caller, doc *coreaudio.Document) (audio.FileSource, error) {
	out := audio.FileSource{}
	allowed := s.imageAssetAccess(ctx, c)

	for hash := range doc.Assets {
		if _, _, ok := allowed(hash); !ok {
			out.Close()

			return nil, newError(command.CodeNotFound, "the file %s is not available to you.", hash).withPath("asset")
		}

		row, err := s.store.Assets().Get(ctx, hash)
		if err != nil || row.IngestState != IngestReady {
			out.Close()

			return nil, newError(command.CodeNotFound, "the file %s is not ready.", hash).withPath("asset")
		}

		if perr := s.prepareSoundAsset(ctx, &row); perr != nil {
			out.Close()

			return nil, perr
		}

		path, _ := s.soundWAVPath(&row)

		f, oerr := audio.OpenWAVFile(path)
		if oerr != nil {
			out.Close()

			return nil, newError(
				command.CodeInvalidState,
				"the prepared sound of %s cannot be read.",
				hash,
			).withPath("asset")
		}

		out[hash] = f
	}

	return out, nil
}

// The renders of a revision, kept in the cache folder.
type soundRender struct {
	Frames  int64              `json:"frames"`
	Result  audio.FinishResult `json:"result"`
	MonoDB  float64            `json:"mono_loss_db"`
	raw     string             // the final mix, raw 32-bit float stereo
	preview string             // the same as a 16-bit WAV
}

func (s *svc) soundDir(id string) string {
	return filepath.Join(s.workspace, filepath.FromSlash(soundCacheDir), id)
}

// soundKey names the files of a render: the digest of the document, which is what the sound depends on.
func soundKey(doc *coreaudio.Document) string {
	canon, _ := coreaudio.Canonical(doc)
	sum := sha256.Sum256(canon)

	return hex.EncodeToString(sum[:8])
}

// renderGrace is how long the render of an older revision is kept after it was made and after a request last asked
// for it: a request that found it a moment before an edit committed still reads its files (the waveform, the meters
// or the preview of the revision it was asked for).
const renderGrace = 10 * time.Second

// dropSoundRenders says that key is the render of the revision a document is at now. The renders of the older ones
// are removed when their grace has passed; the render of the current revision never is, whatever its age, because
// a player reads it for as long as the sound lasts.
func (s *svc) dropSoundRenders(id, key string) {
	r := s.soundRenders.of(id)

	r.state.Lock()
	r.current = key
	r.state.Unlock()

	s.schedulePrune(r, s.soundDir(id))
}

// schedulePrune prunes the renders of a document when the grace has passed, and again for as long as an older one is
// still there (in its grace, or open in a system that does not remove an open file).
func (s *svc) schedulePrune(r *soundRenders, dir string) {
	r.state.Lock()
	waiting := r.scheduled
	r.scheduled = true
	r.state.Unlock()

	if waiting {
		return
	}

	after := s.soundRenders.after
	if after == nil {
		after = func(d time.Duration, f func()) { time.AfterFunc(d, f) }
	}

	after(renderGrace+time.Second, func() {
		// The lock waits for a render that is being made: its files are not old renders.
		r.Lock()
		defer r.Unlock()

		r.state.Lock()
		r.scheduled = false
		r.state.Unlock()

		if r.prune(dir, "", time.Now()) {
			s.schedulePrune(r, dir)
		}
	})
}

// removeSoundRender removes the files of one render, a half-written one.
func removeSoundRender(dir, key string) {
	entries, err := os.ReadDir(dir)
	if err != nil {
		return
	}

	for _, e := range entries {
		if strings.HasPrefix(e.Name(), key) {
			_ = os.Remove(filepath.Join(dir, e.Name()))
		}
	}
}

// prune removes the renders in dir that are out of their grace, all the files of one together. It keeps the render
// called keep (the one about to be made) and the one of the current revision. It says whether an older render is
// still there. The caller holds the lock of r.
func (r *soundRenders) prune(dir, keep string, now time.Time) (left bool) {
	entries, err := os.ReadDir(dir)
	if err != nil {
		return false
	}

	r.state.Lock()
	defer r.state.Unlock()

	last := map[string]time.Time{}

	for _, e := range entries {
		key, _, _ := strings.Cut(e.Name(), ".")

		at := r.used[key]
		if info, ierr := e.Info(); ierr == nil && info.ModTime().After(at) {
			at = info.ModTime()
		}

		if at.After(last[key]) {
			last[key] = at
		}
	}

	for _, e := range entries {
		key, _, _ := strings.Cut(e.Name(), ".")
		if key == keep || key == r.current {
			continue
		}

		if now.Sub(last[key]) <= renderGrace || os.Remove(filepath.Join(dir, e.Name())) != nil {
			left = true
		}
	}

	for key, at := range r.used {
		if now.Sub(at) > renderGrace {
			delete(r.used, key)
		}
	}

	return left
}

// cachedLevels reads the levels of the render of a document when the cache has it, and says nothing otherwise:
// the lint never starts a render.
func (s *svc) cachedLevels(_ context.Context) func(d *coreaudio.Document) (coreaudio.Levels, bool) {
	return func(d *coreaudio.Document) (coreaudio.Levels, bool) {
		raw, err := os.ReadFile(filepath.Join(s.soundDir(d.ID), soundKey(d)+".json"))
		if err != nil {
			return coreaudio.Levels{}, false
		}

		var r soundRender
		if json.Unmarshal(raw, &r) != nil {
			return coreaudio.Levels{}, false
		}

		return coreaudio.Levels{
			IntegratedLUFS: r.Result.Final.IntegratedLUFS,
			TruePeakDBTP:   r.Result.Final.TruePeakDBTP,
			MonoLossDB:     r.MonoDB,
		}, true
	}
}

// maxRenderFrames is the longest mix the render accepts: STUARTY_MAX_IMPORT_SECONDS of audio.
func (s *svc) maxRenderFrames() int64 {
	secs := s.limits.Ceilings.MaxSeconds
	if secs <= 0 {
		secs = ffmpeg.DefaultMaxSeconds
	}

	return int64(secs) * audio.SampleRate
}

// renderSound makes, or finds, the render of a revision: the mix with the loudness stage, as raw frames, and its
// measurement. The caller holds nothing; two calls for one document wait for each other.
func (s *svc) renderSound(
	ctx context.Context, c Caller, id string, doc *coreaudio.Document,
) (*soundRender, error) {
	if coreaudio.Duration(doc) == 0 {
		return nil, newError(command.CodeInvalidState, "the sound has no clip, so there is nothing to render.").
			withHint("add a clip with sound:edit or import a file")
	}

	if audio.RenderFrames(doc) > s.maxRenderFrames() {
		return nil, newError("E_LIMIT_EXCEEDED", "the sound is longer than the %d seconds a render takes.",
			s.maxRenderFrames()/audio.SampleRate).withHint("make it shorter").withDetail("limit", "sound_seconds")
	}

	renders := s.soundRenders.of(id)

	renders.Lock()
	defer renders.Unlock()

	dir, key := s.soundDir(id), soundKey(doc)
	meta := filepath.Join(dir, key+".json")

	defer func() { renders.touch(key, time.Now()) }()

	if raw, err := os.ReadFile(meta); err == nil {
		var r soundRender
		if json.Unmarshal(raw, &r) == nil {
			r.raw, r.preview = filepath.Join(dir, key+".f32"), filepath.Join(dir, key+".wav")
			// Both files must be there: a render that lost one is made again.
			if _, rawErr := os.Stat(r.raw); rawErr == nil {
				if _, prevErr := os.Stat(r.preview); prevErr == nil {
					return &r, nil
				}
			}
		}
	}

	if derr := s.checkDisk(); derr != nil {
		return nil, forCaller(c, derr)
	}

	src, err := s.soundSources(ctx, c, doc)
	if err != nil {
		return nil, err
	}

	defer src.Close()

	if err := os.MkdirAll(dir, 0o750); err != nil {
		return nil, internalError()
	}

	renders.prune(dir, key, time.Now())

	r, err := s.writeRender(ctx, doc, src, dir, key)
	if err != nil {
		removeSoundRender(dir, key)

		return nil, err
	}

	return r, nil
}

func (s *svc) writeRender(
	ctx context.Context, doc *coreaudio.Document, src audio.Source, dir, key string,
) (*soundRender, error) {
	mixPath := filepath.Join(dir, key+".mix")

	mix, err := os.Create(mixPath)
	if err != nil {
		return nil, internalError()
	}

	defer func() { _ = os.Remove(mixPath) }()

	frames, rerr := audio.RenderMix(ctx, doc, src, mix)
	if rerr != nil {
		_ = mix.Close()

		if ctx.Err() != nil {
			return nil, asError(ctx.Err())
		}

		return nil, newError(command.CodeInvalidState, "the sound could not be rendered: %v.", rerr)
	}

	rawPath := filepath.Join(dir, key+".f32")

	final, err := os.Create(rawPath)
	if err != nil {
		_ = mix.Close()

		return nil, internalError()
	}

	res, ferr := audio.Finish(mix, frames, final, audio.FinishOptions{
		TargetLUFS: doc.Master.TargetLUFS, CeilingDBTP: doc.Master.CeilingDB,
	})

	_ = mix.Close()

	if cerr := final.Close(); ferr == nil {
		ferr = cerr
	}

	if ferr != nil {
		return nil, newError(command.CodeInvalidState, "the loudness of the sound could not be set: %v.", ferr)
	}

	r := &soundRender{Frames: frames, Result: res, raw: rawPath, preview: filepath.Join(dir, key+".wav")}

	f, err := os.Open(rawPath)
	if err != nil {
		return nil, internalError()
	}

	defer func() { _ = f.Close() }()

	mono, merr := audio.MonoLossDB(audio.RawReader(f, frames), frames)
	if merr != nil {
		return nil, internalError()
	}

	r.MonoDB = mono

	if perr := writePreviewWAV(f, frames, r.preview); perr != nil {
		return nil, internalError()
	}

	meta, merr := json.Marshal(r)
	if merr != nil {
		return nil, internalError()
	}

	if err := os.WriteFile(filepath.Join(dir, key+".json"), meta, 0o600); err != nil {
		return nil, internalError()
	}

	return r, nil
}

// writePreviewWAV turns the raw float render into the 16-bit WAV the browser plays.
func writePreviewWAV(raw *os.File, frames int64, path string) error {
	head, err := audio.FloatWAVHeader(frames)
	if err != nil {
		return err
	}

	if _, err := raw.Seek(0, io.SeekStart); err != nil {
		return err
	}

	out, err := os.Create(path)
	if err != nil {
		return err
	}

	if err := audio.GainToPCM16WAV(io.MultiReader(bytes.NewReader(head), raw), out, frames, 0); err != nil {
		_ = out.Close()

		return err
	}

	return out.Close()
}

// soundRange checks a range of samples of a document and returns it as frames of the render.
func soundRange(doc *coreaudio.Document, from, until int64, total int64) (int64, int64, error) {
	if until == 0 {
		until = total
	}

	if from < 0 || until <= from {
		return 0, 0, newError(command.CodeValidation, "the range %d to %d is empty or negative.", from, until).
			withPath("from").withHint("send from at least 0 and until after it, in samples of the sound")
	}

	f, u := audio.ToRenderFrames(doc.SampleRate, from), audio.ToRenderFrames(doc.SampleRate, until)

	return f, min(u, audio.ToRenderFrames(doc.SampleRate, total)), nil
}

var errNoFFmpeg = errors.New("FFmpeg is not available")

func (s *svc) needSoundRunner() error {
	if s.soundRunner != nil {
		return nil
	}

	if s.media.FFmpegMissing != nil {
		return fromEngine(s.media.FFmpegMissing)
	}

	return fromEngine(errNoFFmpeg)
}

// keepSoundExport puts an exported file into the library as a Sound Asset: the bytes enter the content store by
// hash and the ingest follows, as for any file of the workspace.
func (s *svc) keepSoundExport(ctx context.Context, c Caller, data []byte, name string) (string, error) {
	if s.media.Content == nil {
		return "", internalError()
	}

	// soundAuthorize already refuses a key limited to one project, so this keeps the file for the owner.
	return s.putImageFile(ctx, c, bytes.NewReader(data), name, s.limits.MaxImportBytes, true)
}

// soundFileLabel is the name of a document as the name of a file: no separators, no control characters.
func soundFileLabel(name string) string {
	out := strings.Map(func(r rune) rune {
		if r < 32 || strings.ContainsRune(`/\:*?"<>|`, r) {
			return '_'
		}

		return r
	}, name)

	if strings.TrimSpace(out) == "" {
		return "sound"
	}

	return out
}
