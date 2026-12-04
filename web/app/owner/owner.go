// Package owner is the process that owns a workspace (SDD-005 section 6.3): it
// takes the lock, opens the store, builds the Service with its media, exporter
// and queue, and hands the HTTP adapter its dependencies. cmd/app runs it for
// `stuarty serve`; it holds no rule about timelines or jobs, which are
// service/.
package owner

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"sync/atomic"
	"time"

	accountrules "github.com/AlexGalhardo/stuarty/core/account"
	"github.com/AlexGalhardo/stuarty/core/chat"
	"github.com/AlexGalhardo/stuarty/core/command"
	"github.com/AlexGalhardo/stuarty/core/lint"
	"github.com/AlexGalhardo/stuarty/core/timeline"
	"github.com/AlexGalhardo/stuarty/engine/cache"
	"github.com/AlexGalhardo/stuarty/engine/export"
	"github.com/AlexGalhardo/stuarty/engine/ffmpeg"
	"github.com/AlexGalhardo/stuarty/engine/frame"
	enginestore "github.com/AlexGalhardo/stuarty/engine/store"
	"github.com/AlexGalhardo/stuarty/internal/ffmpegpins"
	"github.com/AlexGalhardo/stuarty/service"
	"github.com/AlexGalhardo/stuarty/service/account"
	"github.com/AlexGalhardo/stuarty/service/agenthost"
	"github.com/AlexGalhardo/stuarty/service/config"
	"github.com/AlexGalhardo/stuarty/service/connections"
	"github.com/AlexGalhardo/stuarty/service/exporter"
	"github.com/AlexGalhardo/stuarty/service/pathguard"
	"github.com/AlexGalhardo/stuarty/service/vault"
	"github.com/AlexGalhardo/stuarty/service/workspace"
	"github.com/AlexGalhardo/stuarty/web/app/agentdocs"
	"github.com/AlexGalhardo/stuarty/web/app/auth"
	"github.com/AlexGalhardo/stuarty/web/app/events"
	httpapi "github.com/AlexGalhardo/stuarty/web/app/http"
	"github.com/AlexGalhardo/stuarty/web/app/http/middleware"
	"github.com/AlexGalhardo/stuarty/web/app/jobs"
	"github.com/AlexGalhardo/stuarty/web/app/mcp"
	"github.com/AlexGalhardo/stuarty/web/app/store"
	"github.com/AlexGalhardo/stuarty/web/resources/skills"

	vukem "github.com/AlexGalhardo/vukem"
	"github.com/AlexGalhardo/vukem/queue"
	"github.com/AlexGalhardo/vukem/ratelimit"
)

// Config is how the owner is started.
type Config struct {
	// Getenv defaults to os.Getenv.
	Getenv func(string) string
	// Version is written to runtime.json.
	Version string
	// Log receives start-up warnings; slog.Default when nil.
	Log *slog.Logger
	// Now defaults to time.Now.
	Now func() time.Time
	// OnEvent also delivers committed service events to an in-process client.
	OnEvent func(service.Event)
	// Session is a workspace that workspace.Open already locked for this
	// process (a command that became the owner); the owner then uses its
	// directory and lock instead of taking them, and Close releases the lock.
	Session *workspace.Session
	// Resolved is the configuration that config.Validate accepted; its zero
	// value is the mode named by STUARTY_MODE with no network facts (the
	// commands, which never serve).
	Resolved config.Resolved
	// Telemetry builds the OpenTelemetry provider; it is called only when
	// OTEL_EXPORTER_OTLP_ENDPOINT is set. Nil builds none.
	Telemetry Telemetry
	// Inline runs the jobs inside the call that starts them (queue.Sync) and
	// starts no start-up recovery: a command is not a server, and the next
	// serve recovers what a dead owner left running.
	Inline bool
}

// ErrAccountInNetworkMode refuses to open, in network mode, a workspace whose fields are sealed by a local account
// (ADR-0052 item 6).
var ErrAccountInNetworkMode = errors.New(
	"this workspace has a local account and its content is encrypted: network mode cannot open it; " +
		"start it in local mode",
)

// idleCheckEvery is how often the idle lock of the account is looked at.
const idleCheckEvery = 10 * time.Second

// ShutdownTimeout is how long the workers wait for running jobs before they
// are interrupted and requeued (SDD-005 section 6.3 step 6).
const ShutdownTimeout = 15 * time.Second

// Owner holds a workspace.
type Owner struct {
	Dir     workspace.Dir
	Store   *store.Store
	Service service.Service
	Runner  service.JobRunner
	// capture is the screen capture of this process, or the reason there is none (SDD-025).
	capture captureSetup
	// Account is the local account of the workspace (ADR-0052); nil in network mode, which has its own users.
	Account *account.Manager
	gate    service.Gate
	vault   *vault.Vault
	// legacyKeys is the provider the environment, the file or the keychain named: it opens a vault that exists
	// before the account does (ADR-0052).
	legacyKeys vault.KeyProvider
	// accountFault is the seam of a test: it may fail a stage of the creation of the account.
	accountFault func(stage string) error
	// migrateWith is the seam of a test: the chain that migrates a document, in place of timeline.Migrate.
	migrateWith func(timeline.RawDoc) (timeline.RawDoc, error)
	log         *slog.Logger
	Queue       *queue.Queue
	Token       string
	// runtimeSecret is the per-run secret of network mode, the key of its handshake.
	runtimeSecret string
	Events        *events.Events
	// Agents hosts the agent a user installed, for the chat panel (SDD-017); nil in a process that only
	// runs a command.
	Agents *agenthost.Host
	// mcpURL is the address of this server's own MCP endpoint, as the hosted agent reaches it; empty until the
	// listener is bound.
	mcpURL atomic.Value
	appURL string
	// agentTokens is the registry of the session tokens of the hosted agent.
	agentTokens *agenthost.Tokens
	deps        *httpapi.Deps
	lock        *workspace.Lock
	limits      service.Limits
	child       service.ChildPolicy
	// webp is the WebP encoder of the image export; nil when FFmpeg is missing.
	webp export.WebPEncoder
	// soundRunner runs the FFmpeg of the Sound Editor; nil when FFmpeg is missing.
	soundRunner *ffmpeg.Runner
	// gpuRenderer is the GPU renderer request and the stuarty-render found for it.
	gpuRenderer service.GPURenderer
	version     string
	now         func() time.Time
	announce    bool
	mode        string
	network     *httpapi.Network
	netAuth     *auth.Network
	// localKeys is the credential side of the API keys of local mode; nil in network mode.
	localKeys *auth.LocalKeys

	telemetry vukem.Provider
}

// lateRunner lets the queue handlers exist before the Service that they call.
type lateRunner struct{ service.JobRunner }

// Open takes the workspace (steps 1 to 4 of SDD-005 section 6.3) and builds the
// Service. It fails with E_WORKSPACE_LOCKED when another process owns it.
func Open(ctx context.Context, cfg Config) (*Owner, error) {
	if cfg.Getenv == nil {
		cfg.Getenv = os.Getenv
	}

	if err := refuseTestAddresses(cfg.Getenv); err != nil {
		return nil, err
	}

	if cfg.Log == nil {
		cfg.Log = slog.Default()

		// A command prints what it was asked for and nothing else (SDD-003 section 5.1).
		if cfg.Inline {
			cfg.Log = slog.New(slog.DiscardHandler)
		}
	}

	if cfg.Now == nil {
		cfg.Now = time.Now
	}

	if cfg.Resolved.Mode == "" {
		cfg.Resolved.Mode = config.ModeOf(cfg.Getenv)
	}

	if cfg.Version == "" {
		cfg.Version = agentdocs.Version
	}

	o := &Owner{version: cfg.Version, now: cfg.Now, mode: cfg.Resolved.Mode, log: cfg.Log}

	if err := o.take(cfg); err != nil {
		return nil, err
	}

	o.startTelemetry(cfg)

	if err := o.build(ctx, cfg); err != nil {
		_ = o.Close()

		return nil, StartupError(err)
	}

	return o, nil
}

// setupAccount makes the account of a local workspace, the gate of the Service and the sealer of the store;
// network mode has none of them (ADR-0052).
func (o *Owner) setupAccount(ctx context.Context, st *store.Store, now func() time.Time) error {
	if o.mode == config.ModeNetwork {
		// Network mode holds no key: it would show the sealed values as text and write clear text over them.
		switch _, err := st.Accounts().Get(ctx); {
		case err == nil:
			return ErrAccountInNetworkMode
		case errors.Is(err, account.ErrNoAccount):
			return nil
		default:
			return err
		}
	}

	o.Account = account.NewManager(account.Options{Store: st.Accounts(), Now: now})

	if err := o.Account.Load(ctx); err != nil {
		return err
	}

	st.SetSealer(o.Account.Sealer())
	o.gate = o.Account

	return o.recoverAccountBackup(ctx)
}

// accountApply is the creation of the account for the HTTP adapter; none in network mode.
func (o *Owner) accountApply() account.Apply {
	if o.Account == nil {
		return nil
	}

	return o.createAccount
}

// CreateLocalAccount applies the same account creation and workspace sealing
// transaction as the web adapter. Only local person-facing adapters may call it.
func (o *Owner) CreateLocalAccount(ctx context.Context, input accountrules.Input) (string, error) {
	if o.Account == nil {
		return "", account.ErrNoAccount
	}
	return o.Account.Create(ctx, input, o.accountApply())
}

func composeEventPublisher(primary, secondary func(service.Event)) func(service.Event) {
	if secondary == nil {
		return primary
	}
	return func(ev service.Event) {
		if primary != nil {
			primary(ev)
		}
		secondary(ev)
	}
}

// take is steps 1 and 2 of SDD-005 section 6.3, or the session that a command
// already holds.
func (o *Owner) take(cfg Config) error {
	if s := cfg.Session; s != nil {
		o.Dir, o.lock = s.Dir, s.Lock

		return o.Dir.EnsureLayout()
	}

	dir, err := workspace.Resolve(cfg.Getenv)
	if err != nil {
		return StartupError(err)
	}

	if err := dir.EnsureLayout(); err != nil {
		return err
	}

	lock, err := dir.TryLock()
	if errors.Is(err, workspace.ErrLocked) {
		return dir.LockedError()
	}

	if err != nil {
		return err
	}

	o.Dir, o.lock = dir, lock

	return nil
}

func (o *Owner) build(ctx context.Context, cfg Config) error {
	if err := o.Dir.RemoveRuntime(); err != nil {
		return err
	}

	st, err := store.Open(ctx, o.Dir, store.Options{SchemaVersion: timeline.CurrentSchemaVersion})
	if err != nil {
		return err
	}

	o.Store = st

	// A local workspace has an account (ADR-0052): while it exists and nobody is signed in, the Service is
	// closed. Network mode has its own users and no account.
	if err := o.setupAccount(ctx, st, cfg.Now); err != nil {
		return err
	}

	// Step 5 of the start-up order (SDD-005 section 7), and the sealing of an earlier account: at the start, or at
	// the unlock when the documents are sealed and no key is in memory yet.
	if err := o.documentsAtStart(ctx, cfg); err != nil {
		return err
	}

	if err := o.authSetup(ctx, cfg); err != nil {
		return err
	}

	limits, err := limitsFromEnv(cfg.Getenv, o.mode == config.ModeNetwork)
	if err != nil {
		return err
	}

	o.limits = limits.WithDefaults()

	media, exp, err := o.media(ctx, cfg)
	if err != nil {
		return err
	}

	model := cfg.Getenv("STUARTY_WHISPER_MODEL")

	explicit := model != ""
	if !explicit {
		model = "small"
	}

	tools, transcriber, err := o.tools(model, explicit)
	if err != nil {
		return err
	}

	if wp, ok := transcriber.(*whisperProvider); ok {
		wp.ffmpeg = media.Runner
	}

	if transcriber, err = pickTranscriber(cfg.Getenv, o.mode, transcriber, media.Runner); err != nil {
		return err
	}

	var driver queue.Driver = queue.Sync{}

	if !cfg.Inline {
		if driver, err = queue.NewDatabase(st.DB(), store.QueueOptions); err != nil {
			return err
		}
	}

	late := &lateRunner{}

	if o.Queue, err = jobs.NewQueue(driver, late); err != nil {
		return err
	}

	// A command has no subscribers: nothing reads its events.
	var publish func(service.Event)

	if !cfg.Inline {
		o.Events = events.New(st, events.Options{Log: cfg.Log, RedactPaths: o.mode == config.ModeNetwork})
		publish = o.Events.Publish

		// The agent a user installed, hosted in the chat panel (SDD-017). A command has no panel and
		// hosts none.
		o.appURL = cfg.Resolved.AppURL
		o.agentTokens = agenthost.NewTokens(cfg.Now)
		o.Agents = agenthost.New(agenthost.Options{
			Store: st.Chat(), Tokens: o.agentTokens, MCPURL: o.MCPURL, Workspace: string(o.Dir), Now: cfg.Now,
			Version: o.version, Log: cfg.Log, OnRequestChange: o.Events.PublishInbox,
		})

		// A session whose tools would all answer E_LOCKED ends when the studio locks, and its transcript is
		// saved first, while the key that seals it is still in memory (epic 57 review).
		if o.Account != nil {
			o.Account.BeforeLock(func() { o.Agents.EndAll(chat.EndLocked) })
		}
	}

	publish = composeEventPublisher(publish, cfg.OnEvent)

	rates, err := rateLimitsFromEnv(cfg.Getenv, o.mode == config.ModeNetwork)
	if err != nil {
		return err
	}

	out, err := o.outbound(cfg.Getenv, st, cfg.Now)
	if err != nil {
		return err
	}

	heavy := rates.Heavy
	if heavy <= 0 {
		heavy = service.HeavyPerMinute
	}

	recMax, err := o.captureLimits(cfg)
	if err != nil {
		return err
	}

	// The files of the library and the lock and unlock of the content follow the account (ADR-0053); a workspace
	// with no account manager (network mode) has neither.
	var (
		libFiles  account.FileSealer
		lifecycle service.Lifecycle
	)

	if o.Account != nil {
		libFiles, lifecycle = o.Account.Files(), o.Account
	}

	o.Service, err = service.New(service.Options{
		Gate:                o.gate,
		Files:               libFiles,
		Lifecycle:           lifecycle,
		Keys:                o.keyStore(),
		Connections:         out.conns,
		Providers:           out.provs,
		Social:              out.socials,
		HeavyPerMinute:      heavy,
		SignIns:             out.signInSet,
		Agents:              o.Agents,
		Capture:             o.capture.capturer,
		CaptureReason:       o.capture.reason,
		RecordingMaxSeconds: recMax,
		WebP:                o.webp,
		SoundRunner:         o.soundRunner,
		Heavy:               middleware.ServiceLimiter{L: ratelimit.NewMemory(heavy, time.Minute)},
		Store:               st,
		Registry:            command.Default(),
		Now:                 cfg.Now,
		Workspace:           string(o.Dir),
		Media:               media,
		Exporter:            exp,
		Enqueue:             jobs.Dispatcher{Queue: o.Queue},
		Limits:              limits,
		Publish:             publish,
		Version:             o.version,
		BuiltInSkills:       skills.FS(),
		Transcriber:         transcriber,
		Tools:               tools,
		Log:                 cfg.Log,
		Lint:                lint.Env{Measurer: lintMeasurer{workspace: string(o.Dir)}},
		Doctor: service.DoctorOptions{
			Mode: o.mode, StartedAt: o.now().UTC(), Child: o.child, FFmpegPins: ffmpegpins.Current(),
			GPURenderer: o.gpuRenderer,
			Integrity: func(ctx context.Context) (string, error) {
				var out string
				err := st.DB().QueryRowContext(ctx, "PRAGMA integrity_check").Scan(&out)

				return out, err
			},
		},
	})
	if err != nil {
		return err
	}

	var ok bool
	if o.Runner, ok = service.RunnerOf(o.Service); !ok {
		return errors.New("owner: the service has no job runner")
	}

	late.JobRunner = o.Runner

	// Read once and removed from the environment, so ffmpeg and the helper never inherit it. It stays
	// in memory and on no disk or log (SDD-007 section 5.3).
	launcherSecret := cfg.Getenv(auth.EnvLauncherSecret)
	if launcherSecret != "" {
		_ = os.Unsetenv(auth.EnvLauncherSecret)
	}

	o.deps = &httpapi.Deps{
		Service: o.Service, Registry: command.Default(), Workspace: o.Dir, Token: o.Token,
		RuntimeSecret: o.runtimeSecret, LauncherSecret: launcherSecret,
		Sessions: auth.NewSessions(cfg.Now), Launch: auth.NewLaunch(cfg.Now), Now: cfg.Now,
		Events: o.Events, Version: o.version, Network: o.network, Auth: o.netAuth, RateLimits: rates,
		Chat: o.chatStreams(), AgentTokens: o.agentLookup(), Account: o.Account, AccountApply: o.accountApply(),
	}
	o.deps.LocalKeys = o.localKeys // the keys of local mode (SDD-007 section 3.11); nil in network mode

	if o.deps.MCP, err = mcp.Handler(o.Service, mcp.Options{Version: o.version}); err != nil {
		return err
	}

	// The library of a new workspace holds the starter templates; later starts add nothing. The templates are
	// documents: with an account they are sealed, so a locked start seeds them at the unlock (ADR-0053 item 6).
	if serr := o.seedAtStart(ctx, cfg, st); serr != nil {
		return serr
	}

	if cfg.Inline {
		return nil
	}

	return o.recoverStartup(ctx, cfg)
}

// recoverStartup is steps 7 and 8 of the start-up order: what a dead owner left running, and what an
// interrupted emptying left behind.
func (o *Owner) recoverStartup(ctx context.Context, cfg Config) error {
	// Jobs found running belong to an owner that is gone (SDD-005 section 14.5).
	if err := o.Runner.Recover(ctx); err != nil {
		return err
	}

	// Step 8 of the start-up order: what an interrupted emptying left behind.
	if sw, ok := service.SweeperOf(o.Service); ok {
		res, serr := sw.Sweep(ctx)
		if serr != nil {
			cfg.Log.WarnContext(ctx, "orphan sweep failed", "error", serr)
		} else if res != (service.SweepResult{}) {
			cfg.Log.InfoContext(ctx, "orphan sweep", "store", res.StoreFiles, "artifacts", res.ArtifactDirs,
				"exports", res.ExportDirs, "frames", res.FrameDirs, "incoming", res.IncomingFiles)
		}
	}

	return nil
}

// authSetup is the credential side of the mode. Network mode has no local token
// and creates no token file (SDD-007 section 4); a command that is not a server
// builds no guard.
func (o *Owner) authSetup(ctx context.Context, cfg Config) error {
	if o.mode != config.ModeNetwork {
		var err error

		o.Token, err = o.Dir.EnsureToken()

		return err
	}

	if cfg.Inline {
		return nil
	}

	var err error

	if cfg.Resolved.AppURL == "" {
		return errors.New("owner: network mode runs only through `stuarty serve`, which validates the " +
			"configuration; unset STUARTY_MODE for any other command")
	}

	// Written before runtime.json: a command that finds the owner must find the secret too.
	if o.runtimeSecret, err = o.Dir.NewRuntimeSecret(); err != nil {
		return err
	}

	if o.network, err = httpapi.NewNetwork(cfg.Resolved, cfg.Log); err != nil {
		return err
	}

	o.netAuth, err = auth.NewNetwork(o.Store.DB(), auth.NetworkOptions{
		PlainHTTP: cfg.Resolved.LoopbackHTTP, Now: cfg.Now, Log: cfg.Log,
	})
	if err != nil {
		return err
	}

	o.netAuth.OnUserRevoked = func(uid string) {
		if o.Agents != nil {
			o.Agents.EndByOwner(uid, chat.EndLocked)
		}
	}

	return auth.BootstrapAdmin(ctx, o.netAuth.Users, cfg.Getenv, cfg.Log)
}

// media builds the media side of the Service. A missing FFmpeg or ffprobe is not a
// start failure: the editor still edits, and an import or an export answers with the
// error of the missing tool. The error is kept on Media so a job returns it instead
// of panicking on a nil runner.
func (o *Owner) media(ctx context.Context, cfg Config) (service.Media, service.Exporter, error) {
	roots := splitList(cfg.Getenv("STUARTY_IMPORT_ROOTS"))

	guard, err := pathguard.New(pathguard.Config{Roots: roots, Workspace: string(o.Dir)})
	if err != nil {
		return service.Media{}, nil, err
	}

	media := service.Media{Content: enginestore.New(string(o.Dir)), Guard: guard}

	fc := ffmpeg.Config{
		FFmpegPath: cfg.Getenv("STUARTY_FFMPEG"), FFprobePath: cfg.Getenv("STUARTY_FFPROBE"), Log: cfg.Log,
		ToolsDir: filepath.Join(string(o.Dir), "tools"),
	}
	if self, err := os.Executable(); err == nil {
		fc.ExecDir = filepath.Dir(self)
	}

	in, err := ffmpeg.Discover(ctx, fc)
	if _, missing := errors.AsType[*ffmpeg.Error](err); err != nil && !missing {
		// The caller stopped during the start, which says nothing about FFmpeg. Kept on Media it would
		// answer every later import and export as cancelled, so the start ends instead.
		return service.Media{}, nil, fmt.Errorf("owner: %w", err)
	}

	if err != nil {
		cfg.Log.WarnContext(ctx, "FFmpeg was not found: import and export are unavailable", "error", err)
		media.FFmpegMissing = err

		return media, nil, nil
	}

	child, err := newChildRunners(
		ctx, in, string(o.Dir), cfg.Getenv("STUARTY_SANDBOX"), o.limits.MaxExportBytes,
	)
	if err != nil {
		return service.Media{}, nil, err
	}

	o.child = child.Policy

	capRunner := child.ExportHardware
	if capRunner == nil {
		capRunner = child.Export
	}

	o.capture = o.buildCapture(
		cfg, in, capRunner,
		ffmpeg.DetectOptions{Forced: cfg.Getenv("STUARTY_ENCODER"), AllowUserX264: false}, fc.ExecDir,
	)
	o.webp = export.FFmpegWebP{Runner: child.Export, MaxBytes: o.limits.MaxExportBytes}
	o.soundRunner = child.Export
	runner := child.Ingest
	media.Runner = runner

	maxCache, err := cacheLimit(cfg.Getenv, o.mode == config.ModeNetwork)
	if err != nil {
		return service.Media{}, nil, err
	}

	frames, err := cache.Open(string(o.Dir), maxCache)
	if err != nil {
		return service.Media{}, nil, err
	}

	media.Frames = &frame.Frames{
		Runner:       child.Frame,
		ArtifactsDir: filepath.Join(string(o.Dir), "artifacts"),
		Cache:        frames,
	}

	allowX264, _ := strconv.ParseBool(cfg.Getenv("STUARTY_ALLOW_USER_X264"))

	pixelRenderer, err := export.ParsePixelRenderer(cfg.Getenv("STUARTY_EXPORT_RENDERER"))
	if err != nil {
		return service.Media{}, nil, fmt.Errorf("owner: STUARTY_EXPORT_RENDERER: %w", err)
	}

	o.gpuRenderer = service.GPURenderer{Requested: pixelRenderer == export.PixelRendererGPU}
	o.gpuRenderer.Host = gpuHostForRenderer(string(pixelRenderer), fc.ExecDir)

	return media, exporter.New(exporter.Config{
		Runner: child.Export, HardwareRunner: child.ExportHardware, Workspace: string(o.Dir),
		Encoder:       ffmpeg.DetectOptions{Forced: cfg.Getenv("STUARTY_ENCODER"), AllowUserX264: allowX264},
		Lint:          lint.Env{Measurer: lintMeasurer{workspace: string(o.Dir)}},
		PixelRenderer: pixelRenderer,
		GPUHost:       o.gpuRenderer.Host,
	}), nil
}

// Deps is what the HTTP adapter needs; pass it to bootstrap.NewWith.
func (o *Owner) Deps() *httpapi.Deps { return o.deps }

// Announce writes runtime.json once the listener is bound (SDD-005 section
// 6.3 step 5): from then on a command finds this process and talks to it.
func (o *Owner) Announce(addr string) error {
	o.announce = true
	o.mcpURL.Store(mcpURLFor(addr))

	return o.Dir.WriteRuntime(workspace.Runtime{
		Schema: 1, PID: os.Getpid(), Addr: addr, Mode: o.mode, StartedAt: o.now().UTC(),
		Version: o.version,
	})
}

// Work runs the queue workers until ctx ends. Jobs still running when the
// timeout passes are interrupted; the service requeues them (SDD-005 section
// 14.5), so none is lost to a shutdown. The publication scheduler runs beside them for as long as the server
// does (SDD-020 section 27); keeping it alive with the window closed is the desktop service of epic 21.
func (o *Owner) Work(ctx context.Context) error {
	if o.Account != nil {
		// The idle lock (SDD-007 section 3.9 item 4) is checked on a short timer.
		go func() {
			tick := time.NewTicker(idleCheckEvery)
			defer tick.Stop()

			for {
				select {
				case <-ctx.Done():
					return
				case <-tick.C:
					o.Account.Tick()
					// What the function of the sign-in did not hand to the queue.
					service.WakeWaitingJobs(o.Service)
				}
			}
		}()
	}

	if sched, ok := service.SchedulerOf(o.Service); ok {
		done := make(chan struct{})

		go func() {
			defer close(done)

			_ = sched.Run(ctx)
		}()

		defer func() { <-done }()
	}

	// The outbound webhooks (SDD-022) are sent on a worker of their own, never in a request.
	if hooks, ok := service.WebhookDispatcherOf(o.Service); ok {
		done := make(chan struct{})

		go func() {
			defer close(done)

			_ = hooks.Run(ctx)
		}()

		defer func() { <-done }()
	}

	return work(ctx, o.Queue, o.workOptions())
}

// work runs a set of workers for each of the options until ctx ends. When one set ends with an error, the others are
// stopped too.
func work(ctx context.Context, q *queue.Queue, sets []queue.WorkOptions) error {
	ctx, stop := context.WithCancel(ctx)
	defer stop()

	ended := make(chan error, len(sets))

	for i := range sets {
		go func() { ended <- q.Work(ctx, sets[i]) }()
	}

	var errs []error

	for range sets {
		if err := <-ended; err != nil && !errors.Is(err, context.Canceled) {
			errs = append(errs, err)

			stop()
		}
	}

	return errors.Join(errs...)
}

// workOptions are the workers of the queues (SDD-005 section 14.1), in two sets that share nothing: the jobs that wait
// at a provider for up to 30 minutes have workers of their own, so neither set can keep the other from running, however
// many jobs wait (section 14.9). The polls of the first set are frequent because a person waits for a short job.
func (o *Owner) workOptions() []queue.WorkOptions {
	return []queue.WorkOptions{
		{
			Queues:      []string{jobs.QueueIngest, jobs.QueueExport, jobs.QueueDefault},
			Concurrency: o.limits.MaxIngests + o.limits.MaxExports + 2,
			Limits:      map[string]int{jobs.QueueIngest: o.limits.MaxIngests, jobs.QueueExport: o.limits.MaxExports},
			Sleep:       100 * time.Millisecond,
			StopTimeout: ShutdownTimeout,
		},
		{
			Queues:      []string{jobs.QueueGenerate},
			Concurrency: jobs.MaxGenerations,
			Sleep:       time.Second,
			StopTimeout: ShutdownTimeout,
		},
	}
}

// Close is the last step of a graceful shutdown: the runtime file, the
// database (checkpointed by its close) and the lock, in that order.
func (o *Owner) Close() error {
	var errs []error

	if o.Events != nil {
		o.Events.Close() // ends the open streams at once
	}

	// A recording in progress is ended gracefully, so its file is complete (SDD-025 section 10).
	service.ShutdownRecordings(o.Service)

	// No agent process is left behind: every tree is killed before the store closes (SDD-017 section 4).
	if o.Agents != nil {
		o.Agents.Shutdown()
	}

	// The keys of the account are wiped before anything else of the process goes (SDD-007 section 3.9).
	if o.Account != nil {
		o.Account.Close()
	}

	if o.announce || o.runtimeSecret != "" {
		errs = append(errs, o.Dir.RemoveRuntime())
	}

	if o.Store != nil {
		errs = append(errs, o.Store.Close())
	}

	if o.lock != nil {
		errs = append(errs, o.lock.Release())
	}

	return errors.Join(errs...)
}

func cacheLimit(getenv func(string) string, network bool) (int64, error) {
	const name = "STUARTY_CACHE_MAX_BYTES"

	raw := getenv(name)

	use, err := config.CheckLimit(name, raw, network)
	if err != nil {
		return 0, fmt.Errorf("owner: %w", err)
	}

	if !use {
		return 0, nil
	}

	v, err := strconv.ParseInt(strings.TrimSpace(raw), 10, 64)
	if err != nil {
		return 0, fmt.Errorf("owner: invalid limit: %s=%q must be a whole number", name, raw)
	}

	return v, nil
}

func splitList(s string) []string {
	var out []string

	for p := range strings.SplitSeq(s, string(os.PathListSeparator)) {
		if p = strings.TrimSpace(p); p != "" {
			out = append(out, p)
		}
	}

	return out
}

// limitsFromEnv reads the ceilings of SDD-007 section 9.1. A value that is not
// a number refuses the start rather than being ignored. Zero or a negative
// number means the default in local mode and refuses the start in network mode
// ("invalid limit", naming the variable).
func limitsFromEnv(getenv func(string) string, network bool) (service.Limits, error) {
	var l service.Limits

	for _, f := range []struct {
		name string
		set  func(int64)
	}{
		{"STUARTY_MAX_IMPORT_BYTES", func(v int64) { l.MaxImportBytes = v }},
		{"STUARTY_MIN_FREE_BYTES", func(v int64) { l.MinFreeBytes = v }},
		{"STUARTY_MAX_INGESTS", func(v int64) { l.MaxIngests = int(v) }},
		{"STUARTY_MAX_EXPORTS", func(v int64) { l.MaxExports = int(v) }},
		{"STUARTY_MAX_EXPORTS_PER_KEY", func(v int64) { l.MaxExportsPerActor = int(v) }},
		{"STUARTY_MAX_TRANSCRIBES", func(v int64) { l.MaxTranscribes = int(v) }},
		{"STUARTY_MAX_TRANSCRIBES_PER_KEY", func(v int64) { l.MaxTranscribesPerActor = int(v) }},
		{"STUARTY_MAX_TRANSCRIBE_SECONDS", func(v int64) { l.MaxTranscribeSeconds = v }},
		{"STUARTY_MAX_EXPORT_BYTES", func(v int64) { l.MaxExportBytes = v }},
		{"STUARTY_MAX_IMPORT_PIXELS", func(v int64) { l.Ceilings.MaxPixels = v }},
	} {
		raw := getenv(f.name)

		use, err := config.CheckLimit(f.name, raw, network)
		if err != nil {
			return service.Limits{}, fmt.Errorf("owner: %w", err)
		}

		if !use {
			continue
		}

		v, err := strconv.ParseInt(strings.TrimSpace(raw), 10, 64)
		if err != nil {
			return service.Limits{}, fmt.Errorf("owner: invalid limit: %s=%q must be a whole number", f.name, raw)
		}

		f.set(v)
	}

	const seconds = "STUARTY_MAX_IMPORT_SECONDS"

	raw := getenv(seconds)

	use, err := config.CheckLimit(seconds, raw, network)
	if err != nil {
		return service.Limits{}, fmt.Errorf("owner: %w", err)
	}

	if use {
		l.Ceilings.MaxSeconds, _ = strconv.ParseFloat(strings.TrimSpace(raw), 64)
	}

	return l, nil
}

// rateLimitsFromEnv reads the per-credential limits (SDD-007 section 4.4); an
// unset value, or a non-positive one in local mode, is the default.
func rateLimitsFromEnv(getenv func(string) string, network bool) (httpapi.RateLimits, error) {
	var r httpapi.RateLimits

	for _, f := range []struct {
		name string
		set  func(int)
	}{
		{"STUARTY_RATE_LIMIT_PER_MINUTE", func(v int) { r.PerCredential = v }},
		{"STUARTY_RATE_LIMIT_SESSION_PER_MINUTE", func(v int) { r.PerSession = v }},
		{"STUARTY_RATE_LIMIT_HEAVY_PER_MINUTE", func(v int) { r.Heavy = v }},
	} {
		raw := getenv(f.name)

		use, err := config.CheckLimit(f.name, raw, network)
		if err != nil {
			return httpapi.RateLimits{}, fmt.Errorf("owner: %w", err)
		}

		if !use {
			continue
		}

		v, err := strconv.Atoi(strings.TrimSpace(raw))
		if err != nil {
			return httpapi.RateLimits{}, fmt.Errorf("owner: %s: %w", f.name, err)
		}

		f.set(v)
	}

	return r, nil
}

// connections builds the registry of connections over the vault of the workspace. The master key
// comes from the environment, a file or the operating system keychain (SDD-014 section 4). It is
// read once and removed from the environment, so no child process inherits it. A key named twice
// stops the start. A key that is absent or is not a key does not: the vault is created with the first
// credential, and until then `doctor` reports the key (the check `vault`) and a credential answers
// E_VAULT_LOCKED, so the command that would diagnose the problem can still run (VV-269).
func (o *Owner) connections(
	getenv func(string) string, st service.Store, now func() time.Time,
) (*connections.Manager, error) {
	keys, err := vault.Resolve(vault.ConfigFromEnv(getenv, string(o.Dir)))
	if err != nil {
		return nil, err
	}

	for _, name := range []string{vault.EnvMasterKey, vault.EnvMasterKeyFile} {
		if getenv(name) != "" {
			_ = os.Unsetenv(name)
		}
	}

	// With an account the vault master key is the one wrapped by the data key (ADR-0052); the key of the
	// environment, the file or the keychain only opens a vault that exists before the account does.
	o.legacyKeys = keys

	if o.Account != nil {
		keys = accountKeys{m: o.Account, fallback: keys}
	}

	o.vault = vault.Open(filepath.Join(string(o.Dir), connections.VaultFile), keys)

	if o.Account != nil {
		o.Account.OnLock(o.vault.Forget)
	}

	return connections.NewManager(connections.Options{Store: st.Connections(), Now: now, Vault: o.vault}), nil
}

// keyStore is the API key store of the mode: the users' keys in network mode, the installation's keys in local
// mode (SDD-007 section 3.11).
func (o *Owner) keyStore() service.KeyStore {
	if o.netAuth != nil {
		return o.netAuth.Keys()
	}

	o.localKeys = auth.NewLocalKeys(o.Store.DB(), o.now, o.log)

	return o.localKeys.Store()
}
