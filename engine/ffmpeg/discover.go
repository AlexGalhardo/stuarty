package ffmpeg

import (
	"context"
	"errors"
	"fmt"
	"io/fs"
	"log/slog"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"syscall"
	"time"

	"github.com/AlexGalhardo/vukem/contrib/engine"
)

// Source is where an FFmpeg came from (SDD-011 8.1).
type Source string

// The sources of an FFmpeg, in the order they are tried.
const (
	SourceConfigured Source = "configured"
	SourceBundled    Source = "bundled"
	SourcePath       Source = "path"
)

// EnvFFmpeg and EnvFFprobe name the variables of the configured source (SDD-000 section 10).
// The caller reads them; this package never touches the environment of the server.
const (
	EnvFFmpeg  = "STUARTY_FFMPEG"
	EnvFFprobe = "STUARTY_FFPROBE"
)

// ffmpegMaxOutput is the stderr tail kept for ffmpeg: silence analysis prints one line
// per silence (SDD-011 1.3).
const ffmpegMaxOutput = 4 << 20

// versionTimeout bounds one "-version" answer of a candidate.
const versionTimeout = 15 * time.Second

// SkipReason says why a candidate was passed over (SDD-011 8.1). The values are fixed words: a skip
// never carries a path or a line the tool printed.
type SkipReason string

// The reasons a candidate is skipped.
const (
	// SkipMissing: ffmpeg, or the ffprobe that goes with it, does not exist.
	SkipMissing SkipReason = "missing"
	// SkipNotUsable: any other failure, such as a tool that cannot be read or started, ran and failed,
	// did not print its version, or is a mixed pair.
	SkipNotUsable SkipReason = "not_usable"
	// SkipTimeout: one of its "-version" runs did not answer within versionTimeout.
	SkipTimeout SkipReason = "timeout"
)

// Skip is a candidate that was tried and passed over, in the order it was tried.
type Skip struct {
	Source Source
	Reason SkipReason
}

// errVersionTimeout marks the candidate that did not answer in time, as opposed to a caller whose own
// context ended. The error it wraps names the tool, which can be ffprobe.
var errVersionTimeout = errors.New("no answer to -version in time")

// Config says where to look and how runs are bounded.
type Config struct {
	// FFmpegPath and FFprobePath are STUARTY_FFMPEG and STUARTY_FFPROBE. A set
	// FFmpegPath that is unusable is an error, never a silent fallback.
	FFmpegPath, FFprobePath string
	// ExecDir is the directory of the stuarty executable, for the bundled copy.
	// Empty skips the bundled source.
	ExecDir string
	// CPUCount is the CPU budget of a run (vukem cpu.Count, read by the caller). Zero means the
	// machine's logical CPU count.
	CPUCount int
	// ToolsDir is <workspace>/tools, where the explicit install step puts the Cisco OpenH264 library the
	// own FFmpeg build loads (D-017). Empty means none is installed.
	ToolsDir string
	// OpenH264Manifest pins that library; the embedded manifest when it has no entries. Tests replace it.
	OpenH264Manifest OpenH264Manifest
	// Limits bound every run through prlimit(1). Linux only: the caller leaves it zero elsewhere.
	Limits engine.Limits
	// LookPath resolves ffmpeg on the PATH; exec.LookPath when nil. Tests replace it.
	LookPath func(string) (string, error)
	Log      *slog.Logger

	// limitFor is the time one "-version" run of a source has to answer, asked before each run;
	// versionTimeout when nil. Tests set it so any of the runs is made slow without waiting, and so a
	// busy machine cannot reach the limit.
	limitFor func(Source) time.Duration
}

// Installation is a usable FFmpeg and ffprobe pair.
type Installation struct {
	FFmpeg, FFprobe *engine.Tool
	Source          Source
	Info            VersionInfo // of ffmpeg
	ProbeInfo       VersionInfo // of ffprobe
	CPUCount        int
	// UserBuild is true when the pair is the user's own: configured, or found on the PATH.
	// A bundled build is never a user build (libx264 is not offered for it, SDD-011 8.4).
	UserBuild bool
	// OpenH264 is the state of the Cisco library, checked once at discovery and meaningful only for the own
	// build (Flavour). Installed means the file passed its size and SHA-256 check.
	OpenH264 OpenH264State
	// Skipped lists the candidates tried before this pair and passed over, with the reason (SDD-011 8.1).
	// A bundled copy that is not there is not listed: that is the normal state of a machine without an
	// installed build.
	Skipped []Skip

	// limits are the limits the tools were opened with; the sandbox wrapper applies them itself.
	limits engine.Limits
}

// Warnings lists the version warnings of SDD-011 8.2.
func (in *Installation) Warnings() []string { return in.Info.Warnings }

// ThreadLimit is the value to put in -threads and -filter_threads, or zero when the CPU
// budget equals the machine's and FFmpeg's own count is right (SDD-011 1.3).
func (in *Installation) ThreadLimit() int {
	if in.CPUCount > 0 && in.CPUCount < runtime.NumCPU() {
		return in.CPUCount
	}
	return 0
}

func exeName(base string) string {
	if runtime.GOOS == "windows" {
		return base + ".exe"
	}
	return base
}

type candidate struct {
	source Source
	ffmpeg string
	probe  string // empty: next to ffmpeg
}

// Discover finds FFmpeg in the order of ADR-0011 and SDD-011 8.1: the configured path,
// the copy next to the executable, then the PATH. The first usable pair wins. The error is an *Error, or
// the error of ctx when the caller cancelled or its deadline passed: that one says nothing about FFmpeg,
// so a caller must not keep it as the state of the machine.
func Discover(ctx context.Context, cfg Config) (*Installation, error) {
	if stop := stopped(ctx); stop != nil {
		return nil, stop
	}
	look := cfg.LookPath
	if look == nil {
		look = exec.LookPath
	}
	if cfg.CPUCount <= 0 {
		cfg.CPUCount = runtime.NumCPU()
	}

	if cfg.FFmpegPath != "" {
		in, err := tryPair(ctx, cfg, candidate{SourceConfigured, cfg.FFmpegPath, cfg.FFprobePath})
		if err != nil {
			if stop := stopped(ctx); stop != nil {
				return nil, stop
			}
			skip := skipOf(SourceConfigured, err)
			logSkip(ctx, cfg, skip)
			e := missing([]Source{SourceConfigured}, true, err)
			e.Skipped = []Skip{skip}
			return nil, e
		}
		return in, nil
	}

	var cands []candidate
	if cfg.ExecDir != "" {
		for _, p := range []string{
			filepath.Join(cfg.ExecDir, exeName("ffmpeg")),
			filepath.Join(cfg.ExecDir, "ffmpeg", exeName("ffmpeg")),
			filepath.Join(cfg.ExecDir, "..", "libexec", "stuarty", exeName("ffmpeg")),
		} {
			cands = append(cands, candidate{SourceBundled, p, cfg.FFprobePath})
		}
	}
	if p, err := look("ffmpeg"); err == nil {
		// A relative result is refused: exec.LookPath already refuses ".", and a PATH entry
		// that is relative would make the answer depend on the working directory.
		if filepath.IsAbs(p) {
			cands = append(cands, candidate{SourcePath, p, cfg.FFprobePath})
		}
	}

	var last error
	var skipped []Skip
	for _, c := range cands {
		if c.source == SourceBundled && absent(c.ffmpeg) {
			continue
		}
		in, err := tryPair(ctx, cfg, c)
		if err == nil {
			in.Skipped = skipped
			return in, nil
		}
		// A caller that cancelled, or whose deadline passed, is not a candidate that did not answer: stop,
		// so no later candidate is run for a caller that no longer waits.
		if stop := stopped(ctx); stop != nil {
			return nil, stop
		}
		skip := skipOf(c.source, err)
		logSkip(ctx, cfg, skip)
		skipped = append(skipped, skip)
		last = err
	}
	e := missing([]Source{SourceConfigured, SourceBundled, SourcePath}, false, last)
	e.Skipped = skipped
	return nil, e
}

// stopped is the error to return when the caller's own context has ended, and nil otherwise.
func stopped(ctx context.Context) error {
	if err := ctx.Err(); err != nil {
		return fmt.Errorf("ffmpeg discovery stopped: %w", err)
	}
	return nil
}

// absent reports a place with no bundled copy. A directory counts: outside Windows the folder of the
// second layout (<executable directory>/ffmpeg/ffmpeg) has the name of the file of the first one. A file
// that is there and cannot be read is not absent, so it is tried and its reason is said.
func absent(path string) bool {
	info, err := os.Stat(path)
	if err != nil {
		return notExist(err)
	}
	return info.IsDir()
}

// notExist also covers a path that goes through a file: outside Windows that is ENOTDIR, and it is what
// the second layout answers when the ffmpeg of the first one is there.
func notExist(err error) bool {
	return errors.Is(err, fs.ErrNotExist) || errors.Is(err, syscall.ENOTDIR)
}

// skipOf tells the three ways a candidate is passed over apart (SDD-011 8.1). engine.ErrNotFound alone is
// not enough for "missing": the engine answers it for every file it cannot stat and for a directory.
func skipOf(src Source, err error) Skip {
	switch {
	case errors.Is(err, errVersionTimeout):
		return Skip{Source: src, Reason: SkipTimeout}
	case errors.Is(err, engine.ErrNotFound) && notExist(err):
		return Skip{Source: src, Reason: SkipMissing}
	default:
		return Skip{Source: src, Reason: SkipNotUsable}
	}
}

// logSkip says in the log which candidate was passed over and why, with no path and no text the tool
// printed (SDD-007 section 6).
func logSkip(ctx context.Context, cfg Config, s Skip) {
	if cfg.Log != nil {
		cfg.Log.WarnContext(ctx, "ffmpeg candidate skipped", "source", s.Source, "reason", s.Reason)
	}
}

func missing(tried []Source, configured bool, cause error) *Error {
	names := make([]string, len(tried))
	for i, t := range tried {
		names[i] = string(t)
	}
	e := &Error{
		Code:    CodeFFmpegMissing,
		Reason:  "ffmpeg_missing",
		Message: "No usable FFmpeg was found (looked at: the configured path, next to the program, the PATH).",
		Hint:    `Install FFmpeg 7 or newer, or set ` + EnvFFmpeg + ` to its path. Run "stuarty doctor" for details.`,
		Details: map[string]any{"tried": names, "configured": configured},
		Err:     cause,
	}
	if configured {
		e.Message = "The FFmpeg set in " + EnvFFmpeg + " is not usable."
		e.Hint = "Fix the path in " + EnvFFmpeg + " or unset it to let the program look for FFmpeg itself."
	}
	return e
}

func tryPair(ctx context.Context, cfg Config, c candidate) (*Installation, error) {
	if !filepath.IsAbs(c.ffmpeg) {
		return nil, errors.New("path is not absolute")
	}

	ffmpegPath, resolvedFromShim := resolveScoopShim(c.ffmpeg)
	probePath := c.probe
	if probePath == "" {
		if resolvedFromShim {
			sibling := filepath.Join(filepath.Dir(ffmpegPath), exeName("ffprobe"))
			if info, err := os.Stat(sibling); err == nil && info.Mode().IsRegular() {
				probePath = sibling
			}
		}
		if probePath == "" {
			probePath, _ = resolveScoopShim(filepath.Join(filepath.Dir(c.ffmpeg), exeName("ffprobe")))
		}
	} else {
		if !filepath.IsAbs(probePath) {
			return nil, errors.New("ffprobe path is not absolute")
		}
		probePath, _ = resolveScoopShim(probePath)
	}

	ff, info, err := openTool(ctx, cfg, c.source, "ffmpeg", ffmpegPath, ffmpegMaxOutput, nil)
	if err != nil {
		return nil, err
	}
	lib, ff, err := attachOpenH264(ctx, cfg, c.source, ffmpegPath, info, ff)
	if err != nil {
		return nil, err
	}
	fp, pinfo, err := openTool(ctx, cfg, c.source, "ffprobe", probePath, 0, nil)
	if err != nil {
		return nil, err
	}
	// A mixed pair of versions is refused unless the user chose the ffprobe.
	if c.probe == "" && pinfo.Version != info.Version {
		return nil, errors.New("ffmpeg and ffprobe next to it are different versions")
	}
	in := &Installation{
		FFmpeg: ff, FFprobe: fp, Source: c.source, Info: info, ProbeInfo: pinfo, CPUCount: cfg.CPUCount,
		UserBuild: c.source != SourceBundled, OpenH264: lib, limits: cfg.Limits,
	}
	if cfg.Log != nil {
		cfg.Log.InfoContext(
			ctx,
			"ffmpeg resolved",
			"source",
			c.source,
			"version",
			info.Version,
			"license",
			info.License.Name,
			"resolved_from_shim",
			resolvedFromShim,
		)
	}
	return in, nil
}

// openTool resolves one binary through engine.Find and requires it to print "<name> version".
func openTool(
	ctx context.Context, cfg Config, src Source, name, path string, maxOutput int, env map[string]string,
) (*engine.Tool, VersionInfo, error) {
	t, err := engine.Find(ctx, engine.Config{
		Name: name, Path: path, VersionArgs: []string{},
		Limits: cfg.Limits, CPUCount: cfg.CPUCount, MaxOutput: maxOutput, Log: cfg.Log, Env: env,
		Prepare: HideWindow,
	})
	if err != nil {
		return nil, VersionInfo{}, err
	}
	limit := versionTimeout
	if cfg.limitFor != nil {
		limit = cfg.limitFor(src)
	}
	vctx, cancel := context.WithTimeout(ctx, limit)
	defer cancel()
	dir, err := os.MkdirTemp("", "stuarty-ffver-")
	if err != nil {
		return nil, VersionInfo{}, err
	}
	defer func() { _ = os.RemoveAll(dir) }()
	res, err := t.Run(vctx, dir, "-hide_banner", "-version")
	if err != nil {
		// Only the limit of this run, with the caller's context still alive, is "did not answer in time".
		if ctx.Err() == nil && errors.Is(vctx.Err(), context.DeadlineExceeded) {
			return nil, VersionInfo{}, fmt.Errorf("%w: %w", errVersionTimeout, err)
		}
		return nil, VersionInfo{}, err
	}
	info, ok := ParseVersion(name, res.Stdout)
	if !ok {
		return nil, VersionInfo{}, errors.New(strings.TrimSpace(name) + " did not print its version")
	}
	return t, info, nil
}

// attachOpenH264 checks the Cisco library for the own build and, when it is installed and unchanged,
// reopens ffmpeg with EnvOpenH264Dir set so the build can load it. Any other build is left as it is:
// it never sees the variable.
func attachOpenH264(
	ctx context.Context, cfg Config, src Source, path string, info VersionInfo, ff *engine.Tool,
) (OpenH264State, *engine.Tool, error) {
	if info.Flavour().Name != FlavourOwn {
		return OpenH264State{}, ff, nil
	}
	m := cfg.OpenH264Manifest
	if len(m.Entries) == 0 {
		var err error
		if m, err = DefaultOpenH264Manifest(); err != nil {
			return OpenH264State{}, nil, err
		}
	}
	st := CheckOpenH264(cfg.ToolsDir, m, "", "")
	if !st.Installed {
		return st, ff, nil
	}
	env := map[string]string{EnvOpenH264Dir: st.Dir, EnvOpenH264DirLegacy: st.Dir}

	withLib, _, err := openTool(ctx, cfg, src, "ffmpeg", path, ffmpegMaxOutput, env)
	if err != nil {
		return OpenH264State{}, nil, err
	}
	return st, withLib, nil
}
