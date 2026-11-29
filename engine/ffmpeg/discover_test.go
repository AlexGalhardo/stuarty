package ffmpeg

import (
	"context"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"
)

// install copies the test binary as ffmpeg and ffprobe into dir, with the given version.
func install(t *testing.T, dir, version string) string {
	t.Helper()
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	for _, n := range []string{"ffmpeg", "ffprobe"} {
		src, err := os.Open(os.Args[0])
		if err != nil {
			t.Fatal(err)
		}
		dst, err := os.OpenFile(filepath.Join(dir, exeName(n)), os.O_CREATE|os.O_WRONLY, 0o755)
		if err != nil {
			t.Fatal(err)
		}
		if _, err := io.Copy(dst, src); err != nil {
			t.Fatal(err)
		}
		_ = src.Close()
		_ = dst.Close()
	}
	if err := os.WriteFile(filepath.Join(dir, "version.txt"), []byte(version), 0o644); err != nil {
		t.Fatal(err)
	}
	return filepath.Join(dir, exeName("ffmpeg"))
}

func noPath(string) (string, error) { return "", errors.New("not found") }

func TestDiscoverOrder(t *testing.T) {
	root := t.TempDir()
	configured := install(t, filepath.Join(root, "configured"), "n9.0.2-configured")
	bundled := install(t, filepath.Join(root, "exe"), "n9.0.2-bundled")
	onPath := install(t, filepath.Join(root, "path"), "n9.0.2-path")
	look := func(string) (string, error) { return onPath, nil }
	ctx := context.Background()

	in, err := Discover(ctx, Config{FFmpegPath: configured, ExecDir: filepath.Dir(bundled), LookPath: look})
	if err != nil || in.Source != SourceConfigured || in.Info.Version != "n9.0.2-configured" {
		t.Fatalf("configured: %v %+v", err, in)
	}
	if filepath.Dir(in.FFprobe.Path()) != filepath.Dir(in.FFmpeg.Path()) {
		t.Error("ffprobe is not next to ffmpeg")
	}
	if !in.UserBuild {
		t.Error("a configured build belongs to the user")
	}

	in, err = Discover(ctx, Config{ExecDir: filepath.Dir(bundled), LookPath: look})
	if err != nil || in.Source != SourceBundled || in.Info.Version != "n9.0.2-bundled" || in.UserBuild {
		t.Fatalf("bundled: %v %+v", err, in)
	}

	in, err = Discover(ctx, Config{ExecDir: filepath.Join(root, "nothing"), LookPath: look})
	if err != nil || in.Source != SourcePath || in.Info.Version != "n9.0.2-path" || !in.UserBuild {
		t.Fatalf("path: %v %+v", err, in)
	}
	if in.Info.License.Name != "lgpl" || !in.Info.License.Version3 {
		t.Errorf("license = %+v", in.Info.License)
	}
}

// An installed Stuarty has ffmpeg and ffprobe flat next to the executable (the Windows installer, epic 98): that
// build beats a newer FFmpeg of the PATH, and the person's own STUARTY_FFMPEG still beats both (SDD-011 8.1).
func TestDiscoverInstalledBuildBeatsAnyFFmpegOnThePath(t *testing.T) {
	root := t.TempDir()
	installed := install(t, filepath.Join(root, "Programs", "Stuarty Desktop"), "n9.0.2-stuarty3")
	onPath := install(t, filepath.Join(root, "path"), "n9.1.0-newer")
	mine := install(t, filepath.Join(root, "mine"), "n8.0-mine")
	look := func(string) (string, error) { return onPath, nil }
	ctx := context.Background()
	// This test is about the order, not about speed: the copies are fresh executables that a busy machine
	// can be slow to start, and a candidate that misses the 15 s limit is skipped for the PATH one, which
	// is what this test must not depend on. The limit is raised for the test only, never in the product.
	patient := func(Source) time.Duration { return 10 * time.Minute }

	in, err := Discover(ctx, Config{ExecDir: filepath.Dir(installed), LookPath: look, limitFor: patient})
	if err != nil || in.Source != SourceBundled || in.Info.Version != "n9.0.2-stuarty3" || in.UserBuild {
		if in != nil {
			t.Fatalf("installed: source=%s version=%s skipped=%v", in.Source, in.Info.Version, in.Skipped)
		}
		t.Fatalf("installed: %v", err)
	}
	if len(in.Skipped) != 0 {
		t.Errorf("skipped = %v, want none", in.Skipped)
	}
	if filepath.Dir(in.FFprobe.Path()) != filepath.Dir(installed) {
		t.Error("ffprobe is not the installed one")
	}

	in, err = Discover(
		ctx, Config{FFmpegPath: mine, ExecDir: filepath.Dir(installed), LookPath: look, limitFor: patient},
	)
	if err != nil || in.Source != SourceConfigured || in.Info.Version != "n8.0-mine" {
		t.Fatalf("configured: %v %+v", err, in)
	}
}

// limits makes the limit of each source a test wants, so a slow candidate needs no wait and a fast one
// cannot reach its limit however busy the machine is.
func limits(bundled time.Duration) func(Source) time.Duration {
	return func(s Source) time.Duration {
		if s == SourceBundled {
			return bundled
		}
		return 10 * time.Minute
	}
}

func hang(t *testing.T, ffmpegPath string) {
	t.Helper()
	if err := os.WriteFile(filepath.Join(filepath.Dir(ffmpegPath), "hang.txt"), nil, 0o644); err != nil {
		t.Fatal(err)
	}
}

// A slow installed build is passed over for the one on the PATH (SDD-011 8.1 keeps the order and the first
// usable pair wins), and the person can see which one is used and why the other was not (VV-453).
func TestDiscoverSlowInstalledBuildIsSkippedAndSaid(t *testing.T) {
	root := t.TempDir()
	installed := install(t, filepath.Join(root, "Programs", "Stuarty"), "n9.0.2-stuarty3")
	onPath := install(t, filepath.Join(root, "path"), "n9.1.0-newer")
	// The limit of the installed build is already over: no clock, no wait, no load.
	var logs strings.Builder
	cfg := Config{
		ExecDir: filepath.Dir(installed), LookPath: func(string) (string, error) { return onPath, nil },
		limitFor: limits(-time.Second), Log: slog.New(slog.NewTextHandler(&logs, nil)),
	}

	in, err := Discover(context.Background(), cfg)
	if err != nil || in.Source != SourcePath {
		t.Fatalf("err = %v, in = %+v", err, in)
	}
	if want := []Skip{{SourceBundled, SkipTimeout}}; !slices.Equal(in.Skipped, want) {
		t.Errorf("skipped = %v, want %v", in.Skipped, want)
	}
	out := logs.String()
	if !strings.Contains(out, "ffmpeg candidate skipped") || !strings.Contains(out, "reason=timeout") ||
		!strings.Contains(out, "source=bundled") {
		t.Errorf("the log does not say why: %s", out)
	}
	if strings.Contains(out, "candidate skipped") && strings.Contains(skippedLines(out), root) {
		t.Errorf("the skip line names a path: %s", skippedLines(out))
	}
}

func skippedLines(log string) string {
	var b strings.Builder
	for l := range strings.SplitSeq(log, "\n") {
		if strings.Contains(l, "candidate skipped") {
			b.WriteString(l + "\n")
		}
	}
	return b.String()
}

// The same with a real child that never answers: the limit is short, nothing else depends on it, and the
// child is killed.
func TestDiscoverHangingChildTimesOut(t *testing.T) {
	root := t.TempDir()
	installed := install(t, filepath.Join(root, "Programs", "Stuarty"), "n9.0.2-stuarty3")
	hang(t, installed)

	start := time.Now()
	_, err := Discover(context.Background(), Config{
		ExecDir: filepath.Dir(installed), LookPath: noPath, limitFor: limits(300 * time.Millisecond),
	})
	var e *Error
	if !errors.As(err, &e) || e.Code != CodeFFmpegMissing {
		t.Fatalf("err = %v, want E_FFMPEG_MISSING", err)
	}
	if want := []Skip{{SourceBundled, SkipTimeout}}; !slices.Equal(e.Skipped, want) {
		t.Errorf("skipped = %v, want %v", e.Skipped, want)
	}
	if strings.Contains(e.Message+e.Hint+fmt.Sprint(e.Details), root) {
		t.Error("the error names a path")
	}
	if d := time.Since(start); d > time.Minute {
		t.Errorf("discovery waited %s for a child that never answers", d)
	}
}

// A configured FFmpeg that is slow is still an error, never replaced (SDD-011 8.1 item 1), and says why.
func TestDiscoverSlowConfiguredIsAnErrorWithItsReason(t *testing.T) {
	root := t.TempDir()
	mine := install(t, filepath.Join(root, "mine"), "n8.0-mine")
	onPath := install(t, filepath.Join(root, "path"), "n9.1.0-newer")
	hang(t, mine)

	_, err := Discover(context.Background(), Config{
		FFmpegPath: mine, LookPath: func(string) (string, error) { return onPath, nil },
		limitFor: func(Source) time.Duration { return 300 * time.Millisecond },
	})
	var e *Error
	if !errors.As(err, &e) || e.Code != CodeFFmpegMissing || e.Details["configured"] != true {
		t.Fatalf("err = %v, want E_FFMPEG_MISSING configured", err)
	}
	if want := []Skip{{SourceConfigured, SkipTimeout}}; !slices.Equal(e.Skipped, want) {
		t.Errorf("skipped = %v, want %v", e.Skipped, want)
	}
}

func TestDiscoverSkipReasonsMissingAndNotUsable(t *testing.T) {
	root := t.TempDir()
	onPath := install(t, filepath.Join(root, "path"), "n9.1.0-newer")
	look := func(string) (string, error) { return onPath, nil }

	// ffmpeg is there and its ffprobe is not: "missing".
	noProbe := install(t, filepath.Join(root, "a", "Stuarty"), "n9.0.2-x")
	if err := os.Remove(filepath.Join(filepath.Dir(noProbe), exeName("ffprobe"))); err != nil {
		t.Fatal(err)
	}
	in, err := Discover(context.Background(), Config{ExecDir: filepath.Dir(noProbe), LookPath: look})
	if err != nil || in.Source != SourcePath || !slices.Equal(in.Skipped, []Skip{{SourceBundled, SkipMissing}}) {
		t.Fatalf("no ffprobe: %v %v", err, in)
	}

	// A mixed pair of versions: "not_usable".
	mixed := install(t, filepath.Join(root, "b", "Stuarty"), "n9.0.2-x")
	if err := os.WriteFile(filepath.Join(filepath.Dir(mixed), "ffprobe.version"), []byte("n8.0-y"), 0o644); err != nil {
		t.Fatal(err)
	}
	in, err = Discover(context.Background(), Config{ExecDir: filepath.Dir(mixed), LookPath: look})
	if err != nil || in.Source != SourcePath || !slices.Equal(in.Skipped, []Skip{{SourceBundled, SkipNotUsable}}) {
		t.Fatalf("mixed pair: %v %v", err, in)
	}

	// No installed build at all is the normal case and is not a skip.
	in, err = Discover(context.Background(), Config{ExecDir: filepath.Join(root, "nothing"), LookPath: look})
	if err != nil || len(in.Skipped) != 0 {
		t.Fatalf("nothing installed: %v %v", err, in)
	}
}

// A caller that gave up is not "a candidate that did not answer": discovery stops, the PATH is not tried
// for it, and the answer is the context error, not E_FFMPEG_MISSING.
func TestDiscoverStopsWhenTheCallerStops(t *testing.T) {
	root := t.TempDir()
	installed := install(t, filepath.Join(root, "Programs", "Stuarty"), "n9.0.2-stuarty3")
	hang(t, installed)
	onPath := install(t, filepath.Join(root, "path"), "n9.1.0-newer")
	cfg := Config{
		ExecDir: filepath.Dir(installed), limitFor: limits(10 * time.Minute),
		LookPath: func(string) (string, error) { return onPath, nil },
	}

	ctx, cancel := context.WithCancel(context.Background())
	time.AfterFunc(300*time.Millisecond, cancel)
	in, err := Discover(ctx, cfg)
	if in != nil || !errors.Is(err, context.Canceled) {
		t.Fatalf("cancel: in = %v, err = %v", in, err)
	}
	var e *Error
	if errors.As(err, &e) {
		t.Errorf("a cancel was reported as %s", e.Code)
	}

	ctx, cancel = context.WithTimeout(context.Background(), 300*time.Millisecond)
	defer cancel()
	if _, err = Discover(ctx, cfg); !errors.Is(err, context.DeadlineExceeded) || errors.As(err, &e) {
		t.Fatalf("deadline of the caller: %v", err)
	}

	// The configured FFmpeg behaves the same.
	ctx, cancel2 := context.WithCancel(context.Background())
	cancel2()
	cfg.FFmpegPath = installed
	if _, err = Discover(ctx, cfg); !errors.Is(err, context.Canceled) || errors.As(err, &e) {
		t.Fatalf("configured, cancelled: %v", err)
	}
}

func TestDiscoverBundledLayouts(t *testing.T) {
	root := t.TempDir()
	exe := filepath.Join(root, "bin")
	install(t, filepath.Join(exe, "ffmpeg"), "n9.0.2-sub")
	in, err := Discover(context.Background(), Config{ExecDir: exe, LookPath: noPath})
	if err != nil || in.Info.Version != "n9.0.2-sub" {
		t.Fatalf("<exe>/ffmpeg/ffmpeg: %v", err)
	}

	root = t.TempDir()
	exe = filepath.Join(root, "bin")
	if err := os.MkdirAll(exe, 0o755); err != nil {
		t.Fatal(err)
	}
	install(t, filepath.Join(root, "libexec", "stuarty"), "n9.0.2-libexec")
	in, err = Discover(context.Background(), Config{ExecDir: exe, LookPath: noPath})
	if err != nil || in.Info.Version != "n9.0.2-libexec" {
		t.Fatalf("../libexec/stuarty: %v", err)
	}
}

func TestDiscoverConfiguredUnusableIsNotReplaced(t *testing.T) {
	root := t.TempDir()
	onPath := install(t, filepath.Join(root, "path"), "n9.0.2-path")
	bad := filepath.Join(root, "missing", exeName("ffmpeg"))
	_, err := Discover(
		context.Background(),
		Config{FFmpegPath: bad, LookPath: func(string) (string, error) { return onPath, nil }},
	)
	var e *Error
	if !errors.As(err, &e) || e.Code != CodeFFmpegMissing {
		t.Fatalf("error = %v, want E_FFMPEG_MISSING", err)
	}
	if e.Details["configured"] != true {
		t.Errorf("details = %v", e.Details)
	}
	if strings.Contains(e.Message+e.Hint, root) {
		t.Error("the message names a path")
	}
}

func TestDiscoverNothingFound(t *testing.T) {
	_, err := Discover(context.Background(), Config{ExecDir: t.TempDir(), LookPath: noPath})
	var e *Error
	if !errors.As(err, &e) || e.Code != CodeFFmpegMissing {
		t.Fatalf("error = %v", err)
	}
	want := "No usable FFmpeg was found (looked at: the configured path, next to the program, the PATH)."
	if e.Message != want {
		t.Errorf("message = %q", e.Message)
	}
	if !strings.Contains(e.Hint, "STUARTY_FFMPEG") || !strings.Contains(e.Hint, "doctor") {
		t.Errorf("hint = %q", e.Hint)
	}
	if got := e.Details["tried"].([]string); len(got) != 3 {
		t.Errorf("tried = %v", got)
	}
}

func TestDiscoverMixedPairAndRelativePath(t *testing.T) {
	root := t.TempDir()
	a := install(t, filepath.Join(root, "a"), "n9.0.2-a")
	b := install(t, filepath.Join(root, "b"), "n9.0.2-b")
	probeB := filepath.Join(filepath.Dir(b), exeName("ffprobe"))
	_ = b

	// An ffprobe the user chose is accepted whatever its version.
	in, err := Discover(context.Background(), Config{FFmpegPath: a, FFprobePath: probeB, LookPath: noPath})
	if err != nil || in.ProbeInfo.Version != "n9.0.2-b" {
		t.Fatalf("chosen ffprobe: %v", err)
	}

	// Next to ffmpeg, an ffprobe of another version is refused.
	if err := os.WriteFile(
		filepath.Join(filepath.Dir(a), "ffprobe.version"),
		[]byte("n9.0.2-other"),
		0o644,
	); err != nil {
		t.Fatal(err)
	}
	if _, err = Discover(context.Background(), Config{FFmpegPath: a, LookPath: noPath}); err == nil {
		t.Fatal("a mixed pair was accepted when only ffmpeg was configured")
	}
	if _, err = Discover(
		context.Background(),
		Config{LookPath: func(string) (string, error) { return a, nil }, ExecDir: t.TempDir()},
	); err == nil {
		t.Error("a mixed pair found on the PATH was accepted")
	}

	_, err = Discover(
		context.Background(),
		Config{LookPath: func(string) (string, error) { return "relative/ffmpeg", nil }, ExecDir: t.TempDir()},
	)
	if err == nil {
		t.Error("a relative PATH result was accepted")
	}
}

func TestParseVersion(t *testing.T) {
	lgpl := "ffmpeg version n9.0.2-39-g7adfbe40dc-20261031 Copyright (c) 2000-2026 the FFmpeg developers\r\nbuilt with gcc 16.2.0\r\n" +
		"configuration: --prefix=/ffbuild/prefix --enable-version3 --disable-libx264 --disable-libx265 --enable-libopenh264\r\nlibavutil 60. 8.100\r\n"
	v, ok := ParseVersion("ffmpeg", lgpl)
	if !ok || v.Version != "n9.0.2-39-g7adfbe40dc-20261031" || v.License != (License{"lgpl", true}) || v.Major != 9 ||
		len(v.Warnings) != 0 {
		t.Errorf("pinned build: %v %+v", ok, v)
	}

	cases := []struct {
		name, out string
		license   string
		warnings  []string
	}{
		{
			"gpl",
			"ffmpeg version 9.0.2-full_build-www.gyan.dev Copyright\nconfiguration: --enable-gpl --enable-version3 --enable-libx264",
			"gpl",
			nil,
		},
		{
			"nonfree",
			"ffmpeg version 7.1 Copyright\nconfiguration: --enable-gpl --enable-nonfree",
			"nonfree",
			[]string{"untested_ffmpeg_version"},
		},
		{
			"old",
			"ffmpeg version 6.1.1 Copyright\nconfiguration: --enable-gpl",
			"gpl",
			[]string{"untested_ffmpeg_version", "old_ffmpeg_version"},
		},
		{
			"master",
			"ffmpeg version N-128227-g4811625b5f Copyright\nconfiguration: --disable-gpl",
			"lgpl",
			[]string{"untested_ffmpeg_version"},
		},
		{"no configuration line", "ffmpeg version n9.0.2 Copyright", "lgpl", nil},
	}
	for _, c := range cases {
		v, ok := ParseVersion("ffmpeg", c.out)
		if !ok || v.License.Name != c.license || strings.Join(v.Warnings, ",") != strings.Join(c.warnings, ",") {
			t.Errorf("%s: %v %+v", c.name, ok, v)
		}
	}
	if _, ok := ParseVersion("ffmpeg", "ffprobe version 9.0"); ok {
		t.Error("an ffprobe banner passed as ffmpeg")
	}
	if _, ok := ParseVersion("ffmpeg", "hello"); ok {
		t.Error("garbage parsed")
	}
}
