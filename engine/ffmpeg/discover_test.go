package ffmpeg

import (
	"context"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"log/slog"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"syscall"
	"testing"
	"time"

	"github.com/AlexGalhardo/vukem/contrib/engine"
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

// patient is for a test that is not about speed. The copies are fresh executables that a busy machine can
// be slow to start, and one that misses the 15 s limit is passed over, which is what such a test must not
// depend on. The limit is raised for the test only, never in the product.
func patient(Source) time.Duration { return 10 * time.Minute }

// slowRun makes one "-version" run of a discovery too slow, counted from 1, and is patient with the others.
// The limit of that run is already over: no clock, no wait, no load.
func slowRun(n int) func(Source) time.Duration {
	run := 0
	return func(s Source) time.Duration {
		run++
		if run == n {
			return -time.Second
		}
		return patient(s)
	}
}

func TestDiscoverOrder(t *testing.T) {
	root := t.TempDir()
	configured := install(t, filepath.Join(root, "configured"), "n9.0.2-configured")
	bundled := install(t, filepath.Join(root, "exe"), "n9.0.2-bundled")
	onPath := install(t, filepath.Join(root, "path"), "n9.0.2-path")
	look := func(string) (string, error) { return onPath, nil }
	ctx := context.Background()

	in, err := Discover(
		ctx, Config{FFmpegPath: configured, ExecDir: filepath.Dir(bundled), LookPath: look, limitFor: patient},
	)
	if err != nil || in.Source != SourceConfigured || in.Info.Version != "n9.0.2-configured" {
		t.Fatalf("configured: %v %+v", err, in)
	}
	if filepath.Dir(in.FFprobe.Path()) != filepath.Dir(in.FFmpeg.Path()) {
		t.Error("ffprobe is not next to ffmpeg")
	}
	if !in.UserBuild {
		t.Error("a configured build belongs to the user")
	}

	in, err = Discover(ctx, Config{ExecDir: filepath.Dir(bundled), LookPath: look, limitFor: patient})
	if err != nil || in.Source != SourceBundled || in.Info.Version != "n9.0.2-bundled" || in.UserBuild {
		t.Fatalf("bundled: %v %+v", err, in)
	}

	in, err = Discover(ctx, Config{ExecDir: filepath.Join(root, "nothing"), LookPath: look, limitFor: patient})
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

	// The own build with its library runs ffmpeg a second time before ffprobe (SDD-011 8.4).
	src, err := os.ReadFile(filepath.Join("testdata", "builds", "own", "version.txt"))
	if err != nil {
		t.Fatal(err)
	}
	own := install(t, filepath.Join(root, "own"), string(src))
	m, archive, _ := fakeLibrary(t)
	tools := t.TempDir()
	if _, err := InstallOpenH264(
		context.Background(),
		InstallOpenH264Options{ToolsDir: tools, Manifest: m, Client: &countingClient{body: archive}},
	); err != nil {
		t.Fatal(err)
	}

	for _, c := range []struct {
		name, ffmpeg string
		run          int
	}{
		{"ffmpeg", installed, 1},
		{"ffprobe", installed, 2},
		{"ffmpeg of the own build", own, 1},
		{"the library of the own build", own, 2},
		{"ffprobe of the own build", own, 3},
	} {
		t.Run(c.name, func(t *testing.T) {
			var logs strings.Builder
			in, err := Discover(context.Background(), Config{
				ExecDir: filepath.Dir(c.ffmpeg), LookPath: func(string) (string, error) { return onPath, nil },
				ToolsDir: tools, OpenH264Manifest: m,
				limitFor: slowRun(c.run), Log: slog.New(slog.NewTextHandler(&logs, nil)),
			})
			if err != nil || in.Source != SourcePath {
				t.Fatalf("err = %v, in = %+v", err, in)
			}
			if want := []Skip{{SourceBundled, SkipTimeout}}; !slices.Equal(in.Skipped, want) {
				t.Errorf("skipped = %v, want %v", in.Skipped, want)
			}

			var said []string
			for l := range strings.Lines(logs.String()) {
				_, rest, _ := strings.Cut(strings.TrimSpace(l), " ")
				if strings.Contains(rest, "candidate skipped") {
					said = append(said, rest)
				}
			}
			// The whole line after its time: there is no room in it for a path or for a text of the tool.
			want := []string{`level=WARN msg="ffmpeg candidate skipped" source=bundled reason=timeout`}
			if !slices.Equal(said, want) {
				t.Errorf("the log says %q, want %q", said, want)
			}
		})
	}
}

// The same with a real child that never answers: the limit is short, nothing else depends on it, and the
// child is killed.
func TestDiscoverHangingChildTimesOut(t *testing.T) {
	root := t.TempDir()
	installed := install(t, filepath.Join(root, "Programs", "Stuarty"), "n9.0.2-stuarty3")
	hang(t, installed)

	_, err := Discover(context.Background(), Config{
		ExecDir: filepath.Dir(installed), LookPath: noPath,
		limitFor: func(Source) time.Duration { return 300 * time.Millisecond },
	})
	var e *Error
	if !errors.As(err, &e) || e.Code != CodeFFmpegMissing {
		t.Fatalf("err = %v, want E_FFMPEG_MISSING", err)
	}
	if want := []Skip{{SourceBundled, SkipTimeout}}; !slices.Equal(e.Skipped, want) {
		t.Errorf("skipped = %v, want %v", e.Skipped, want)
	}
	if got, want := fmt.Sprint(e.Details), "map[configured:false tried:[configured bundled path]]"; got != want {
		t.Errorf("details = %s, want %s", got, want)
	}
	if strings.Contains(e.Message+e.Hint, root) {
		t.Error("the error names a path")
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
	discover := func(execDir string) (*Installation, error) {
		return Discover(context.Background(), Config{
			ExecDir: execDir, LookPath: func(string) (string, error) { return onPath, nil }, limitFor: patient,
		})
	}

	// ffmpeg is there and its ffprobe is not: "missing".
	noProbe := install(t, filepath.Join(root, "a", "Stuarty"), "n9.0.2-x")
	probe := filepath.Join(filepath.Dir(noProbe), exeName("ffprobe"))
	if err := os.Remove(probe); err != nil {
		t.Fatal(err)
	}
	in, err := discover(filepath.Dir(noProbe))
	if err != nil || in.Source != SourcePath || !slices.Equal(in.Skipped, []Skip{{SourceBundled, SkipMissing}}) {
		t.Fatalf("no ffprobe: %v %v", err, in)
	}

	// Something with the name of ffprobe that is not a file: "not_usable".
	if err := os.Mkdir(probe, 0o755); err != nil {
		t.Fatal(err)
	}
	in, err = discover(filepath.Dir(noProbe))
	if err != nil || in.Source != SourcePath || !slices.Equal(in.Skipped, []Skip{{SourceBundled, SkipNotUsable}}) {
		t.Fatalf("ffprobe is a directory: %v %v", err, in)
	}

	// A mixed pair of versions: "not_usable".
	mixed := install(t, filepath.Join(root, "b", "Stuarty"), "n9.0.2-x")
	if err := os.WriteFile(filepath.Join(filepath.Dir(mixed), "ffprobe.version"), []byte("n8.0-y"), 0o644); err != nil {
		t.Fatal(err)
	}
	in, err = discover(filepath.Dir(mixed))
	if err != nil || in.Source != SourcePath || !slices.Equal(in.Skipped, []Skip{{SourceBundled, SkipNotUsable}}) {
		t.Fatalf("mixed pair: %v %v", err, in)
	}

	// No installed build at all is the normal case and is not a skip.
	in, err = discover(filepath.Join(root, "nothing"))
	if err != nil || len(in.Skipped) != 0 {
		t.Fatalf("nothing installed: %v %v", err, in)
	}

	// Neither is a directory where a layout has its file: outside Windows the folder of the second layout
	// always has the name of the file of the first one.
	second := filepath.Join(root, "c", "Stuarty")
	install(t, filepath.Join(second, "ffmpeg"), "n9.0.2-sub")
	if err := os.MkdirAll(filepath.Join(second, exeName("ffmpeg")), 0o755); err != nil {
		t.Fatal(err)
	}
	in, err = discover(second)
	if err != nil || in.Info.Version != "n9.0.2-sub" || len(in.Skipped) != 0 {
		t.Fatalf("second layout: %v %v", err, in)
	}

	// Nor the second layout under the file of the first one: one copy is one skip.
	if !absent(filepath.Join(onPath, exeName("ffmpeg"))) {
		t.Error("a path that goes through a file is not absent")
	}
}

// The engine answers ErrNotFound for every file it cannot stat, and a start can fail with "does not exist"
// for a file that is there (its loader is not): only a file that is not there is "missing".
func TestSkipReasonOfAnError(t *testing.T) {
	for _, c := range []struct {
		name string
		err  error
		want SkipReason
	}{
		{"no file", fmt.Errorf("%w: %w", engine.ErrNotFound, fs.ErrNotExist), SkipMissing},
		{"a path through a file", fmt.Errorf("%w: %w", engine.ErrNotFound, syscall.ENOTDIR), SkipMissing},
		{"a file that cannot be read", fmt.Errorf("%w: %w", engine.ErrNotFound, fs.ErrPermission), SkipNotUsable},
		{"a directory", fmt.Errorf("%w: is a directory", engine.ErrNotFound), SkipNotUsable},
		{"a missing loader", fmt.Errorf("%w: %w", engine.ErrRun, fs.ErrNotExist), SkipNotUsable},
		{"a slow tool", fmt.Errorf("%w: %w", errVersionTimeout, engine.ErrRun), SkipTimeout},
	} {
		if got, want := skipOf(SourcePath, c.err), (Skip{SourcePath, c.want}); got != want {
			t.Errorf("%s: %v, want %v", c.name, got, want)
		}
	}
}

// A caller that gave up is not "a candidate that did not answer": discovery stops, the PATH is not tried
// for it, and the answer is the context error, not E_FFMPEG_MISSING.
func TestDiscoverStopsWhenTheCallerStops(t *testing.T) {
	root := t.TempDir()
	installed := install(t, filepath.Join(root, "Programs", "Stuarty"), "n9.0.2-stuarty3")
	hang(t, installed)
	onPath := install(t, filepath.Join(root, "path"), "n9.1.0-newer")
	look := func(string) (string, error) { return onPath, nil }

	var logs strings.Builder
	check := func(name string, ctx context.Context, cfg Config, want error) {
		t.Helper()
		cfg.Log = slog.New(slog.NewTextHandler(&logs, &slog.HandlerOptions{Level: slog.LevelWarn}))
		in, err := Discover(ctx, cfg)
		var e *Error
		if in != nil || !errors.Is(err, want) || errors.As(err, &e) {
			t.Errorf("%s: in = %v, err = %v, want %v and no %s", name, in, err, want, CodeFFmpegMissing)
		}
		if logs.Len() != 0 {
			t.Errorf("%s: a candidate was blamed: %s", name, logs.String())
			logs.Reset()
		}
	}

	// A real child that never answers, and a caller that stops while it runs.
	waiting := Config{ExecDir: filepath.Dir(installed), LookPath: look, limitFor: patient}
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	time.AfterFunc(300*time.Millisecond, cancel)
	check("cancel", ctx, waiting, context.Canceled)

	late, cancelLate := context.WithTimeout(context.Background(), 300*time.Millisecond)
	defer cancelLate()
	check("deadline of the caller", late, waiting, context.DeadlineExceeded)

	// Stopped between the start of discovery and the run, for a candidate that is found and for the
	// configured one: the hook runs right before the tool does.
	for _, configured := range []string{"", installed} {
		ctx, cancel := context.WithCancel(context.Background())
		check("cancel before the run, configured "+configured, ctx, Config{
			FFmpegPath: configured, ExecDir: filepath.Dir(installed), LookPath: look,
			limitFor: func(s Source) time.Duration {
				cancel()
				return patient(s)
			},
		}, context.Canceled)
	}

	// Already stopped, even when there is nothing to try.
	check("cancelled before, nothing to try", ctx, Config{LookPath: noPath}, context.Canceled)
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
