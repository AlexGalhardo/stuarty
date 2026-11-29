import { callJson, type RetryDeps, type Transport } from "@/lib/api";
import type {
	AccountCreated,
	AccountCreateRequest,
	AccountRecoveryKey,
	AccountState,
	ActivityListResult,
	ActivityQuery,
	AgentProfile,
	AgentProfileListResult,
	ApprovalListResult,
	ApprovalRequest,
	ApprovalRule,
	ApprovalRuleListResult,
	ApprovalRuleSetRequest,
	AssetImportResult,
	AssetInfoBody,
	AssetListResult,
	AssetQuery,
	AssetResult,
	AssetRevealResult,
	AssetUnlinkResult,
	AssetUploadOptions,
	AudioMeasureQuery,
	AudioMeasureResult,
	AuditListResult,
	AuditQuery,
	BrandKit,
	BrandKitBody,
	BriefResult,
	BundleImportResult,
	ChatActivity,
	ChatSession,
	ChatSessionListResult,
	ChatTranscriptResult,
	Checkpoint,
	CheckpointListResult,
	CommandHelpResult,
	Connection,
	ConnectionCreateRequest,
	ConnectionListResult,
	ConnectionTestResult,
	CostCeilingSetRequest,
	CostSummary,
	CutsMediaFile,
	CutsProposeResult,
	EditRequest,
	EditResult,
	ExportBatchItem,
	ExportCheckResult,
	ExportOptions,
	ExportPresetListResult,
	FontImportResult,
	FontListResult,
	HistoryDiffResult,
	HistoryListResult,
	HistoryQuery,
	HistoryRevertResult,
	ImageGenerateRequest,
	InboxList,
	InstallToolRequest,
	InstallToolResult,
	Job,
	JobListResult,
	KeyCreateRequest,
	KeyCreateResult,
	KeyListResult,
	KeyRevokeResult,
	LintResult,
	MediaImportResult,
	MediaInspectQuery,
	MediaInspectResult,
	MediaListResult,
	MediaStateResult,
	MotionBrief,
	MotionCheck,
	MotionRange,
	MotionReplaceResult,
	PlanWindow,
	PlanWindowHead,
	ProjectContextInput,
	ProjectCreateKind,
	ProjectCreateResult,
	ProjectDescribeResult,
	ProjectGetResult,
	ProjectItemAddRequest,
	ProjectItemResult,
	ProjectListResult,
	ProjectStateResult,
	ProjectStepSkipResult,
	ProjectUpdateResult,
	ProviderListResult,
	ProviderModelsResult,
	ProviderPriceSetRequest,
	ProviderPricesResult,
	ProviderSignIn,
	ProviderSignInCompleteRequest,
	ProviderSignInListResult,
	ProviderSignInRequest,
	ProviderSignInResult,
	PublishRequest,
	PublishValidateResult,
	Recording,
	RecordingListResult,
	RecordingMarkKind,
	RecordingProposalDecideResult,
	RecordingSourcesResult,
	RecordingStartRequest,
	RecordingUploadBeginRequest,
	RecordingUploadChunkResult,
	RecordingUploadFinishRequest,
	RecordingUploadKind,
	RenderedOrigin,
	RevertRequest,
	SessionResult,
	SnapPointsQuery,
	SnapPointsResult,
	SocialAccount,
	SocialAccountListResult,
	SocialCompleteRequest,
	SocialConnectRequest,
	SocialConnectResult,
	SocialNetworkListResult,
	SocialPriceRequest,
	SocialSelectRequest,
	StandalonePromoteRequest,
	StandaloneVideoCreateRequest,
	StandaloneVideoResult,
	SystemQuery,
	SystemResult,
	TemplateInstantiateRequest,
	TemplateInstantiateResult,
	TemplateListResult,
	TemplateResult,
	TemplateSaveRequest,
	ToolsStatusResult,
	TranscriptFillersResult,
	TranscriptViewResult,
	UserListResult,
	VideoAnalysisArgs,
	VideoGenerateRequest,
	VoiceGenerateRequest,
	VoiceListResult,
	Webhook,
	WebhookCreateRequest,
	WebhookDelivery,
	WebhookDeliveryListResult,
	WebhookEventListResult,
	WebhookListResult,
	WebhookSecretResult,
	WebhookUpdateRequest,
} from "./types";

// Timeouts of SDD-012 section 4.3 item 4.
const READ_TIMEOUT_MS = 10_000;
const EDIT_TIMEOUT_MS = 30_000;
// A chunk of a recording a browser uploads is about a second of media, a few megabytes at most.
const UPLOAD_TIMEOUT_MS = 60_000;
// Starting an agent waits for its process to start and open the protocol (SDD-017 section 4).
const CHAT_START_TIMEOUT_MS = 45_000;
// A bundle call may hold for up to 25 s (wait_ms) before the job is returned.
const BUNDLE_WAIT_MS = 20_000;
const BUNDLE_TIMEOUT_MS = 60_000;
// The sound of up to 600 s is decoded and mixed twice.
const MEASURE_TIMEOUT_MS = 120_000;

const defaultDeps: RetryDeps = {
	sleep: (ms) => new Promise((resolve) => setTimeout(resolve, ms)),
	random: Math.random,
};

export interface ApiClient {
	listMedia(projectId: string): Promise<MediaListResult>;
	importMedia(projectId: string, paths: string[]): Promise<MediaImportResult>;
	// The hand-off from an external motion engine (SDD-011 section 15): the brief the render must fit, the
	// import of the rendered file with its origin, the check of that file against the brief and the replacement
	// of the clips that read an earlier render of the same key. The product runs no engine.
	getMotionBrief(projectId: string, range?: MotionRange): Promise<MotionBrief>;
	importRendered(
		projectId: string,
		path: string,
		origin: RenderedOrigin,
	): Promise<MediaImportResult>;
	checkMotion(
		projectId: string,
		assetId: string,
		range?: MotionRange,
	): Promise<MotionCheck>;
	replaceMotion(
		projectId: string,
		assetId: string,
		renderKey?: string,
	): Promise<MotionReplaceResult>;
	getLint(projectId: string): Promise<LintResult>;
	// The items of the production the project belongs to, for the names of its timelines.
	describeProject(projectId: string): Promise<ProjectDescribeResult>;
	// `options` are the export arguments the server schema exposes (format only: fps
	// and size are project settings); `dryRun` runs the lint gate and the limits and queues nothing.
	startExport(
		projectId: string,
		options?: ExportOptions,
		dryRun?: boolean,
	): Promise<Job>;
	// A .vvbundle of the project (SDD-005 section 16); the job is polled with getJob.
	exportBundle(projectId: string, includeLog?: boolean): Promise<Job>;
	// `path` is absolute on the machine of the service; `asNew` makes a new id.
	importBundle(path: string, asNew: boolean): Promise<BundleImportResult>;
	// A transcription of one asset (SDD-012 section 12.4); E_TRANSCRIBE_UNAVAILABLE
	// answers at once when no provider can run.
	startTranscribe(projectId: string, assetId: string): Promise<Job>;
	// A face track of one asset (SDD-024 section 6); E_TRANSCRIBE_UNAVAILABLE with tool "face" answers at once
	// when the face set is not installed, and nothing is downloaded.
	startFaceTrack(projectId: string, assetId: string): Promise<Job>;
	startVideoAnalysis(projectId: string, args: VideoAnalysisArgs): Promise<Job>;
	// The vertical cuts the service proposes for an asset (SDD-024 section 8). It changes nothing.
	getCuts(projectId: string, assetId: string): Promise<CutsProposeResult>;
	// Places the asset of a cut proposal in a new timeline under the id its batch uses (SDD-024 section 8): the
	// `media_file` of the answer, sent as it came.
	placeCutMedia(
		projectId: string,
		timelineId: string,
		file: CutsMediaFile,
	): Promise<MediaImportResult>;
	// Sends a batch to one timeline of a project, which `edit` cannot name.
	editTimeline(
		projectId: string,
		timelineId: string,
		request: EditRequest,
	): Promise<EditResult>;
	// The platform presets, and with `codecs` which codecs this machine writes.
	getExportPresets(codecs?: boolean): Promise<ExportPresetListResult>;
	// What does not fit a preset, before anything is encoded.
	checkExport(
		projectId: string,
		preset: string,
		range?: { start?: string; end?: string },
	): Promise<ExportCheckResult>;
	// Several exports of the project, one after the other, as one job; the core
	// queues them behind the exports that are running.
	startExportBatch(
		projectId: string,
		items: readonly ExportBatchItem[],
	): Promise<Job>;
	// The level of the sound before and after the audio processors (SDD-004 section 7.1).
	measureAudio(
		projectId: string,
		query?: AudioMeasureQuery,
	): Promise<AudioMeasureResult>;
	getJob(jobId: string): Promise<Job>;
	cancelJob(jobId: string): Promise<Job>;
	listJobs(projectId: string): Promise<JobListResult>;
	// The jobs of every active timeline, for a screen that is about the project: a post may name the export of any of
	// them, and the job list of a project of several timelines asks which one (SDD-003 section 1.7).
	listProjectJobs(projectId: string): Promise<Job[]>;
	getProject(projectId: string): Promise<ProjectGetResult>;
	edit(projectId: string, request: EditRequest): Promise<EditResult>;
	undo(projectId: string): Promise<EditResult>;
	redo(projectId: string): Promise<EditResult>;
	// `width` is the pixel width the preview draws at (16 to 4096): the bitmaps
	// of the plan come rasterized at that scale.
	getPlan(
		projectId: string,
		from: number,
		to: number,
		revision: number,
		width?: number,
		signal?: AbortSignal,
	): Promise<PlanWindow>;
	getCommands(): Promise<CommandHelpResult>;
	getCommand(name: string): Promise<CommandHelpResult>;
	getHistory(
		projectId: string,
		query?: HistoryQuery,
	): Promise<HistoryListResult>;
	// Revert, the diff of two revisions and checkpoints (epic 36). The core words
	// every change; a revert with `dry_run` returns the diff it would make.
	getCheckpoints(projectId: string): Promise<CheckpointListResult>;
	createCheckpoint(
		projectId: string,
		body: { name: string; note?: string; revision?: number },
	): Promise<Checkpoint>;
	removeCheckpoint(projectId: string, name: string): Promise<Checkpoint>;
	getHistoryDiff(
		projectId: string,
		range: { from: number; until?: number },
	): Promise<HistoryDiffResult>;
	revertTo(
		projectId: string,
		request: RevertRequest,
	): Promise<HistoryRevertResult>;
	inspectMedia(
		projectId: string,
		assetId: string,
		query?: MediaInspectQuery,
	): Promise<MediaInspectResult>;
	trashMedia(projectId: string, assetId: string): Promise<MediaStateResult>;
	restoreMedia(projectId: string, assetId: string): Promise<MediaStateResult>;
	getPlanHead(
		projectId: string,
		from: number,
		to: number,
		revision: number,
	): Promise<PlanWindowHead>;
	getSnapPoints(
		projectId: string,
		query?: SnapPointsQuery,
	): Promise<SnapPointsResult>;
	// The words of an asset with the timeline range of each, and the filler words and repetitions to review
	// (SDD-023). Neither changes the project.
	getTranscript(
		projectId: string,
		assetId: string,
	): Promise<TranscriptViewResult>;
	getTranscriptFillers(
		projectId: string,
		assetId: string,
	): Promise<TranscriptFillersResult>;
	getFonts(): Promise<FontListResult>;
	// The ready files of the workspace by content hash (VV-117); `kind` keeps one kind. The total of the answer is
	// the service's, of every file, so a picker does not read a count from it.
	listAssets(
		kind?: "image" | "video" | "audio" | "lut",
	): Promise<AssetListResult>;
	// The asset library with its filters (SDD-011 section 14.4), and one entry with the projects that use it.
	queryAssets(query: AssetQuery): Promise<AssetListResult>;
	getAsset(hash: string): Promise<AssetResult>;
	setAssetInfo(hash: string, info: AssetInfoBody): Promise<AssetResult>;
	tagAsset(hash: string, add: string[], remove: string[]): Promise<AssetResult>;
	// Changes the name a file is shown under; the service applies the rules of the name (SDD-011 section 14.8).
	renameAsset(hash: string, name: string): Promise<AssetResult>;
	// The checked path of the stored file; the service answers only a person in local mode (SDD-011 section 14.10).
	revealAsset(hash: string): Promise<AssetRevealResult>;
	// Uses a file of the library in a project: no copy, no ingest (SDD-011 section 14.3).
	// `timelineId` names the timeline of a project that holds several; the service refuses the call without it.
	useAsset(
		projectId: string,
		hash: string,
		timelineId?: string,
	): Promise<MediaImportResult>;
	// Sends the bytes of one file into the library, or into a project (SDD-011 section 14.13).
	uploadAsset(
		file: File,
		options: AssetUploadOptions,
	): Promise<AssetImportResult>;
	// Brings files into the library by path on the machine of the service (the desktop shell and the server path).
	importAssets(request: {
		paths?: string[];
		hashes?: string[];
		save_to_library?: boolean;
		project_id?: string;
		timeline_id?: string;
		wait_ms?: number;
	}): Promise<AssetImportResult>;
	// Takes a file out of one project, or out of the library when no project is given.
	unlinkAsset(hash: string, projectId?: string): Promise<AssetUnlinkResult>;
	// `path` is an absolute path to a font file on the machine of the service.
	importFont(path: string): Promise<FontImportResult>;
	getBrandKit(): Promise<BrandKit>;
	// Replaces the whole kit (SDD-005 section 5.11).
	setBrandKit(kit: BrandKitBody): Promise<BrandKit>;
	// The OpenAPI document lives at the root, not under /api/v1: build the client
	// on a transport with an empty base.
	getOpenApi(): Promise<unknown>;
	getSystem(query?: SystemQuery): Promise<SystemResult>;
	listAudit(query?: AuditQuery): Promise<AuditListResult>;
	listHistory(query?: ActivityQuery): Promise<ActivityListResult>;
	listProjectActivity(
		id: string,
		query?: ActivityQuery,
	): Promise<ActivityListResult>;
	getTools(): Promise<ToolsStatusResult>;
	installTool(request: InstallToolRequest): Promise<InstallToolResult>;
	createKey(request: KeyCreateRequest): Promise<KeyCreateResult>;
	listKeys(): Promise<KeyListResult>;
	revokeKey(keyId: string): Promise<KeyRevokeResult>;
	listConnections(): Promise<ConnectionListResult>;
	// The social networks and publishing (SDD-020): a publication waits for a person to approve it.
	listSocialNetworks(): Promise<SocialNetworkListResult>;
	connectSocial(request: SocialConnectRequest): Promise<SocialConnectResult>;
	completeSocial(request: SocialCompleteRequest): Promise<SocialAccount>;
	listSocialAccounts(): Promise<SocialAccountListResult>;
	selectSocialAccount(request: SocialSelectRequest): Promise<SocialAccount>;
	setSocialPrice(request: SocialPriceRequest): Promise<SocialAccount>;
	validatePublish(request: PublishRequest): Promise<PublishValidateResult>;
	publishNow(request: PublishRequest): Promise<Job>;
	listActiveProjects(): Promise<ProjectListResult>;
	createConnection(request: ConnectionCreateRequest): Promise<Connection>;
	removeConnection(id: string): Promise<Connection>;
	testConnection(id: string): Promise<ConnectionTestResult>;
	// The outbound webhooks (SDD-022). The signing secret is in the answer of the creation and of the rotation, once.
	listWebhookEvents(): Promise<WebhookEventListResult>;
	listWebhooks(): Promise<WebhookListResult>;
	createWebhook(request: WebhookCreateRequest): Promise<WebhookSecretResult>;
	updateWebhook(id: string, request: WebhookUpdateRequest): Promise<Webhook>;
	removeWebhook(id: string): Promise<Webhook>;
	rotateWebhookSecret(id: string): Promise<WebhookSecretResult>;
	testWebhook(id: string): Promise<WebhookDelivery>;
	listWebhookDeliveries(id: string): Promise<WebhookDeliveryListResult>;
	redeliverWebhook(id: string, deliveryId: string): Promise<WebhookDelivery>;
	// The AI providers (SDD-016). Setting a price is for a person in a browser session; any other
	// caller gets E_PRIVILEGED_SESSION.
	listProviders(): Promise<ProviderListResult>;
	listProviderModels(
		connectionId: string,
		refresh?: boolean,
	): Promise<ProviderModelsResult>;
	setProviderPrice(
		request: ProviderPriceSetRequest,
	): Promise<ProviderPricesResult>;
	// Image and voice generation (SDD-016 section 6.1): each answers the job with its estimate, which waits
	// for a person; dry_run answers the estimate and writes nothing.
	generateImage(request: ImageGenerateRequest): Promise<Job>;
	generateVoice(request: VoiceGenerateRequest): Promise<Job>;
	generateVideo(request: VideoGenerateRequest): Promise<Job>;
	listVoices(connectionId: string): Promise<VoiceListResult>;
	// The sign-in to an AI provider (SDD-016 section 12): beginning and completing one are for a person in a
	// browser session; the list is for anyone who may read connections.
	beginProviderSignIn(
		request: ProviderSignInRequest,
	): Promise<ProviderSignInResult>;
	completeProviderSignIn(
		request: ProviderSignInCompleteRequest,
	): Promise<ProviderSignIn>;
	listProviderSignIns(): Promise<ProviderSignInListResult>;
	// The screen recording (SDD-025). Starting, adding to the project and Not now are for a person in a
	// browser session; any other caller gets E_PRIVILEGED_SESSION.
	recordingSources(): Promise<RecordingSourcesResult>;
	startRecording(request: RecordingStartRequest): Promise<Recording>;
	// A recording a browser captures and uploads (SDD-025 section 18), for a person in a browser session. A chunk is
	// the whole body of a PUT: `sha256` is its digest in lowercase hexadecimal, and the server accepts it only at the
	// index the track waits for (a chunk sent twice is accepted once).
	beginRecordingUpload(
		request: RecordingUploadBeginRequest,
	): Promise<Recording>;
	uploadRecordingChunk(
		id: string,
		track: RecordingUploadKind,
		index: number,
		chunk: Blob,
		sha256: string,
		elapsedMs: number,
		signal?: AbortSignal,
	): Promise<RecordingUploadChunkResult>;
	finishRecordingUpload(
		id: string,
		request: RecordingUploadFinishRequest,
	): Promise<Recording>;
	getRecording(id: string): Promise<Recording>;
	listRecordings(projectId?: string): Promise<RecordingListResult>;
	stopRecording(id: string): Promise<Recording>;
	pauseRecording(id: string): Promise<Recording>;
	resumeRecording(id: string): Promise<Recording>;
	cancelRecording(id: string): Promise<Recording>;
	// With a project, the take of a standalone session goes there (SDD-025 section 21.6).
	confirmRecording(id: string, projectId?: string): Promise<Recording>;
	dismissRecording(id: string): Promise<Recording>;
	placeRecording(id: string): Promise<EditResult>;
	// A mark on a take that runs or is ready (SDD-025 section 19.2): the position is the clock the person read.
	markRecording(
		id: string,
		kind: RecordingMarkKind,
		atMs: number,
	): Promise<Recording>;
	// One yes or no for every range of a proposal; the accepted ones are one undoable batch (SDD-025 section 19.5).
	decideRecordingProposal(
		id: string,
		proposalId: string,
		accept: boolean[],
	): Promise<RecordingProposalDecideResult>;
	// The approval queue (SDD-015). Deciding, the rules and the ceilings are for a person in a
	// browser session; any other caller gets E_PRIVILEGED_SESSION.
	listApprovals(state?: string): Promise<ApprovalListResult>;
	decideApproval(
		id: string,
		decision: "approve" | "reject",
		reason?: string,
	): Promise<ApprovalRequest>;
	listApprovalRules(): Promise<ApprovalRuleListResult>;
	setApprovalRule(request: ApprovalRuleSetRequest): Promise<ApprovalRule>;
	removeApprovalRule(id: string): Promise<ApprovalRule>;
	getCostSummary(): Promise<CostSummary>;
	setCostCeiling(request: CostCeilingSetRequest): Promise<CostSummary>;
	// The hosted agent chat (SDD-017). Everything that drives a session, and the profiles, are for
	// a person in a browser session; any other caller gets E_PRIVILEGED_SESSION.
	listAgentProfiles(): Promise<AgentProfileListResult>;
	setAgentProfile(
		name: string,
		command: string,
		args: string[],
	): Promise<AgentProfile>;
	removeAgentProfile(name: string): Promise<AgentProfile>;
	// A profile of a provider: a connection and a model, no command (SDD-017 section 14.1).
	setProviderProfile(
		name: string,
		connectionId: string,
		model: string,
	): Promise<AgentProfile>;
	// budgetMicros is the budget of a provider session; 0 is the default of the service.
	startChatSession(
		projectId: string,
		profile: string,
		budgetMicros?: number,
	): Promise<ChatSession>;
	// editsWithoutAsking is the switch of a provider session; left out, it stays as it is.
	sendChatMessage(
		sessionId: string,
		text: string,
		editsWithoutAsking?: boolean,
	): Promise<ChatSession>;
	cancelChat(sessionId: string, end: boolean): Promise<ChatSession>;
	answerChatPermission(
		sessionId: string,
		requestId: string,
		answer: "allow" | "reject" | "cancel",
	): Promise<ChatSession>;
	listChatSessions(projectId: string): Promise<ChatSessionListResult>;
	getChatTranscript(
		sessionId: string,
		options?: { after?: number; format?: "json" | "markdown" },
	): Promise<ChatTranscriptResult>;
	deleteChatSession(sessionId: string): Promise<ChatSession>;
	getChatActivity(sessionId: string): Promise<ChatActivity>;
	// What waits for a person, from the chat and from the approvals; a read, decided elsewhere (SDD-015 section 4.1).
	listInbox(): Promise<InboxList>;
	// An administrator session; any other caller gets E_FORBIDDEN.
	listUsers(): Promise<UserListResult>;
	listTrashedProjects(): Promise<ProjectListResult>;
	listProjects(q?: {
		cursor?: string;
		limit?: number;
		state?: "active" | "trashed" | "all";
	}): Promise<ProjectListResult>;
	listStandaloneVideos(q?: {
		cursor?: string;
		limit?: number;
		state?: "active" | "trashed" | "all";
	}): Promise<ProjectListResult>;
	createStandaloneVideo(
		request: StandaloneVideoCreateRequest,
	): Promise<StandaloneVideoResult>;
	uploadStandaloneVideo(
		file: File,
		options?: {
			name?: string;
			preset?: "9:16" | "16:9" | "1:1" | "4:5";
			fps?: string;
			wait_ms?: number;
		},
	): Promise<StandaloneVideoResult>;
	promoteStandaloneVideo(
		projectId: string,
		input: StandalonePromoteRequest,
	): Promise<ProjectUpdateResult>;
	createProject(
		input: ProjectContextInput & { kind?: ProjectCreateKind },
	): Promise<ProjectCreateResult>;
	// Skips an optional step of the workflow of a project, or with `restore` puts it back (SDD-000 section 1).
	skipProjectStep(
		projectId: string,
		step: string,
		restore: boolean,
	): Promise<ProjectStepSkipResult>;
	updateProject(
		projectId: string,
		input: Partial<ProjectContextInput>,
	): Promise<ProjectUpdateResult>;
	duplicateProject(
		projectId: string,
		name?: string,
	): Promise<ProjectCreateResult>;
	addProjectItem(
		projectId: string,
		request: ProjectItemAddRequest,
	): Promise<ProjectItemResult>;
	moveProjectItem(
		projectId: string,
		itemId: string,
		position: number,
	): Promise<ProjectItemResult>;
	renameProjectItem(
		projectId: string,
		itemId: string,
		title: string,
	): Promise<ProjectItemResult>;
	trashProjectItem(
		projectId: string,
		itemId: string,
	): Promise<ProjectItemResult>;
	restoreProjectItem(
		projectId: string,
		itemId: string,
	): Promise<ProjectItemResult>;
	setBrief(projectId: string, text: string): Promise<BriefResult>;
	answerBriefing(
		projectId: string,
		answers: Record<string, string>,
		replace: boolean,
	): Promise<BriefResult>;
	trashProject(projectId: string): Promise<ProjectStateResult>;
	restoreProject(projectId: string): Promise<ProjectStateResult>;
	// The two routes of network mode live at the root, not under /api/v1: a client
	// for them is built on a transport with an empty base.
	login(email: string, password: string): Promise<SessionResult>;
	logout(): Promise<void>;
	// The local account (ADR-0052): root routes too, so a client on a transport with an empty base.
	accountState(): Promise<AccountState>;
	createAccount(request: AccountCreateRequest): Promise<AccountCreated>;
	accountLogin(identity: string, password: string): Promise<AccountState>;
	accountLogout(): Promise<AccountState>;
	accountRecover(
		recoveryKey: string,
		password: string,
		confirmation: string,
	): Promise<AccountState>;
	accountChangePassword(
		current: string,
		password: string,
		confirmation: string,
	): Promise<AccountState>;
	accountNewRecoveryKey(password: string): Promise<AccountRecoveryKey>;
	accountSettings(): Promise<AccountState>;
	setAccountIdleLock(minutes: number): Promise<AccountState>;
	listTemplates(): Promise<TemplateListResult>;
	instantiateTemplate(
		templateId: string,
		request: TemplateInstantiateRequest,
	): Promise<TemplateInstantiateResult>;
	// `path` is an absolute path on the machine of the service (SDD-007 section 7.6).
	importTemplate(path: string): Promise<TemplateResult>;
	saveTemplate(request: TemplateSaveRequest): Promise<TemplateResult>;
}

// One typed function per endpoint the editor uses (SDD-012 section 4.2). The
// transient-failure retry lives here, so every caller gets the same policy.
export function createClient(
	transport: Transport,
	deps: RetryDeps = defaultDeps,
): ApiClient {
	async function call<T>(
		method: "GET" | "POST" | "PUT" | "PATCH" | "DELETE",
		path: string,
		timeoutMs: number,
		body?: unknown,
		signal?: AbortSignal,
		file?: Blob,
	): Promise<T> {
		return callJson<T>(
			transport,
			{
				method,
				path,
				body,
				...(file === undefined ? {} : { file }),
				timeoutMs,
				signal,
			},
			{ retry: deps },
		);
	}

	const project = (id: string): string => `/projects/${encodeURIComponent(id)}`;

	const query = (
		params: Record<string, string | number | undefined>,
	): string => {
		const search = new URLSearchParams();
		for (const [key, value] of Object.entries(params)) {
			if (value !== undefined && value !== "") search.set(key, String(value));
		}
		const text = search.toString();
		return text === "" ? "" : `?${text}`;
	};

	return {
		listMedia: (id) => call("GET", `${project(id)}/media`, READ_TIMEOUT_MS),
		importMedia: (id, paths) =>
			call("POST", `${project(id)}/media`, READ_TIMEOUT_MS, {
				files: paths.map((path) => ({ path })),
			}),
		getMotionBrief: (id, range = {}) =>
			call(
				"GET",
				`${project(id)}/motion/brief${query({ from: range.from, until: range.until, track_id: range.trackId })}`,
				MEASURE_TIMEOUT_MS,
			),
		importRendered: (id, path, origin) =>
			call("POST", `${project(id)}/media`, BUNDLE_TIMEOUT_MS, {
				files: [{ path }],
				origin,
				wait_ms: BUNDLE_WAIT_MS,
			}),
		checkMotion: (id, assetId, range = {}) =>
			call(
				"GET",
				`${project(id)}/motion/check${query({ asset_id: assetId, from: range.from, until: range.until, track_id: range.trackId })}`,
				MEASURE_TIMEOUT_MS,
			),
		replaceMotion: (id, assetId, renderKey) =>
			call("POST", `${project(id)}/motion/replace`, EDIT_TIMEOUT_MS, {
				asset_id: assetId,
				...(renderKey === undefined || renderKey === ""
					? {}
					: { render_key: renderKey }),
			}),
		getLint: (id) => call("GET", `${project(id)}/lint`, READ_TIMEOUT_MS),
		describeProject: (id) =>
			call("GET", `${project(id)}/describe`, READ_TIMEOUT_MS),
		startExport: (id, options = {}, dryRun = false) => {
			const args = Object.fromEntries(
				Object.entries(options).filter(([, value]) => value !== undefined),
			);
			return call("POST", `${project(id)}/jobs`, READ_TIMEOUT_MS, {
				kind: "export",
				...(Object.keys(args).length === 0 ? {} : { args }),
				...(dryRun ? { dry_run: true } : {}),
			});
		},
		exportBundle: (id, includeLog) =>
			call("POST", `${project(id)}/bundle`, BUNDLE_TIMEOUT_MS, {
				wait_ms: BUNDLE_WAIT_MS,
				...(includeLog === undefined ? {} : { include_log: includeLog }),
			}),
		importBundle: (path, asNew) =>
			call("POST", "/projects/import", BUNDLE_TIMEOUT_MS, {
				path,
				as_new: asNew,
			}),
		startTranscribe: (id, assetId) =>
			call("POST", `${project(id)}/jobs`, READ_TIMEOUT_MS, {
				kind: "transcribe",
				args: { asset_id: assetId },
			}),
		startFaceTrack: (id, assetId) =>
			call("POST", `${project(id)}/jobs`, READ_TIMEOUT_MS, {
				kind: "face_track",
				args: { asset_id: assetId },
			}),
		startVideoAnalysis: (id, args) =>
			call("POST", `${project(id)}/jobs`, READ_TIMEOUT_MS, {
				kind: "video_analysis",
				args,
				wait_ms: 20000,
			}),
		getCuts: (id, assetId) =>
			call(
				"GET",
				`${project(id)}/cuts${query({ asset_id: assetId })}`,
				READ_TIMEOUT_MS,
			),
		placeCutMedia: (id, timelineId, file) =>
			call("POST", `${project(id)}/media`, EDIT_TIMEOUT_MS, {
				files: [file],
				timeline_id: timelineId,
			}),
		editTimeline: (id, timelineId, request) =>
			call(
				"POST",
				`${project(id)}/edit${query({ timeline_id: timelineId })}`,
				EDIT_TIMEOUT_MS,
				request,
			),
		getExportPresets: (codecs) =>
			call(
				"GET",
				`/export-presets${codecs === true ? "?codecs=true" : ""}`,
				READ_TIMEOUT_MS * 3,
			),
		checkExport: (id, preset, range = {}) => {
			const query = new URLSearchParams({ preset });
			if (range.start !== undefined) query.set("start", range.start);
			if (range.end !== undefined) query.set("end", range.end);
			return call(
				"GET",
				`${project(id)}/export-check?${query.toString()}`,
				READ_TIMEOUT_MS,
			);
		},
		measureAudio: (id, q = {}) => {
			const params = new URLSearchParams();
			if (q.itemId !== undefined) params.set("item_id", q.itemId);
			if (q.start !== undefined) params.set("start", q.start);
			if (q.end !== undefined) params.set("end", q.end);
			const suffix = params.size === 0 ? "" : `?${params.toString()}`;
			return call(
				"GET",
				`${project(id)}/audio-measure${suffix}`,
				MEASURE_TIMEOUT_MS,
			);
		},
		startExportBatch: (id, items) =>
			call("POST", `${project(id)}/export-batches`, READ_TIMEOUT_MS, {
				items: items.map((item) =>
					Object.fromEntries(
						Object.entries(item).filter(([, value]) => value !== undefined),
					),
				),
			}),
		getJob: (jobId) =>
			call("GET", `/jobs/${encodeURIComponent(jobId)}`, READ_TIMEOUT_MS),
		cancelJob: (jobId) =>
			call(
				"POST",
				`/jobs/${encodeURIComponent(jobId)}/cancel`,
				EDIT_TIMEOUT_MS,
				{},
			),
		listJobs: (id) => call("GET", `${project(id)}/jobs`, READ_TIMEOUT_MS),
		listProjectJobs: async (id) => {
			const head = await call<ProjectGetResult>(
				"GET",
				project(id),
				READ_TIMEOUT_MS,
			);
			const timelines = (head.items ?? []).filter(
				(item) => item.kind === "timeline" && item.state === "active",
			);
			if (timelines.length < 2) {
				const one = await call<JobListResult>(
					"GET",
					`${project(id)}/jobs`,
					READ_TIMEOUT_MS,
				);
				return one.jobs;
			}
			const lists = await Promise.all(
				timelines.map((item) =>
					call<JobListResult>(
						"GET",
						`${project(id)}/jobs${query({ timeline_id: item.timeline_id })}`,
						READ_TIMEOUT_MS,
					),
				),
			);
			return lists.flatMap((list) => list.jobs);
		},
		getProject: (id) =>
			call("GET", `${project(id)}?detail=document`, READ_TIMEOUT_MS),
		edit: (id, request) =>
			call("POST", `${project(id)}/edit`, EDIT_TIMEOUT_MS, request),
		undo: (id) => call("POST", `${project(id)}/undo`, EDIT_TIMEOUT_MS, {}),
		redo: (id) => call("POST", `${project(id)}/redo`, EDIT_TIMEOUT_MS, {}),
		getPlan: (id, from, to, revision, width, signal) =>
			call(
				"GET",
				`${project(id)}/plan?from=${from}&until=${to}&rev=${revision}${
					width === undefined ? "" : `&width=${width}`
				}`,
				READ_TIMEOUT_MS,
				undefined,
				signal,
			),
		getCommands: () => call("GET", "/commands", READ_TIMEOUT_MS),
		getCommand: (name) =>
			call("GET", `/commands/${encodeURIComponent(name)}`, READ_TIMEOUT_MS),
		getHistory: (id, q = {}) =>
			call(
				"GET",
				`${project(id)}/history${query({ actor: q.actor, cursor: q.cursor, limit: q.limit })}`,
				READ_TIMEOUT_MS,
			),
		getCheckpoints: (id) =>
			call("GET", `${project(id)}/checkpoints`, READ_TIMEOUT_MS),
		createCheckpoint: (id, body) =>
			call("POST", `${project(id)}/checkpoints`, EDIT_TIMEOUT_MS, body),
		removeCheckpoint: (id, name) =>
			call(
				"DELETE",
				`${project(id)}/checkpoints/${encodeURIComponent(name)}`,
				EDIT_TIMEOUT_MS,
			),
		getHistoryDiff: (id, range) =>
			call(
				"GET",
				`${project(id)}/diff${query({ from: range.from, until: range.until })}`,
				READ_TIMEOUT_MS,
			),
		revertTo: (id, request) =>
			call("POST", `${project(id)}/revert`, EDIT_TIMEOUT_MS, request),
		inspectMedia: (id, asset, q = {}) =>
			call(
				"GET",
				`${project(id)}/media/${encodeURIComponent(asset)}${query({
					sections: q.sections?.join(","),
					min_silence: q.minSilence,
					cursor: q.cursor,
					limit: q.limit,
				})}`,
				READ_TIMEOUT_MS,
			),
		trashMedia: (id, asset) =>
			call(
				"POST",
				`${project(id)}/media/${encodeURIComponent(asset)}/trash`,
				EDIT_TIMEOUT_MS,
				{},
			),
		restoreMedia: (id, asset) =>
			call(
				"POST",
				`${project(id)}/media/${encodeURIComponent(asset)}/restore`,
				EDIT_TIMEOUT_MS,
				{},
			),
		getPlanHead: (id, from, to, revision) =>
			call(
				"GET",
				`${project(id)}/plan?from=${from}&until=${to}&rev=${revision}`,
				READ_TIMEOUT_MS,
			),
		getSnapPoints: (id, q = {}) =>
			call(
				"GET",
				`${project(id)}/snap-points${query({ rev: q.revision, words: q.words === undefined ? undefined : q.words ? 1 : 0 })}`,
				READ_TIMEOUT_MS,
			),
		getTranscript: (id, asset) =>
			call(
				"GET",
				`${project(id)}/transcript${query({ asset_id: asset })}`,
				READ_TIMEOUT_MS,
			),
		getTranscriptFillers: (id, asset) =>
			call(
				"GET",
				`${project(id)}/transcript/fillers${query({ asset_id: asset })}`,
				READ_TIMEOUT_MS,
			),
		getFonts: () => call("GET", "/fonts", READ_TIMEOUT_MS),
		// A picker offers the files it can use: the service also lists the ones still importing or missing from the
		// store (SDD-011 section 14.9), which the library pages show and a picker does not.
		listAssets: async (kind) => {
			const listed = await call<AssetListResult>(
				"GET",
				`/assets${query({ kind })}`,
				READ_TIMEOUT_MS,
			);
			return {
				...listed,
				assets: listed.assets.filter((asset) => asset.state === "ready"),
			};
		},
		queryAssets: (q) =>
			call(
				"GET",
				`/assets${query({ ...q, reusable: q.reusable === undefined ? undefined : String(q.reusable) })}`,
				READ_TIMEOUT_MS,
			),
		getAsset: (hash) =>
			call("GET", `/assets/${encodeURIComponent(hash)}`, READ_TIMEOUT_MS),
		setAssetInfo: (hash, info) =>
			call("PUT", `/assets/${encodeURIComponent(hash)}`, EDIT_TIMEOUT_MS, info),
		tagAsset: (hash, add, remove) =>
			call(
				"POST",
				`/assets/${encodeURIComponent(hash)}/tags`,
				EDIT_TIMEOUT_MS,
				{
					add,
					remove,
				},
			),
		renameAsset: (hash, name) =>
			call(
				"POST",
				`/assets/${encodeURIComponent(hash)}/rename`,
				EDIT_TIMEOUT_MS,
				{ name },
			),
		revealAsset: (hash) =>
			call(
				"POST",
				`/assets/${encodeURIComponent(hash)}/reveal`,
				READ_TIMEOUT_MS,
				{},
			),
		useAsset: (id, hash, timelineId) =>
			call("POST", `${project(id)}/media`, EDIT_TIMEOUT_MS, {
				files: [{ hash }],
				...(timelineId === undefined ? {} : { timeline_id: timelineId }),
			}),
		uploadAsset: (file, options) =>
			call(
				"POST",
				`/assets/upload${query({
					file_name: file.name,
					save_to_library: String(options.save_to_library),
					project_id: options.project_id,
					timeline_id: options.timeline_id,
					wait_ms: options.wait_ms,
				})}`,
				UPLOAD_TIMEOUT_MS,
				undefined,
				undefined,
				file,
			),
		importAssets: (request) =>
			call("POST", "/assets/import", UPLOAD_TIMEOUT_MS, request),
		unlinkAsset: (hash, projectId) =>
			call(
				"POST",
				`/assets/${encodeURIComponent(hash)}/unlink`,
				EDIT_TIMEOUT_MS,
				projectId === undefined ? {} : { project_id: projectId },
			),
		importFont: (path) => call("POST", "/fonts", EDIT_TIMEOUT_MS, { path }),
		getBrandKit: () => call("GET", "/brand-kit", READ_TIMEOUT_MS),
		setBrandKit: (kit) => call("PUT", "/brand-kit", EDIT_TIMEOUT_MS, kit),
		getOpenApi: () => call("GET", "/openapi.json", READ_TIMEOUT_MS),
		getSystem: (q = {}) =>
			call(
				"GET",
				`/system${query({ full: q.full ? 1 : undefined, verify: q.verify ? 1 : undefined })}`,
				READ_TIMEOUT_MS,
			),
		listAudit: (q = {}) =>
			call(
				"GET",
				`/audit${query({ project_id: q.projectId, cursor: q.cursor, limit: q.limit })}`,
				READ_TIMEOUT_MS,
			),
		listHistory: (q = {}) =>
			call(
				"GET",
				`/history${query({ project_id: q.projectId, actor_kind: q.actorKind, domain: q.domain, cursor: q.cursor, limit: q.limit })}`,
				READ_TIMEOUT_MS,
			),
		listProjectActivity: (id, q = {}) =>
			call(
				"GET",
				`${project(id)}/activity${query({ actor_kind: q.actorKind, domain: q.domain, cursor: q.cursor, limit: q.limit })}`,
				READ_TIMEOUT_MS,
			),
		getTools: () => call("GET", "/system/tools", READ_TIMEOUT_MS),
		installTool: (request) =>
			call("POST", "/system/tools/install", EDIT_TIMEOUT_MS, request),
		createKey: (request) => call("POST", "/keys", EDIT_TIMEOUT_MS, request),
		listKeys: () => call("GET", "/keys", READ_TIMEOUT_MS),
		listUsers: () => call("GET", "/users", READ_TIMEOUT_MS),
		listConnections: () => call("GET", "/connections", READ_TIMEOUT_MS),
		listSocialNetworks: () => call("GET", "/social/networks", READ_TIMEOUT_MS),
		connectSocial: (request) =>
			call("POST", "/social/connect", EDIT_TIMEOUT_MS, request),
		completeSocial: (request) =>
			call("POST", "/social/complete", EDIT_TIMEOUT_MS, request),
		listSocialAccounts: () => call("GET", "/social/accounts", READ_TIMEOUT_MS),
		selectSocialAccount: (request) =>
			call("POST", "/social/select", EDIT_TIMEOUT_MS, request),
		setSocialPrice: (request) =>
			call("POST", "/social/price", EDIT_TIMEOUT_MS, request),
		validatePublish: (request) =>
			call("POST", "/publish/validate", EDIT_TIMEOUT_MS, request),
		publishNow: (request) => call("POST", "/publish", EDIT_TIMEOUT_MS, request),
		listActiveProjects: () => call("GET", "/projects", READ_TIMEOUT_MS),
		createConnection: (request) =>
			call("POST", "/connections", EDIT_TIMEOUT_MS, request),
		removeConnection: (id) =>
			call("DELETE", `/connections/${encodeURIComponent(id)}`, EDIT_TIMEOUT_MS),
		testConnection: (id) =>
			call(
				"POST",
				`/connections/${encodeURIComponent(id)}/test`,
				EDIT_TIMEOUT_MS,
				{},
			),
		listWebhookEvents: () => call("GET", "/webhook-events", READ_TIMEOUT_MS),
		listWebhooks: () => call("GET", "/webhooks", READ_TIMEOUT_MS),
		createWebhook: (request) =>
			call("POST", "/webhooks", EDIT_TIMEOUT_MS, request),
		updateWebhook: (id, request) =>
			call(
				"PATCH",
				`/webhooks/${encodeURIComponent(id)}`,
				EDIT_TIMEOUT_MS,
				request,
			),
		removeWebhook: (id) =>
			call("DELETE", `/webhooks/${encodeURIComponent(id)}`, EDIT_TIMEOUT_MS),
		rotateWebhookSecret: (id) =>
			call(
				"POST",
				`/webhooks/${encodeURIComponent(id)}/rotate-secret`,
				EDIT_TIMEOUT_MS,
				{},
			),
		testWebhook: (id) =>
			call(
				"POST",
				`/webhooks/${encodeURIComponent(id)}/test`,
				EDIT_TIMEOUT_MS,
				{},
			),
		listWebhookDeliveries: (id) =>
			call(
				"GET",
				`/webhooks/${encodeURIComponent(id)}/deliveries`,
				READ_TIMEOUT_MS,
			),
		redeliverWebhook: (id, deliveryId) =>
			call(
				"POST",
				`/webhooks/${encodeURIComponent(id)}/deliveries/${encodeURIComponent(deliveryId)}/redeliver`,
				EDIT_TIMEOUT_MS,
				{},
			),
		listAgentProfiles: () => call("GET", "/agents/profiles", READ_TIMEOUT_MS),
		setAgentProfile: (name, command, args) =>
			call(
				"PUT",
				`/agents/profiles/${encodeURIComponent(name)}`,
				EDIT_TIMEOUT_MS,
				{ command, args },
			),
		removeAgentProfile: (name) =>
			call(
				"DELETE",
				`/agents/profiles/${encodeURIComponent(name)}`,
				EDIT_TIMEOUT_MS,
			),
		setProviderProfile: (name, connectionId, model) =>
			call(
				"PUT",
				`/agents/profiles/${encodeURIComponent(name)}`,
				EDIT_TIMEOUT_MS,
				{ connection_id: connectionId, model },
			),
		startChatSession: (projectId, profile, budgetMicros) =>
			call(
				"POST",
				`${project(projectId)}/chat/sessions`,
				CHAT_START_TIMEOUT_MS,
				budgetMicros !== undefined && budgetMicros > 0
					? { profile, budget_micros: budgetMicros }
					: { profile },
			),
		sendChatMessage: (sessionId, text, editsWithoutAsking) =>
			call(
				"POST",
				`/chat/sessions/${encodeURIComponent(sessionId)}/messages`,
				EDIT_TIMEOUT_MS,
				editsWithoutAsking === undefined
					? { text }
					: { text, edits_without_asking: editsWithoutAsking },
			),
		cancelChat: (sessionId, end) =>
			call(
				"POST",
				`/chat/sessions/${encodeURIComponent(sessionId)}/cancel`,
				EDIT_TIMEOUT_MS,
				{ end },
			),
		answerChatPermission: (sessionId, requestId, answer) =>
			call(
				"POST",
				`/chat/sessions/${encodeURIComponent(sessionId)}/permissions/${encodeURIComponent(requestId)}`,
				EDIT_TIMEOUT_MS,
				{ answer },
			),
		listChatSessions: (projectId) =>
			call("GET", `${project(projectId)}/chat/sessions`, READ_TIMEOUT_MS),
		getChatTranscript: (sessionId, options) =>
			call(
				"GET",
				`/chat/sessions/${encodeURIComponent(sessionId)}/transcript?format=${options?.format ?? "json"}&after=${options?.after ?? 0}`,
				READ_TIMEOUT_MS,
			),
		deleteChatSession: (sessionId) =>
			call(
				"DELETE",
				`/chat/sessions/${encodeURIComponent(sessionId)}`,
				EDIT_TIMEOUT_MS,
			),
		getChatActivity: (sessionId) =>
			call(
				"GET",
				`/chat/sessions/${encodeURIComponent(sessionId)}/activity`,
				READ_TIMEOUT_MS,
			),
		listInbox: () => call("GET", "/inbox", READ_TIMEOUT_MS),
		listProviders: () => call("GET", "/providers", READ_TIMEOUT_MS),
		listProviderModels: (connectionId, refresh) =>
			call(
				"GET",
				`/connections/${encodeURIComponent(connectionId)}/models${refresh === true ? "?refresh=true" : ""}`,
				EDIT_TIMEOUT_MS,
			),
		setProviderPrice: (request) =>
			call("PUT", "/providers/prices", EDIT_TIMEOUT_MS, request),
		generateImage: (request) =>
			call("POST", "/image/generate", EDIT_TIMEOUT_MS, request),
		generateVoice: (request) =>
			call("POST", "/voice/generate", EDIT_TIMEOUT_MS, request),
		generateVideo: (request) =>
			call("POST", "/video/generate", EDIT_TIMEOUT_MS, request),
		listVoices: (connectionId) =>
			call(
				"GET",
				`/connections/${encodeURIComponent(connectionId)}/voices`,
				READ_TIMEOUT_MS,
			),
		beginProviderSignIn: (request) =>
			call("POST", "/providers/signin", EDIT_TIMEOUT_MS, request),
		completeProviderSignIn: (request) =>
			call("POST", "/providers/signin/complete", EDIT_TIMEOUT_MS, request),
		listProviderSignIns: () =>
			call("GET", "/providers/sign-ins", READ_TIMEOUT_MS),
		recordingSources: () => call("GET", "/recording/sources", READ_TIMEOUT_MS),
		startRecording: (request) =>
			call("POST", "/recordings", EDIT_TIMEOUT_MS, request),
		listRecordings: (projectId) =>
			call(
				"GET",
				projectId
					? `/projects/${encodeURIComponent(projectId)}/recordings`
					: "/recordings",
				READ_TIMEOUT_MS,
			),
		beginRecordingUpload: (request) =>
			call("POST", "/recordings/upload", EDIT_TIMEOUT_MS, request),
		uploadRecordingChunk: (
			id,
			track,
			index,
			chunk,
			sha256,
			elapsedMs,
			signal,
		) =>
			call(
				"PUT",
				`/recordings/${encodeURIComponent(id)}/upload/${track}/${index}${query({ sha256, elapsed_ms: elapsedMs })}`,
				UPLOAD_TIMEOUT_MS,
				undefined,
				signal,
				chunk,
			),
		finishRecordingUpload: (id, request) =>
			call(
				"POST",
				`/recordings/${encodeURIComponent(id)}/finish`,
				EDIT_TIMEOUT_MS,
				request,
			),
		markRecording: (id, kind, atMs) =>
			call(
				"POST",
				`/recordings/${encodeURIComponent(id)}/marks`,
				EDIT_TIMEOUT_MS,
				{ kind, at_ms: atMs },
			),
		decideRecordingProposal: (id, proposalId, accept) =>
			call(
				"POST",
				`/recordings/${encodeURIComponent(id)}/proposals/${encodeURIComponent(proposalId)}/decide`,
				EDIT_TIMEOUT_MS,
				{ accept },
			),
		getRecording: (id) =>
			call("GET", `/recordings/${encodeURIComponent(id)}`, READ_TIMEOUT_MS),
		stopRecording: (id) =>
			call(
				"POST",
				`/recordings/${encodeURIComponent(id)}/stop`,
				EDIT_TIMEOUT_MS,
				{},
			),
		pauseRecording: (id) =>
			call(
				"POST",
				`/recordings/${encodeURIComponent(id)}/pause`,
				EDIT_TIMEOUT_MS,
				{},
			),
		resumeRecording: (id) =>
			call(
				"POST",
				`/recordings/${encodeURIComponent(id)}/resume`,
				EDIT_TIMEOUT_MS,
				{},
			),
		cancelRecording: (id) =>
			call(
				"POST",
				`/recordings/${encodeURIComponent(id)}/cancel`,
				EDIT_TIMEOUT_MS,
				{},
			),
		confirmRecording: (id, projectId) =>
			call(
				"POST",
				`/recordings/${encodeURIComponent(id)}/confirm`,
				EDIT_TIMEOUT_MS,
				projectId === undefined ? {} : { project_id: projectId },
			),
		dismissRecording: (id) =>
			call(
				"POST",
				`/recordings/${encodeURIComponent(id)}/dismiss`,
				EDIT_TIMEOUT_MS,
				{},
			),
		placeRecording: (id) =>
			call(
				"POST",
				`/recordings/${encodeURIComponent(id)}/place`,
				EDIT_TIMEOUT_MS,
				{},
			),
		listApprovals: (state) =>
			call(
				"GET",
				`/approvals?state=${encodeURIComponent(state ?? "pending")}&limit=200`,
				READ_TIMEOUT_MS,
			),
		decideApproval: (id, decision, reason) =>
			call(
				"POST",
				`/approvals/${encodeURIComponent(id)}/decide`,
				EDIT_TIMEOUT_MS,
				reason === undefined || reason === ""
					? { decision }
					: { decision, reason },
			),
		listApprovalRules: () => call("GET", "/approval-rules", READ_TIMEOUT_MS),
		setApprovalRule: (request) =>
			call("POST", "/approval-rules", EDIT_TIMEOUT_MS, request),
		removeApprovalRule: (id) =>
			call(
				"DELETE",
				`/approval-rules/${encodeURIComponent(id)}`,
				EDIT_TIMEOUT_MS,
			),
		getCostSummary: () => call("GET", "/cost", READ_TIMEOUT_MS),
		setCostCeiling: (request) =>
			call("PUT", "/cost/ceilings", EDIT_TIMEOUT_MS, request),
		revokeKey: (keyId) =>
			call("DELETE", `/keys/${encodeURIComponent(keyId)}`, EDIT_TIMEOUT_MS),
		listProjects: (q = {}) =>
			call("GET", `/projects${query(q)}`, READ_TIMEOUT_MS),
		listTrashedProjects: () =>
			call("GET", "/projects?state=trashed", READ_TIMEOUT_MS),
		createProject: (input) => call("POST", "/projects", EDIT_TIMEOUT_MS, input),
		skipProjectStep: (id, step, restore) =>
			call(
				"POST",
				`${project(id)}/steps/${encodeURIComponent(step)}/skip`,
				EDIT_TIMEOUT_MS,
				{ restore },
			),
		updateProject: (id, input) =>
			call("PATCH", project(id), EDIT_TIMEOUT_MS, input),
		duplicateProject: (id, name) =>
			call(
				"POST",
				`${project(id)}/duplicate`,
				EDIT_TIMEOUT_MS,
				name === undefined ? {} : { name },
			),
		addProjectItem: (id, request) =>
			call("POST", `${project(id)}/items`, EDIT_TIMEOUT_MS, request),
		moveProjectItem: (id, itemId, position) =>
			call(
				"POST",
				`${project(id)}/items/${encodeURIComponent(itemId)}/move`,
				EDIT_TIMEOUT_MS,
				{ position },
			),
		renameProjectItem: (id, itemId, title) =>
			call(
				"POST",
				`${project(id)}/items/${encodeURIComponent(itemId)}/rename`,
				EDIT_TIMEOUT_MS,
				{ title },
			),
		trashProjectItem: (id, itemId) =>
			call(
				"POST",
				`${project(id)}/items/${encodeURIComponent(itemId)}/trash`,
				EDIT_TIMEOUT_MS,
				{},
			),
		restoreProjectItem: (id, itemId) =>
			call(
				"POST",
				`${project(id)}/items/${encodeURIComponent(itemId)}/restore`,
				EDIT_TIMEOUT_MS,
				{},
			),
		setBrief: (id, text) =>
			call("PUT", `${project(id)}/brief`, EDIT_TIMEOUT_MS, { text }),
		answerBriefing: (id, answers, replace) =>
			call("PUT", `${project(id)}/briefing`, EDIT_TIMEOUT_MS, {
				answers,
				replace,
			}),
		trashProject: (id) =>
			call("POST", `${project(id)}/trash`, EDIT_TIMEOUT_MS, {}),
		restoreProject: (id) =>
			call("POST", `${project(id)}/restore`, EDIT_TIMEOUT_MS, {}),
		login: (email, password) =>
			call("POST", "/auth/login", EDIT_TIMEOUT_MS, { email, password }),
		logout: async () => {
			await call("POST", "/auth/logout", EDIT_TIMEOUT_MS, {});
		},
		accountState: () => call("GET", "/auth/account", READ_TIMEOUT_MS),
		createAccount: (request) =>
			call("POST", "/auth/account/create", EDIT_TIMEOUT_MS, request),
		accountLogin: (identity, password) =>
			call("POST", "/auth/account/login", EDIT_TIMEOUT_MS, {
				identity,
				password,
			}),
		accountLogout: () =>
			call("POST", "/auth/account/logout", EDIT_TIMEOUT_MS, {}),
		accountRecover: (recoveryKey, password, confirmation) =>
			call("POST", "/auth/account/recover", EDIT_TIMEOUT_MS, {
				recovery_key: recoveryKey,
				password,
				confirmation,
			}),
		accountNewRecoveryKey: (password) =>
			call("POST", "/auth/account/recovery-key", EDIT_TIMEOUT_MS, { password }),
		accountChangePassword: (current, password, confirmation) =>
			call("POST", "/auth/account/password", EDIT_TIMEOUT_MS, {
				current,
				password,
				confirmation,
			}),
		accountSettings: () =>
			call("GET", "/auth/account/settings", READ_TIMEOUT_MS),
		setAccountIdleLock: (minutes) =>
			call("PUT", "/auth/account/settings", EDIT_TIMEOUT_MS, {
				idle_lock_minutes: minutes,
			}),
		listTemplates: () => call("GET", "/templates", READ_TIMEOUT_MS),
		instantiateTemplate: (templateId, request) =>
			call(
				"POST",
				`/templates/${encodeURIComponent(templateId)}/instantiate`,
				EDIT_TIMEOUT_MS,
				request,
			),
		importTemplate: (path) =>
			call("POST", "/templates/import", EDIT_TIMEOUT_MS, { path }),
		saveTemplate: (request) =>
			call("POST", "/templates", EDIT_TIMEOUT_MS, request),
		listStandaloneVideos: (q) =>
			call(
				"GET",
				`/standalone/videos${query({ cursor: q?.cursor, limit: q?.limit, state: q?.state })}`,
				READ_TIMEOUT_MS,
			),
		createStandaloneVideo: (request) =>
			call("POST", "/standalone/videos", UPLOAD_TIMEOUT_MS, request),
		uploadStandaloneVideo: (file, options) => {
			const qs = query({
				file_name: file.name,
				name: options?.name,
				preset: options?.preset,
				fps: options?.fps,
				wait_ms: options?.wait_ms,
			});
			return call(
				"POST",
				`/standalone/videos/upload${qs}`,
				UPLOAD_TIMEOUT_MS,
				undefined,
				undefined,
				file,
			);
		},
		promoteStandaloneVideo: (id, input) =>
			call(
				"POST",
				`/standalone/videos/${encodeURIComponent(id)}/promote`,
				EDIT_TIMEOUT_MS,
				input,
			),
	};
}
