// Wire types of the HTTP API the editor reads and the event stream. They
// mirror SDD-003 section 2 (results), SDD-002 section A.5 (the diff), SDD-006
// section 3 (events) and SDD-004 section 10 (the plan window). The document
// types come from the generated contracts and are never rewritten here.
// SDD-012 section 3.2 plans generated/api.ts and generated/events.ts for
// these; until the OpenAPI and event schemas are generated they live here.

import type { ProjectDocument } from "@/generated/timeline";
import type { ProjectSummary } from "@/types";
import type { ProjectKind, TextSummary, Workflow } from "../../workflow/types";

export type ProjectState = "active" | "trashed";

export interface TimeValue {
	frame: number;
	seconds: number;
}

export interface ProjectCounts {
	tracks: number;
	items: number;
	assets: number;
	caption_words: number;
}

// GET /projects/{id}?detail=document (SDD-003 section 2.3).
export interface ProjectGetResult {
	project_id: string;
	name: string;
	standalone?: boolean;
	revision: number;
	state: ProjectState;
	width: number;
	height: number;
	fps: string;
	duration_frames: number;
	duration: TimeValue;
	counts: ProjectCounts;
	next_cursor: string | null;
	document?: ProjectDocument;
	text?: string;
	items?: readonly ProjectItem[];
}

export type JsonValue =
	| null
	| boolean
	| number
	| string
	| JsonValue[]
	| { [key: string]: JsonValue };

// One entry of a diff (SDD-002 section A.5). `updated` maps each changed
// top-level field to [before, after]; an absent side is null.
export type Change =
	| {
			kind:
				| "asset.added"
				| "asset.removed"
				| "track.added"
				| "track.removed"
				| "item.added"
				| "item.removed"
				| "font.added"
				| "font.removed";
			id: string;
			object: { [key: string]: JsonValue };
	  }
	| {
			kind:
				| "settings.updated"
				| "track.updated"
				| "item.updated"
				| "project.updated";
			id: string;
			changes: { [field: string]: [JsonValue, JsonValue] };
	  };

export interface OpEffect {
	index: number;
	op: string;
	effective: { [key: string]: JsonValue };
	created?: string[];
}

export interface LintFinding {
	code: string;
	severity: string;
	message: string;
	item?: string;
	[key: string]: unknown;
}

// A primitive an undo or redo left alone (SDD-005 section 12.3).
export interface SkippedOp {
	reason: string;
	fields?: string[];
	by_revision?: number;
	by_actor?: string;
}

// POST /projects/{id}/edit, undo and redo (SDD-003 sections 2.4 and 2.5).
export interface EditResult {
	project_id: string;
	revision: number;
	base_revision: number;
	applied: boolean;
	dry_run: boolean;
	replayed: boolean;
	actor: string;
	created: string[];
	effective: OpEffect[];
	diff: Change[];
	findings: LintFinding[];
	lint: { errors: number; warnings: number };
	description: string;
	kind?: "undo" | "redo";
	skipped?: SkippedOp[];
}

export interface EditRequest {
	operations: { op: string; args: { [key: string]: JsonValue } }[];
	base_revision: number;
	idempotency_key: string;
	dry_run?: boolean;
}

// The five events of SDD-006 section 3. `changed` replaces `diff` when the
// diff did not fit in one event.
export type ProjectEvent =
	| {
			name: "batch.committed";
			project_id: string;
			revision: number;
			base_revision: number;
			kind: "edit" | "undo" | "redo" | "migrate" | "import";
			actor: string;
			at: string;
			description: string;
			diff?: Change[];
			diff_truncated?: boolean;
			changed?: { kind: string; id: string }[];
			changed_more?: number;
			target_revision?: number;
			skipped_count?: number;
	  }
	| {
			name: "project.updated";
			project_id: string;
			state: ProjectState;
			at: string;
	  }
	| {
			name: "asset.updated";
			project_id: string;
			asset_id: string;
			state: "pending" | "ingesting" | "ready" | "failed";
			progress: number;
	  }
	| {
			name: "job.updated";
			project_id: string;
			job_id: string;
			kind: string;
			state: string;
			progress: number;
			message?: string;
	  }
	| {
			name: "resync.required";
			project_id: string;
			revision: number;
			reason: string;
	  }
	| {
			// A timeline this one uses as a composition changed (SDD-006 section
			// 3.3.1): `timeline_id` and `revision` are those of that timeline.
			name: "nested.updated";
			project_id: string;
			timeline_id: string;
			revision: number;
			at: string;
	  };

export const EVENT_NAMES = [
	"batch.committed",
	"project.updated",
	"asset.updated",
	"job.updated",
	"resync.required",
	"nested.updated",
] as const;

// The event of GET /images/{id}/events (SDD-006 section 12); `resync.required` is the one above.
export const IMAGE_EVENT_NAMES = ["image.updated"] as const;

// The part of PlanWindow (SDD-004 section 10) the timeline needs: the end of
// the project as the core computed it.
export interface PlanWindowHead {
	revision: number;
	from: number;
	to: number;
	end_frame: number;
}

// One value per frame from `first` to `last`, or a single number when the
// value is constant over them (SDD-004 section 10).
export type PerFrame = number | number[];

interface PlanLayerBase {
	// The timeline whose assets table names this layer's asset, for a layer that comes from a composition
	// (SDD-004 section 3.16); absent for a layer of the timeline being edited.
	timeline?: string;
	item: string;
	first: number;
	last: number;
	cx: PerFrame;
	cy: PerFrame;
	w: PerFrame;
	h: PerFrame;
	rotation: PerFrame;
	// The effective scale and opacity, keyframes and presets applied.
	scale: PerFrame;
	opacity: PerFrame;
	// The mix of SDD-004 section 3.8, constant over the item; absent is normal.
	blend?: PlanBlend;
	// The mask of SDD-004 section 3.9, constant over the item; absent without one.
	mask?: PlanMask;
	// The mask of each frame from `first` (a mask or null) when a mask property
	// is animated; it then replaces `mask`.
	masks?: (PlanMask | null)[];
	// The mirror of SDD-004 section 3.10, constant over the item; absent is off.
	flip_x?: boolean;
	flip_y?: boolean;
	// The pixel effects of SDD-004 section 3.13, constant over the item, in the
	// order of the item; absent without any. A shake is not here: the plan has
	// already moved the layer.
	effects?: PlanEffect[];
	// A whip, dip or wipe (SDD-004 section 3.2): one entry per frame from
	// `first`, null where there is none; a frame past the end has none.
	transition?: (PlanTransition | null)[];
	// The drop shadow and the outline of SDD-004 section 3.15, constant over
	// the item; absent without one.
	shadow?: PlanShadow;
	outline?: PlanOutline;
}

export interface PlanEffect {
	kind: "motion_blur" | "glow" | "vignette" | "grain" | "rgb_split";
	amount?: number;
	angle?: number;
	radius?: number;
	threshold?: number;
	softness?: number;
	size?: number;
	seed?: number;
}

export interface PlanTransition {
	kind: "whip" | "dip" | "wipe" | "glitch" | "light_leak";
	edge: "in" | "out";
	// The progress as 16.16 fixed point, strictly between 0 and 65536.
	p: number;
	// A dip: `#RRGGBB`, black when absent.
	color?: string;
	// A whip or a wipe: `left` when absent.
	direction?: "left" | "right" | "up" | "down";
}

export interface PlanMask {
	shape: "rect" | "ellipse";
	x: number;
	y: number;
	width: number;
	height: number;
	// The plan leaves out a feather of 0.
	feather?: number;
	invert?: boolean;
}

// The drop shadow of SDD-004 section 3.15. Lengths are project pixels.
export interface PlanShadow {
	color: string;
	opacity: number;
	dx: number;
	dy: number;
	blur: number;
}

// The outline of SDD-004 section 3.15. `width` is project pixels.
export interface PlanOutline {
	color: string;
	width: number;
}

export type PlanBlend = "normal" | "multiply" | "screen" | "overlay" | "add";

export interface PlanMediaLayer extends PlanLayerBase {
	kind: "media";
	asset: string;
	asset_kind: "video" | "image";
	source_seconds: number[];
	crop: [number, number, number, number];
	// The crop of each frame from `first` when a crop side is animated; it then
	// replaces `crop`.
	crops?: [number, number, number, number][];
	color_matrix: number[] | null;
	// The matrix of each frame from `first` (a matrix or null) when a colour
	// property is animated; it then replaces `color_matrix` (SDD-004 section 3.5).
	color_matrices?: (number[] | null)[];
	// The advanced colour of SDD-004 section 3.14, constant over the item.
	grade?: PlanGrade;
	// The lookup table of SDD-004 section 3.6; absent when its intensity is 0.
	lut?: PlanLut;
	// The filter of SDD-004 section 3.6 as a 3x4 matrix, and the blur as the
	// standard deviation in project pixels; both constant over the item.
	filter?: number[] | null;
	blur?: number;
	// The key of SDD-004 section 3.7, constant over the item; absent without one.
	chroma_key?: PlanChromaKey;
}

export type PlanHslRange =
	| "red"
	| "orange"
	| "yellow"
	| "green"
	| "cyan"
	| "blue"
	| "purple"
	| "magenta";

// The parameters are -1 to 1; the plan leaves out a 0.
export interface PlanHslBand {
	range: PlanHslRange;
	hue?: number;
	saturation?: number;
	lightness?: number;
}

export interface PlanWheel {
	// Degrees, 0 red, 120 green, 240 blue.
	hue: number;
	amount: number;
	luma: number;
}

export interface PlanCurvePoint {
	x: number;
	y: number;
}

export interface PlanRgb {
	r?: number;
	g?: number;
	b?: number;
}

export interface PlanGrade {
	hsl?: PlanHslBand[];
	// The lift, gamma and gain of SDD-004 section 3.18, integers -100 to 100;
	// an absent group or channel is 0. After the wheels, before the curves.
	lgg?: { lift?: PlanRgb; gamma?: PlanRgb; gain?: PlanRgb };
	wheels?: {
		shadows?: PlanWheel;
		midtones?: PlanWheel;
		highlights?: PlanWheel;
	};
	curves?: {
		master?: PlanCurvePoint[];
		red?: PlanCurvePoint[];
		green?: PlanCurvePoint[];
		blue?: PlanCurvePoint[];
	};
}

export interface PlanLut {
	asset: string;
	intensity: number;
}

export interface PlanChromaKey {
	color: string;
	similarity: number;
	smoothness: number;
	spill: number;
}

export interface PlanBitmapLayer extends PlanLayerBase {
	kind: "bitmap";
	bitmaps: { keys: string[]; index: number[] };
	natural: [number, number];
}

export type PlanLayer = PlanMediaLayer | PlanBitmapLayer;

// A composition drawn as one unit (SDD-004 section 3.16, SDD-013 section 3.12):
// the placement and look of a media layer of a picture of `group.width` by
// `group.height`, whose `crop` is the whole nested frame, and the layers of
// that frame, bottom first, with the series of the frames of the window.
export interface PlanGroupLayer extends PlanLayerBase {
	kind: "group";
	crop: [number, number, number, number];
	group: {
		width: number;
		height: number;
		layers: (PlanLayer | PlanGroupLayer)[];
	};
}

// What a window's `layers` holds: the layers an executor draws itself and the
// groups it draws through a surface of their own.
export type PlanWindowLayer = PlanLayer | PlanGroupLayer;

export interface PlanAudio {
	// As on a layer: the timeline that holds `asset` when the sound comes from a composition.
	timeline?: string;
	item: string;
	asset: string;
	first: number;
	last: number;
	// at the entry's first frame (SDD-004 section 10); see audioSourceSeconds
	source_seconds: number;
	// The mean speed when `speed_curve` is set (SDD-004 section 3.11).
	speed: number;
	speed_curve?: PlanSpeedRamp;
	// The item reads its source backwards (SDD-004 section 3.12).
	reverse?: boolean;
	gain: PerFrame;
	// The file of the item's processed sound (SDD-004 section 7.1): its key, the
	// timeline frame of its first sample and its length in frames.
	processed?: { key: string; start: number; frames: number };
}

// The ramp of a speed curve as the plan carries it: the points (`t` a fraction
// of the item, `speed` a fraction), the item's length in frames and the item
// frame at which the window starts.
export type SpeedEasing = "linear" | "ease_in" | "ease_out" | "ease_in_out";

export interface PlanSpeedRamp {
	points: {
		t: number;
		speed: { num: number; den: number };
		// How the speed goes to the next point; absent is linear.
		easing?: SpeedEasing;
	}[];
	item_frames: number;
	first_frame: number;
	// The speed of the composition the source sits in (SDD-004 section 7); the
	// plan of the window leaves a ramp that has one out, so it is not read here.
	time_scale?: { num: number; den: number };
}

// GET /projects/{id}/plan (SDD-004 section 10).
export interface PlanWindow extends PlanWindowHead {
	width: number;
	height: number;
	background: string;
	// True when settings.background is "transparent": `background` is then
	// #000000 and uncovered pixels stay clear (SDD-001).
	transparent?: boolean;
	safe_area: [number, number, number, number];
	layers: PlanWindowLayer[];
	audio: PlanAudio[];
}

// The envelope of SDD-002 section A.8, plus the HTTP status.
export interface ApiErrorBody {
	code: string;
	message: string;
	hint?: string;
	retryable: boolean;
	op_index?: number;
	path?: string;
	details?: { [key: string]: JsonValue };
	request_id?: string;
}

// Media, jobs and export (SDD-003 sections 2.6 and 2.8).
export type AssetState = "pending" | "ingesting" | "ready" | "failed";

export interface MediaEntry {
	asset_id: string;
	name: string;
	kind: "video" | "audio" | "image";
	state: AssetState;
	progress: number;
	duration_frames: number | null;
	duration_seconds: number | null;
	width?: number;
	height?: number;
	has_audio: boolean;
	trashed: boolean;
	strip?: {
		tile_w: number;
		tile_h: number;
		columns: number;
		count: number;
		interval_ms: number;
	};
	error?: ApiErrorBody;
}

export interface MediaListResult {
	project_id: string;
	assets: MediaEntry[];
	next_cursor: string | null;
	text: string;
}

export interface ImportedAsset {
	asset_id?: string;
	name: string;
	kind?: string;
	state: AssetState;
	progress: number;
	job_id?: string;
	deduplicated: boolean;
	error?: ApiErrorBody;
	// the earlier renders of the same animation that clips already use (SDD-011 section 15.4)
	replaces?: RenderOffer[];
}

export interface MediaImportResult {
	project_id: string;
	revision: number;
	assets: ImportedAsset[];
	failed: number;
	text: string;
}

export interface RenderOffer {
	asset_id: string;
	name: string;
	item_ids: string[];
}

// The origin a rendered file is imported with (SDD-011 section 15.2).
export interface RenderedOrigin {
	kind: "rendered_externally";
	source: string;
	engine?: string;
	engine_version?: string;
	render_key?: string;
}

export interface MotionRange {
	from?: string;
	until?: string;
	trackId?: string;
}

// What a render by an external motion engine must fit (SDD-011 section 15.1).
export interface MotionBrief {
	project_id: string;
	revision: number;
	from: TimeValue;
	until: TimeValue;
	width: number;
	height: number;
	frame_rate: { num: number; den: number };
	duration_frames: number;
	duration: TimeValue;
	safe_area: { x: number; y: number; width: number; height: number };
	margins: { left: number; right: number; top: number; bottom: number };
	needs_alpha: boolean;
	brand_kit: {
		logo?: string;
		colors?: Record<string, string>;
		fonts?: string[];
	};
	captions: { item_id: string; start: number; end: number; text: string }[];
	image_tokens: number;
	text: string;
}

export interface MotionMismatch {
	field: string;
	expected: string;
	found: string;
	hint: string;
}

// Whether a rendered file fits the brief (SDD-011 section 15.3).
export interface MotionCheck {
	project_id: string;
	revision: number;
	asset_id: string;
	asset_name: string;
	ok: boolean;
	mismatches: MotionMismatch[];
	width: number;
	height: number;
	frame_rate: { num: number; den: number };
	duration_frames: number;
	needs_alpha: boolean;
	text: string;
}

export interface MotionReplaceResult {
	project_id: string;
	revision: number;
	render_key: string;
	asset_id: string;
	replaced: string[];
	applied: boolean;
	dry_run: boolean;
}

export type JobState =
	| "waiting_approval"
	| "queued"
	| "waiting_approval"
	| "running"
	| "succeeded"
	| "failed"
	| "cancelled";

export interface ExportResult {
	revision: number;
	format?: string;
	path?: string;
	download_url: string;
	bytes: number;
	sha256?: string;
	duration: TimeValue;
	width: number;
	height: number;
	// The preset the export was made for, and the codec the file holds. When the
	// preset wanted a codec this machine cannot write, codec_fallback is the
	// codec it wanted and notes say so (SDD-004 section 8.3).
	preset?: string;
	video_codec?: string;
	codec_fallback?: string;
	notes?: string[];
}

// One export of a batch, read from its child job (SDD-004 section 8.4).
export interface BatchItem {
	index: number;
	preset?: string;
	format: string;
	codec?: string;
	job_id?: string;
	state: JobState;
	progress: number;
	result?: ExportResult;
	error?: ApiErrorBody;
}

export interface BatchResult {
	total: number;
	succeeded: number;
	failed: number;
	cancelled: number;
	items: BatchItem[];
}

// The arguments of a video_analysis job (SDD-004 section 3.19): the box is in ten-thousandths of the frame.
export interface VideoAnalysisArgs {
	asset_id: string;
	analysis: "stabilize" | "track" | "color";
	fps?: number;
	start_ms?: number;
	end_ms?: number;
	box?: { x: number; y: number; width: number; height: number };
	at_ms?: number;
}

export interface Job {
	job_id: string;
	kind: string;
	project_id: string | null;
	state: JobState;
	progress: number;
	message?: string;
	result?: {
		export?: ExportResult;
		batch?: BatchResult;
		transcribe?: { asset_id: string; language: string; words: number };
		face_track?: {
			asset_id: string;
			samples: number;
			faces: number;
			provider: string;
			fps: number;
		};
		video_analysis?: {
			asset_id: string;
			analysis: string;
			track: string;
			samples: number;
			fps: number;
		};
		generated?: GeneratedResult;
		publish?: PublishResult;
	};
	error?: ApiErrorBody;
	lint?: { errors: number; warnings: number };
	// A job of a kind that needs approval carries its approval request and, from the moment it exists, the
	// estimate the service made (SDD-016 section 6).
	approval_id?: string;
	estimate?: Money;
	actor: string;
	created_at: string;
	text: string;
}

// The files an image.generate or voice.generate job stored as assets (SDD-016 section 6.1).
export interface GeneratedItem {
	asset_id: string;
	hash: string;
	kind: string;
	bytes: number;
	state: string;
	revised_prompt?: string;
}

export interface GeneratedResult {
	provider: string;
	model: string;
	items: GeneratedItem[];
	requested: number;
	delivered: number;
	notes?: string[];
	cost: Money;
	// What an image.edit job did to the document (SDD-016 section 6.5).
	image?: {
		image_id: string;
		layer_id?: string;
		revision?: number;
		applied: boolean;
	};
}

// The bodies of POST /image/generate and POST /voice/generate.
export interface ImageGenerateRequest {
	project_id: string;
	connection_id: string;
	model: string;
	prompt: string;
	size?: string;
	count?: number;
	wait_ms?: number;
	dry_run?: boolean;
}

export interface VoiceGenerateRequest {
	project_id: string;
	connection_id: string;
	model: string;
	text: string;
	voice: string;
	language?: string;
	format?: string;
	wait_ms?: number;
	dry_run?: boolean;
}

// The body of POST /video/generate (SDD-016 section 6.4).
export interface VideoGenerateRequest {
	project_id: string;
	connection_id: string;
	model: string;
	prompt: string;
	seconds?: number;
	aspect?: string;
	first_frame?: string;
	wait_ms?: number;
	dry_run?: boolean;
}

export interface VoiceView {
	id: string;
	name: string;
	language?: string;
	source: "provider" | "documented";
}

export interface VoiceListResult {
	connection_id: string;
	provider: string;
	voices: VoiceView[];
}

export interface JobListResult {
	project_id: string;
	jobs: Job[];
	next_cursor: string | null;
	text: string;
}

// GET /projects/{id}/describe (SDD-003): the items of a production; the editor reads the timelines of it, to name
// the timeline a composition uses (SDD-001 section 3.5.1).
export interface ProjectDescribeResult {
	project_id: string;
	// The effective kind and the workflow the service computed (SDD-000 section 1, epic 78).
	kind?: ProjectKind;
	workflow?: Workflow;
	// The same facts a list of projects gives (SDD-005 section 5.12.4).
	text_summary?: TextSummary;
	next_post_at?: string | null;
	items: {
		id: string;
		kind: string;
		title: string;
		timeline_id?: string;
		state: string;
	}[];
}

export interface LintResult {
	project_id: string;
	revision: number;
	findings: LintFinding[];
	text: string;
	[key: string]: unknown;
}

// GET /commands and GET /commands/{name} (SDD-000 CommandHelp). The list has
// the summaries, one command has its schema, example and error codes.
export interface CommandSummary {
	name: string;
	scope: string;
	summary: string;
	internal?: boolean;
}

export interface CommandDetail extends CommandSummary {
	args_schema: Record<string, unknown>;
	description: string;
	errors: string[];
	example: Record<string, unknown>;
}

export interface CommandHelpResult {
	commands?: CommandSummary[];
	command?: CommandDetail;
	text: string;
}

// GET /projects/{id}/history (SDD-003 section 2.4).
export interface HistoryEntry {
	revision: number;
	actor: string;
	at: string;
	kind: string;
	changes: number;
	ops: string[];
	undo_of: number | null;
	undone_by: number | null;
	description: string;
	// True on the one step Undo or Redo would take for the caller.
	undoable_by_me: boolean;
	redoable_by_me: boolean;
}

export interface HistoryListResult {
	project_id: string;
	revision: number;
	entries: HistoryEntry[];
	next_cursor: string | null;
	text: string;
}

export interface HistoryQuery {
	actor?: string;
	cursor?: string;
	limit?: number;
}

// Revert, the diff of two revisions and checkpoints (SDD-003 section 2.5.1). The
// core classifies and words every change: `line` is shown as it comes.
export interface Checkpoint {
	name: string;
	note: string;
	revision: number;
	actor: string;
	at: string;
	auto: boolean;
}

export interface CheckpointListResult {
	project_id: string;
	revision: number;
	checkpoints: Checkpoint[];
	text: string;
}

export interface DiffEntry {
	verb: "added" | "removed" | "moved" | "trimmed" | "changed";
	noun: string;
	line: string;
}

export interface HistoryDiffResult {
	project_id: string;
	revision: number;
	from: number;
	to: number;
	count: number;
	entries: DiffEntry[];
	text: string;
}

export interface HistoryRevertResult extends Omit<EditResult, "kind"> {
	kind: "revert";
	target: number;
	same: boolean;
	text: string;
}

export interface RevertRequest {
	revision?: number;
	checkpoint?: string;
	// The revision the caller read; a change by another actor since then to what
	// the revert changes is E_REVISION_CONFLICT (SDD-002 A.7).
	base_revision?: number;
	dry_run?: boolean;
}

// GET /projects/{id}/media/{asset_id}: the facts and the text of one asset.
export interface MediaInspectResult {
	asset_id: string;
	kind: string;
	state: AssetState;
	progress: number;
	available: string[];
	probe?: Record<string, unknown>;
	loudness?: Record<string, unknown>;
	silences?: { start: TimeValue; end: TimeValue }[];
	strip?: {
		tile_w: number;
		tile_h: number;
		columns: number;
		count: number;
		interval_ms: number;
	};
	// The `zooms` section: the zooms in the scale keyframes of the clips that play the asset (SDD-025 section 17.8).
	zooms?: ClipZoom[];
	next_cursor: string | null;
	text: string;
}

// One zoom of a clip, in the time of the timeline; `n` counts the zooms of the clip from 1.
export interface ClipZoom {
	item_id: string;
	n: number;
	start: TimeValue;
	end: TimeValue;
}

export interface MediaInspectQuery {
	sections?: string[];
	minSilence?: string;
	cursor?: string;
	limit?: number;
}

// POST .../trash and .../restore.
export interface MediaStateResult {
	asset_id: string;
	state: string;
	text: string;
}

// GET /projects/{id}/snap-points (SDD-012 section 7.8).
export interface SnapPoint {
	frame: number;
	kind: "timeline_start" | "item_start" | "item_end" | "caption_word";
	item?: string;
	track?: string;
}

export interface SnapPointsResult {
	revision: number;
	points: SnapPoint[];
	// Per item id, in frames.
	limits: Record<string, { trim_start_min: number; trim_end_max: number }>;
}

export interface SnapPointsQuery {
	revision?: number;
	words?: boolean;
}

// Where an item of the timeline shows a word, in frames of the timeline, the end exclusive.
export interface TranscriptRange {
	item_id: string;
	track_id: string;
	start: number;
	end: number;
}

// A word of the transcript (SDD-023 section 5). `start` and `end` are frames of the asset; a word with no
// range was cut or lies outside every item.
export interface TranscriptWord {
	index: number;
	text: string;
	start: number;
	end: number;
	ranges: TranscriptRange[];
}

// GET /projects/{id}/transcript?asset_id=
export interface TranscriptViewResult {
	untrusted_notice?: string;
	project_id: string;
	revision: number;
	asset_id: string;
	language: string;
	words: TranscriptWord[];
	skipped_items: string[];
	text: string;
}

// A range of words a person may remove; asking for it removes nothing.
export interface TranscriptSuggestion {
	kind: "filler" | "repetition";
	strength: "strong" | "weak";
	from_word: number;
	to_word: number;
	text: string;
	start_ms: number;
	end_ms: number;
}

// GET /projects/{id}/transcript/fillers?asset_id=
export interface TranscriptFillersResult {
	untrusted_notice?: string;
	project_id: string;
	revision: number;
	asset_id: string;
	language: string;
	suggestions: TranscriptSuggestion[];
	// What was checked, so that an empty list is not read as "no fillers".
	rule: string;
	// Whether the language has a list of filler words; without one only repetitions were checked.
	filler_rules: boolean;
	text: string;
}

// GET /fonts: the bundled families and their weights.
export interface FontFamily {
	family: string;
	weights: number[];
}

// A font file of the font store, named by the hash `font.add` takes (VV-094).
export interface ImportedFont {
	hash: string;
	bytes: number;
}

export interface FontListResult {
	fonts: FontFamily[];
	imported: ImportedFont[];
}

// GET /assets: one file of the workspace by content (VV-117).
export interface LibraryAsset {
	hash: string;
	name: string;
	kind: string;
	// Null when the size is unknown (a file still importing or missing from the store): never 0.
	bytes: number | null;
	// The size in words, written by the service (SDD-011 section 14.9); empty when the size is unknown.
	size_text: string;
	state: LibraryState;
	width?: number;
	height?: number;
	duration_ms?: number;
	origin?: AssetOrigin;
	description?: string;
	reusable?: boolean;
	tags?: string[];
	// An audio file only: music, voice or effect; absent when the file has none.
	sound_kind?: SoundKind;
	created_by?: string;
	created_at?: string;
	projects: number;
	// Where a picture of the file is served from: a timeline that holds it and its id there.
	poster?: AssetPoster;
	uses?: AssetUse[];
}

// What a sound is for (SDD-011 section 14.12); a sound with none has no kind at all.
export type SoundKind = "music" | "voice" | "effect";

export type OriginKind =
	| "imported"
	| "generated"
	| "fetched_by_agent"
	| "rendered_externally";

// SDD-011 section 14.2. source, prompt and rights_note are untrusted text.
export interface AssetOrigin {
	kind: OriginKind;
	source?: string;
	provider?: string;
	model?: string;
	prompt?: string;
	cost_micros?: number;
	rights_note?: string;
}

export interface AssetPoster {
	timeline_id: string;
	asset_id: string;
}

export interface AssetUse {
	project_id: string;
	name: string;
	timelines: string[];
	asset_id: string;
	// Where this project uses the file (SDD-011 section 14.13).
	allocations?: AssetAllocation[];
}

export type AllocationTarget =
	| "timeline"
	| "image"
	| "project_pending"
	| "publication";

// One place a file is used: a timeline or a pending import of a project, or an image document, which belongs to no
// project (empty project_id and project_name).
export interface AssetAllocation {
	project_id: string;
	project_name: string;
	target_kind: AllocationTarget;
	target_id: string;
	target_title: string;
}

// What a library entry is on disk and in ingest (SDD-011 section 14.9).
export type LibraryState = "ready" | "importing" | "missing" | "failed";

export interface AssetListResult {
	assets: LibraryAsset[];
	total: number;
	// About every file that matches the filters, not the page (SDD-011 section 14.9).
	file_count: number;
	total_bytes: number;
	total_size_text: string;
	// How many of those files have no known size.
	unsized: number;
	next_cursor: string | null;
	// The tags of the files that match every filter but the tag, with how many files carry each (SDD-011 section
	// 14.11): the tag picker lists them.
	tags_in_use?: TagInUse[];
	text: string;
}

export interface TagInUse {
	tag: string;
	count: number;
}

// POST /assets/{hash}/reveal: the checked path of the stored file, for a person in local mode (SDD-011 section
// 14.10). `display` is the same path with control and bidirectional characters written out; draw that one.
export interface AssetRevealResult {
	path: string;
	display: string;
}

// The filters of GET /assets (SDD-011 section 14.4).
export interface AssetQuery {
	section?: "visual" | "video" | "audio";
	kind?: "image" | "video" | "audio" | "lut";
	tag?: string;
	sound_kind?: SoundKind;
	origin?: OriginKind;
	reusable?: boolean;
	text?: string;
	project?: string;
	cursor?: string;
	limit?: number;
}

// GET /assets/{hash}, PUT /assets/{hash} and POST /assets/{hash}/tags answer one entry.
export type AssetResult = LibraryAsset & {
	text: string;
	// Every place the file is used, and whether there is none ("Library only"); only GET /assets/{hash} says them.
	allocations?: AssetAllocation[];
	library_only?: boolean;
};

// POST /assets/upload and POST /assets/import (SDD-011 section 14.13).
export interface AssetImportResult {
	assets: {
		hash?: string;
		asset_id?: string;
		name: string;
		kind?: string;
		state: string;
		error?: { code: string; message: string; hint?: string };
	}[];
	imported: number;
	failed: number;
	save_to_library: boolean;
	project_id?: string;
	text: string;
}

export interface AssetUnlinkResult {
	hash: string;
	project_id?: string;
	in_library: boolean;
	allocations: number;
	text: string;
}

// What the person answered in the library copy modal, and where the file goes.
export interface AssetUploadOptions {
	save_to_library: boolean;
	project_id?: string;
	timeline_id?: string;
	wait_ms?: number;
}

export interface AssetInfoBody {
	description?: string;
	rights_note?: string;
	reusable?: boolean;
	// Sets the kind of an audio file; the empty string clears it.
	sound_kind?: SoundKind | "";
}

// GET /system (Doctor).
export interface DoctorCheck {
	name: string;
	ok: boolean;
	detail: string;
	hint?: string;
}

export interface SystemResult {
	version: string;
	api_version: string;
	mode: string;
	pid: number;
	started_at: string;
	workspace?: string;
	checks?: DoctorCheck[];
	text: string;
}

export interface SystemQuery {
	full?: boolean;
	verify?: boolean;
}

// GET /audit (admin scope).
export interface AuditEntry {
	id: number;
	at: string;
	actor: string;
	action: string;
	project_id?: string;
	subject_id?: string;
	details?: unknown;
}

export interface AuditListResult {
	entries: AuditEntry[];
	next_cursor: string | null;
}

export interface AuditQuery {
	projectId?: string;
	cursor?: string;
	limit?: number;
}

// GET /history and GET /projects/{id}/activity (read scope, epic 111).
export type ActivityActorKind = "human" | "agent" | "system";

export type ActivityDomain =
	| "project"
	| "video"
	| "image"
	| "asset"
	| "writing"
	| "publish"
	| "approval"
	| "agent"
	| "connection"
	| "account"
	| "workspace";

export interface ActivityEntry {
	id: string;
	at: string;
	actor: string;
	actor_kind: ActivityActorKind;
	actor_label: string;
	domain: ActivityDomain;
	action: string;
	project_id?: string;
	project_name?: string;
	subject_id?: string;
	subject_kind?: "video" | "image" | "text";
	revision?: number;
	details?: unknown;
}

export interface ActivityListResult {
	entries: ActivityEntry[];
	next_cursor: string | null;
}

export interface ActivityQuery {
	projectId?: string;
	actorKind?: "all" | ActivityActorKind;
	domain?: "all" | ActivityDomain;
	cursor?: string;
	limit?: number;
}

// GET /system/tools and POST /system/tools/install (admin scope).
export interface InstalledTool {
	name: string;
	kind: string;
	model?: string;
	version: string;
	sha256: string;
	path: string;
}

// An install set the person may choose, with what it costs and its licences, shown before anything is
// downloaded (SDD-024 section 3).
export interface ToolFile {
	name: string;
	bytes: number;
	host: string;
	license?: string;
}

export interface ToolOffer {
	name: string;
	files: ToolFile[];
	download_bytes: number;
	dataset?: string;
	published: boolean;
	installed: boolean;
}

// GET /projects/{id}/cuts (SDD-024 section 8): proposals only; nothing is changed until a person sends a batch.
export interface CutsProposal {
	n: number;
	start_ms: number;
	end_ms: number;
	words: number;
	face_share: number;
	score: number;
	title: string;
	batch: EditRequest["operations"];
}

// The one entry of `files` that places the asset in the new timeline under the id the batch uses.
export interface CutsMediaFile {
	hash: string;
	asset_id: string;
}

export interface CutsProposeResult {
	untrusted_notice?: string;
	project_id: string;
	revision: number;
	asset_id: string;
	media_file: CutsMediaFile;
	proposals: CutsProposal[];
	text: string;
}

export interface ToolsStatusResult {
	installed: InstalledTool[];
	offers: ToolOffer[];
	state: "idle" | "running" | "failed";
	done_bytes: number;
	total_bytes: number;
	error?: ApiErrorBody;
	text: string;
}

export interface InstallToolRequest {
	name: string;
	model?: string;
}

export interface InstallToolResult {
	state: string;
	files: ToolFile[];
	download_bytes: number;
	text: string;
}

// /keys: a browser session in network mode only.
export interface ApiKey {
	key_id: string;
	name: string;
	scopes: string[];
	project_id: string | null;
	created_at: string;
	last_used_at: string | null;
	expires_at: string | null;
	revoked_at: string | null;
}

export interface KeyCreateRequest {
	name: string;
	scopes: string[];
	project_id?: string;
	expires_in_days?: number;
}

export interface KeyCreateResult {
	key: ApiKey;
	secret: string;
}

export interface KeyListResult {
	keys: ApiKey[];
}

export type KeyRevokeResult = ApiKey;

// /connections (SDD-014): the destinations the user connected. A result never carries a
// credential, only secret_set.
export interface Connection {
	id: string;
	kind: string;
	label: string;
	endpoint: string;
	hosts: string[];
	accepts: string[];
	created_at: string;
	last_used_at: string | null;
	secret_set: boolean;
}

export interface ConnectionListResult {
	connections: Connection[];
}

// The outbound webhooks (SDD-022). A webhook never carries its signing secret; the creation and the rotation answer
// with it once.
export interface WebhookEvent {
	name: string;
	description: string;
}

export interface WebhookEventListResult {
	events: WebhookEvent[];
}

export interface WebhookLastDelivery {
	id: string;
	state: string;
	status: number;
	at: string;
}

export interface Webhook {
	id: string;
	name: string;
	url: string;
	events: string[];
	enabled: boolean;
	secret_set: boolean;
	created_at: string;
	updated_at: string;
	last_delivery: WebhookLastDelivery | null;
}

export interface WebhookListResult {
	webhooks: Webhook[];
}

export interface WebhookSecretResult extends Webhook {
	secret: string;
}

export interface WebhookCreateRequest {
	name: string;
	url: string;
	events: string[];
	enabled?: boolean;
}

export interface WebhookUpdateRequest {
	name?: string;
	url?: string;
	events?: string[];
	enabled?: boolean;
}

export interface WebhookAttempt {
	n: number;
	status: number;
	duration_ms: number;
	error?: string;
	response_bytes: number;
}

export interface WebhookDelivery {
	id: string;
	webhook_id: string;
	event: string;
	event_id: string;
	kind: string;
	state: string;
	attempts: number;
	max_attempts: number;
	last_status: number;
	last_error?: string;
	at: string;
	attempt_log: WebhookAttempt[];
}

export interface WebhookDeliveryListResult {
	deliveries: WebhookDelivery[];
}

export interface ConnectionCreateRequest {
	kind: string;
	label: string;
	endpoint: string;
	hosts?: string[];
	accepts: string[];
	secret: string;
}

export interface ConnectionTestResult {
	id: string;
	ok: boolean;
	status: number;
	message: string;
}

// The AI providers (SDD-016): the providers, the models each connection offers, and the price table a
// person edits. A result never carries a key. An amount is an integer in millionths of the currency
// unit for a million tokens; the page formats it and decides nothing.
export interface ProviderPrice {
	currency: string;
	input_micros_per_mtok: number;
	output_micros_per_mtok: number;
	// image, mchar or second for the price of one image, of a million characters of speech or of one second
	// of video; absent for tokens.
	unit?: "image" | "mchar" | "second";
	unit_micros?: number;
}

export interface PriceEntry extends ProviderPrice {
	provider: string;
	model: string;
}

export interface ProviderView {
	id: string;
	name: string;
	capabilities: string[];
	credential_kinds: string[];
	default_endpoint: string;
	docs_url: string;
	// The hosts the documentation names for the files the provider makes (SDD-016 section 2.5).
	media_hosts?: string[];
	connections: string[];
	// Those a provider chat may use: the service leaves out a ChatGPT sign-in, and all of them on a network server.
	chat_connections?: { id: string; label: string }[];
	// Those the provider could run a chat over but the service refuses, each with the reason it gives (SDD-017 section 14.5).
	chat_refused?: { id: string; label: string; reason: string }[];
}

export interface ProviderListResult {
	providers: ProviderView[];
	prices: PriceEntry[];
}

export type PriceSource = "user" | "catalogue" | "none";

export interface ModelView {
	id: string;
	name: string;
	context_tokens: number;
	output_tokens: number;
	price: ProviderPrice | null;
	price_source: PriceSource;
	// A hint of the adapter, never a rule: it orders what a picker shows.
	capability?: "text" | "image" | "voice" | "video";
	// The catalogue says it takes no tools, so the service refuses it for a chat.
	no_tools?: boolean;
	// The limits the provider documents for the model, laid over those of the product (SDD-016 section 5.6); absent
	// for a model that makes no image, clip or speech.
	limits?: ModelLimits;
}

export interface ModelLimits {
	image?: {
		prompt_chars: number;
		// Present only when the model makes just these sizes.
		sizes?: string[];
		min_side: number;
		max_side: number;
		max_count: number;
	};
	video?: {
		prompt_chars: number;
		// The prompt is counted in UTF-16 code units, so an emoji counts as two or more.
		prompt_utf16?: boolean;
		min_seconds: number;
		max_seconds: number;
		// Present only when the model makes just these lengths.
		lengths?: number[];
		aspects: string[];
		first_frame: boolean;
		// Present only when a first frame needs this length.
		first_frame_seconds?: number;
	};
	voice?: { text_chars: number; formats: string[] };
}

export interface ProviderModelsResult {
	connection_id: string;
	provider: string;
	models: ModelView[];
	fetched_at: string;
	cached: boolean;
}

export interface ProviderPriceSetRequest {
	provider: string;
	model: string;
	currency?: string;
	input_micros_per_mtok?: number;
	output_micros_per_mtok?: number;
	unit?: "image" | "mchar" | "second";
	unit_micros?: number;
}

export interface ProviderPricesResult {
	prices: PriceEntry[];
}

// The sign-in to an AI provider in the browser (SDD-016 section 12). A result never carries a token.
export interface ProviderSignInRequest {
	provider: string;
	label?: string;
	connection_id?: string;
	redirect_uri: string;
}

export interface ProviderSignInResult {
	connection_id: string;
	authorize_url: string;
}

export interface ProviderSignInCompleteRequest {
	state: string;
	code?: string;
	error?: string;
	client_id?: string;
}

export interface ProviderSignIn {
	connection_id: string;
	provider: string;
	label: string;
	account?: string;
	state: "ready" | "needs_sign_in";
}

export interface ProviderSignInListResult {
	sign_ins: ProviderSignIn[];
}

// The approval queue, its rules and the cost ceilings (SDD-015). An amount is an integer in
// millionths of the currency unit; the page formats it and adds nothing.
export interface Money {
	micros: number;
	currency: string;
}

export type ApprovalState = "pending" | "approved" | "rejected" | "expired";

export interface ApprovalRequest {
	id: string;
	actor: string;
	kind: string;
	// Text an agent or a job kind wrote: shown as text, never as markup.
	summary: string;
	connection_id: string | null;
	project_id: string | null;
	job_id: string | null;
	payload_ref: string;
	estimate: Money;
	state: ApprovalState;
	decided_by: string | null;
	rule_id: string | null;
	reason?: string;
	created_at: string;
	decided_at: string | null;
	expires_at: string;
}

// The screen recording of SDD-025. The dialog draws these members and sends commands; the states, the limits and
// who may start a capture are the service's.
export type RecordingState =
	| "prepared"
	| "recording"
	| "paused"
	| "finishing"
	| "ready"
	| "failed"
	| "cancelled";

export type RecordingReview = "pending" | "added" | "dismissed";

// A microphone or a camera. The name is text from outside, shown as text, never as markup.
export interface RecordingDevice {
	id: string;
	name: string;
	default: boolean;
}

export interface RecordingTrack {
	kind: "screen" | "camera" | "microphone" | "system";
	start_ms: number;
	duration_ms: number;
	bytes: number;
	lost?: boolean;
	asset_id?: string;
}

// The peaks of the sound tracks, 0 to 1000, while a recording runs.
export interface RecordingLevels {
	microphone: number;
	system: number;
}

// What ends a recording that runs and the free space of the disk, as the service reports them (SDD-025 section 21.4).
export interface RecordingLimits {
	max_seconds: number;
	max_bytes: number;
	min_free_bytes: number;
	free_bytes?: number;
}

export interface RecordingSourceInfo {
	id: string;
	// The title of a window: text from outside, shown as text, never as markup.
	name: string;
	width: number;
	height: number;
}

export interface RecordingSourcesResult {
	displays: RecordingSourceInfo[];
	windows: RecordingSourceInfo[];
	microphones: RecordingDevice[];
	cameras: RecordingDevice[];
	system_audio: boolean;
}

// Whether native capture is here, answered without an error (SDD-025 section 21.8): `reason` is a
// `details.reason` of E_CAPTURE_UNAVAILABLE, present only when `available` is false.
export interface CaptureState {
	available: boolean;
	reason?: string;
}

// A server older than `capture` does not send it: nobody said whether native capture is here.
export interface RecordingListResult {
	recordings: Recording[];
	capture?: CaptureState;
}

export interface RecordingStartRequest {
	project_id?: string;
	source?: { kind: "display" | "window"; id: string; name?: string };
	fps?: number;
	microphone?: string;
	system_audio?: boolean;
	camera?: string;
	events?: boolean;
	// A recording an agent or a person prepared: its stored plan is the request, and nothing else is sent
	// (SDD-025 section 19.2).
	recording_id?: string;
}

// What a person has still to start: the plan of a prepared recording (SDD-025 section 19.1). The notes are the
// text of whoever prepared it.
export interface RecordingPlan {
	// The display or window to record. The plan keeps no title: the dialog shows the one the helper gives this id.
	source_id: string;
	fps: number;
	microphone?: string;
	system_audio?: boolean;
	camera?: string;
	events?: boolean;
	script_id?: string;
	notes?: string;
}

export type RecordingMarkKind = "good" | "bad" | "mistake";

export interface RecordingMark {
	n: number;
	kind: RecordingMarkKind;
	at_ms: number;
	end_ms?: number;
	note?: string;
	actor: string;
	created_at: string;
}

export type ProposalState = "pending" | "accepted" | "rejected";

export interface RecordingCutRange {
	from_ms: number;
	to_ms: number;
	reason: string;
	decision?: "accepted" | "rejected";
}

// Cuts an agent or a person proposed. Nothing changes on a timeline until a person decides each range.
export interface RecordingProposal {
	proposal_id: string;
	state: ProposalState;
	actor: string;
	created_at: string;
	ranges: RecordingCutRange[];
	decided_by?: string;
	decided_at?: string;
	revision?: number;
}

export interface RecordingProposalDecideResult {
	recording: Recording;
	edit?: EditResult;
	text: string;
}

// A recording a browser captures and uploads (SDD-025 section 18). The server decides the order, the checksum and
// the limits; the browser only slices what it records and sends it.
export type RecordingContainer = "webm" | "mp4";
export type RecordingUploadKind = "screen" | "camera";

export interface RecordingUploadBeginRequest {
	project_id?: string;
	container: RecordingContainer;
	camera?: boolean;
	label?: string;
}

export interface RecordingUploadTrack {
	kind: RecordingUploadKind;
	next_index: number;
	bytes: number;
}

// Where a browser recording is while it receives chunks: what a client resumes from.
export interface RecordingUpload {
	container: string;
	max_chunk_bytes: number;
	tracks: RecordingUploadTrack[];
}

export interface RecordingUploadChunkResult {
	recording_id: string;
	track: string;
	index: number;
	next_index: number;
	duplicate: boolean;
	bytes: number;
	text: string;
}

export interface RecordingUploadFinishRequest {
	tracks?: { kind: RecordingUploadKind; chunks: number }[];
	elapsed_ms?: number;
}

export interface Recording {
	recording_id: string;
	project_id: string;
	// what the project is, as the service says; absent when it cannot be read (SDD-025 section 21.7). The name is text
	// from outside, shown as text, never as markup.
	project?: { name?: string; standalone: boolean };
	// the timeline the take is added to, placed on and opened in (SDD-025 section 21.2)
	timeline_id?: string;
	state: RecordingState;
	review?: RecordingReview;
	source: { kind: string; id?: string; name?: string };
	width?: number;
	height?: number;
	fps: number;
	encoder?: string;
	duration_ms: number;
	frames: number;
	dropped: number;
	bytes: number;
	stop_reason?: string;
	error?: { code: string; message: string };
	asset_id?: string;
	tracks?: RecordingTrack[];
	events_count?: number;
	levels?: RecordingLevels;
	limits?: RecordingLimits;
	upload?: RecordingUpload;
	plan?: RecordingPlan;
	marks?: RecordingMark[];
	proposals?: RecordingProposal[];
	actor: string;
	created_at: string;
	text: string;
}

export interface ApprovalListResult {
	requests: ApprovalRequest[];
	next_cursor: string | null;
	total: number;
	text: string;
}

export interface ApprovalRule {
	id: string;
	kind: string;
	connection_id: string | null;
	project_id: string | null;
	currency?: string;
	per_item_micros: number | null;
	per_day_micros: number | null;
	enabled: boolean;
	created_by: string;
	created_at: string;
}

export interface ApprovalRuleListResult {
	rules: ApprovalRule[];
}

export interface ApprovalRuleSetRequest {
	id?: string;
	kind: string;
	connection_id?: string;
	project_id?: string;
	currency?: string;
	per_item_micros?: number;
	per_day_micros?: number;
	enabled?: boolean;
}

export interface CostCeiling {
	project_id: string | null;
	currency: string;
	per_item_micros: number | null;
	per_day_micros: number | null;
	updated_by: string;
	updated_at: string;
}

export interface CostLine {
	scope: "workspace" | "project";
	project_id?: string;
	currency: string;
	micros: number;
}

export interface CostTotal {
	day: string;
	connection_id?: string;
	project_id?: string;
	currency: string;
	micros: number;
}

export interface CostSummary {
	ceilings: CostCeiling[];
	today: CostLine[];
	day: string;
	days: CostTotal[];
}

export interface CostCeilingSetRequest {
	project_id?: string;
	currency: string;
	per_item_micros?: number;
	per_day_micros?: number;
}

// The events of GET /approvals/events: the data of each is an ApprovalRequest.
export const APPROVAL_EVENT_NAMES = [
	"approval.requested",
	"approval.decided",
] as const;

// The event of GET /publications/events: the data is a publication with its targets (SDD-020 section 29).
export const PUBLICATION_EVENT_NAMES = ["publication.updated"] as const;

// GET /users: an administrator session only (SDD-007 section 4.1 item 2). The
// editor reads it once, to show the name of the actors `user:<id>`.
export interface UserSummary {
	user_id: string;
	email: string;
	role: string;
	disabled: boolean;
}

export interface UserListResult {
	users: UserSummary[];
}

// /templates (SDD-003 section 2.9). Every text of a template is untrusted: an
// imported file can carry anything.
export interface SlotInfo {
	name: string;
	kind: "media" | "text" | "caption";
	required: boolean;
	description: string;
	duration_policy?: string;
}

export interface TemplateSummary {
	template_id: string;
	name: string;
	description: string;
	slots: SlotInfo[];
	colors?: { [name: string]: string };
	width: number;
	height: number;
	duration: TimeValue;
}

export interface TemplateListResult {
	templates: TemplateSummary[];
	next_cursor: string | null;
	text: string;
}

export interface TemplateResult {
	template: TemplateSummary;
	// True when an import found the same content already stored (VV-128).
	deduplicated?: boolean;
	text: string;
}

export interface TemplateSaveRequest {
	project_id: string;
	name: string;
	description?: string;
}

export interface TemplateInstantiateRequest {
	name: string;
	fill?: { [slot: string]: { asset_id: string } | { text: string } };
	// Names of template colours that take the brand kit colour, and kit families
	// added to the fonts of the project (SDD-005 section 5.11).
	brand_colors?: string[];
	brand_fonts?: string[];
}

export interface TemplateInstantiateResult {
	project_id: string;
	revision: number;
	unfilled: string[];
	findings: LintFinding[];
	text: string;
}

// GET /projects?state=trashed and POST /projects/{id}/trash or /restore.
export interface ProjectListResult {
	projects: ProjectSummary[];
	next_cursor: string | null;
	text: string;
}

// The SMART goal of a project and its context (SDD-005 section 5.12.2); the core owns the rules.
export interface ProjectGoal {
	specific: string;
	measurable: string;
	achievable: string;
	relevant: string;
	time_bound: string;
	due: string;
}

export interface ProjectContextInput {
	name: string;
	description: string;
	goal: ProjectGoal;
}

// PATCH /projects/{id}: a member that is left out is kept.
export interface ProjectUpdateResult {
	project_id: string;
	name: string;
	description: string;
	goal: ProjectGoal;
	complete: boolean;
	updated: boolean;
	text: string;
}

// POST /projects.
export interface ProjectCreateResult {
	project_id: string;
	name: string;
	text: string;
}

// An item of a project as a production (SDD-005 section 16.1): the commands and the answers are the service's.
export type ProjectItemKind = "brief" | "text" | "timeline" | "output";

export interface ProjectItem {
	id: string;
	kind: ProjectItemKind;
	title: string;
	position: number;
	state: "active" | "trashed";
	timeline_id?: string;
	job_id?: string;
	format?: string;
	text?: string;
	// A text item: script, copy or caption (SDD-019).
	text_kind?: "script" | "copy" | "caption" | "post";
	updated_at: string;
}

export interface ProjectItemResult {
	project_id: string;
	item: ProjectItem;
	text: string;
}

// What a project is meant to become when it is created; the service reads anything but these four as invalid.
export type ProjectCreateKind = ProjectKind;

// The answer of the skip of a step: the workflow after the change.
export interface ProjectStepSkipResult {
	project_id: string;
	workflow: Workflow;
	changed: boolean;
	text: string;
}

export interface ProjectItemAddRequest {
	kind: "text" | "timeline";
	title: string;
	text?: string;
	// A text item: script, copy, caption or post (SDD-019).
	text_kind?: "script" | "copy" | "caption" | "post";
	preset?: string;
}

export interface BriefResult {
	project_id: string;
	item_id?: string;
	text: string;
}

// The guided briefing (SDD-005 section 5.12.1): the questions are the core's, the page only draws them.
export interface BriefingQuestion {
	id: string;
	heading: string;
	text: string;
	kind: "text" | "choice" | "seconds" | "words" | "date";
	required: boolean;
	options?: string[];
	max_chars?: number;
	min?: number;
	max?: number;
}

export interface BriefingAnswer {
	id: string;
	value: string;
}

export interface BriefingQuestionsResult {
	project_id?: string;
	// The set the questions belong to: short, commercial, long, text or image.
	production_kind: string;
	questions: BriefingQuestion[];
	has_brief: boolean;
	guided: boolean;
	answers?: BriefingAnswer[];
	text: string;
}

export interface ProjectStateResult {
	project_id: string;
	state: ProjectState;
	text: string;
}

// POST /auth/login and /auth/logout (network mode, SDD-007 section 4.1).
export interface SessionResult {
	user_id: number;
	email: string;
	role: string;
	scopes: string[];
}

// The local account (ADR-0052, SDD-007 section 3.9). The state is what the server says; the page computes
// nothing about the rules: a refused field comes back as `details.fields`.
export type AccountStateName = "none" | "locked" | "unlocked";

export interface AccountState {
	state: AccountStateName;
	username?: string;
	idle_lock_minutes?: number;
}

export interface AccountCreateRequest {
	username: string;
	email: string;
	password: string;
	confirmation: string;
}

export interface AccountCreated {
	recovery_key: string;
	/** A folder with a copy of the workspace in clear text, when an adoption left one. */
	former_folder?: string;
}

/** The answer of a new recovery key: shown once, it replaces the earlier key. */
export interface AccountRecoveryKey {
	recovery_key: string;
}

export interface AccountFieldProblem {
	field: string;
	reason: string;
}

// The brand kit and the font import (SDD-005 section 5.11, SDD-007 section 7.7).
export interface BrandFontFile {
	weight: number;
	hash: string;
}

export interface BrandFont {
	files: BrandFontFile[];
}

export interface BrandKitBody {
	logo?: string;
	colors?: { [name: string]: string };
	fonts?: { [family: string]: BrandFont };
}

export interface BrandKit extends BrandKitBody {
	updated_ms?: number;
	text: string;
}

export interface FontImportResult {
	hash: string;
	bytes: number;
	deduplicated: boolean;
	text: string;
}

// The export options of JobStart (SDD-003 section 2.8, P3-SRV-005): which of
// them the server accepts is read from its schema, never assumed.
export interface ExportOptions {
	format?: string;
	// A time with a unit (`120f`): the part of the timeline to render.
	start?: string;
	end?: string;
	// The time of the frame of a png export (`120f`).
	at?: string;
	// h264, hevc or av1, for an mp4 export; absent is the choice of the preset or H.264.
	codec?: string;
}

// One platform preset of GET /export-presets (SDD-004 section 8.2): the limits are
// the core's, the browser only shows them.
export interface ExportPreset {
	id: string;
	network: string;
	placement: string;
	label: string;
	container: string;
	codecs: string[];
	limits: {
		min_duration_ms?: number;
		max_duration_ms?: number;
		min_fps?: number;
		max_fps?: number;
		min_width?: number;
		min_height?: number;
		max_width?: number;
		max_height?: number;
		aspect_ratio?: string;
		max_bytes?: number;
		max_video_kbps?: number;
	};
	targets: {
		width: number;
		height: number;
		video_kbps: number;
		audio_kbps: number;
	};
	sources: { url: string; read: string; says: string }[];
}

export interface CodecAvailability {
	codec: string;
	available: boolean;
	encoder?: string;
	reason?: string;
}

export interface ExportPresetListResult {
	presets: ExportPreset[];
	codecs?: CodecAvailability[];
	text: string;
}

export interface ExportFinding {
	code: string;
	severity: string;
	message: string;
	limit: string;
	got: string;
}

// GET /projects/{id}/audio-measure: the sound of an item or a range, before and after its audio processors
// (SDD-004 section 7.1). A level is null when the audio has none (silence, or under 0.4 s).
export interface AudioLevels {
	integrated_lufs: number | null;
	true_peak_dbtp: number | null;
	noise_floor_dbfs: number;
	speech_to_noise_db: number | null;
}

export interface AudioMeasureResult {
	project_id: string;
	revision: number;
	item_id?: string;
	start_frame: number;
	end_frame: number;
	seconds: number;
	before: AudioLevels;
	after: AudioLevels;
	text: string;
}

export interface AudioMeasureQuery {
	itemId?: string;
	start?: string;
	end?: string;
}

// GET /projects/{id}/export-check: what does not fit a preset, with the exact limit.
export interface ExportCheckResult {
	project_id: string;
	revision: number;
	preset: string;
	ok: boolean;
	findings: ExportFinding[];
	duration_ms: number;
	estimated_bytes: number;
	text: string;
}

// One export of a batch request.
export interface ExportBatchItem {
	preset?: string;
	format?: string;
	codec?: string;
	start?: string;
	end?: string;
}

export interface ExportCapabilities {
	formats: string[];
	// The schema lists `start` and `end`, so the dialog may export a range.
	range: boolean;
}

// POST /projects/import answers 201 with the project it made.
export interface BundleImportResult {
	project_id: string;
	name: string;
	revision: number;
	text: string;
}

// The hosted agent chat (SDD-017). Every text in these types was written by an agent or by a
// person and is shown as text, never as markup.
export type ChatState =
	| "starting"
	| "idle"
	| "running"
	| "awaiting_permission"
	| "ended";

export interface ChatSession {
	id: string;
	project_id: string;
	profile: string;
	state: ChatState;
	end_reason?: string;
	title: string;
	created_at: string;
	updated_at: string;
	ended_at?: string;
	event_count: number;
	live: boolean;
	// a provider session (SDD-017 section 14): its mode, model, budget and what is left of it
	mode?: "local_acp" | "oauth" | "api_key";
	model?: string;
	budget_request_id?: string;
	budget_micros?: number;
	budget_left_micros?: number;
	budget_currency?: string;
}

export interface ChatToolCall {
	tool_call_id: string;
	title: string;
	tool_kind?: string;
	action?: string;
	status: "pending" | "in_progress" | "completed" | "failed";
	output?: string;
}

export interface ChatPermissionOption {
	option_id: string;
	name: string;
	kind: "allow_once" | "allow_always" | "reject_once" | "reject_always";
}

export interface ChatPermission {
	request_id: string;
	tool_call_id?: string;
	title?: string;
	tool_kind?: string;
	options?: ChatPermissionOption[];
	answer?: "allow" | "reject" | "cancel";
}

export type ChatEventKind =
	| "user_message"
	| "agent_message"
	| "agent_thought"
	| "tool_call"
	| "permission_request"
	| "permission_answer"
	| "plan"
	| "notice"
	| "state"
	| "skill_loaded";

// One entry of a transcript and one frame of GET /chat/sessions/{id}/events. A frame with
// `append` continues the text of the event with the same `seq`.
export interface ChatEvent {
	seq: number;
	kind: ChatEventKind;
	at: string;
	text?: string;
	append?: boolean;
	tool?: ChatToolCall;
	permission?: ChatPermission;
	state?: { state: ChatState; end_reason?: string };
	// for skill_loaded: the skill the agent read (its name is text from the library)
	skill?: { name: string; hash?: string };
}

// What a session is doing, told by the service (GET /chat/sessions/{id}/activity, SDD-017 section 8.1). The
// UI draws it and computes none of it. `skill.name` and every `title` are untrusted text.
export interface ChatActivity {
	session_id: string;
	state: ChatState;
	// loaded: read in this session (never "followed"); available: a reviewed skill exists, none was read
	skill: { name: string; state: "loaded" | "available" | "none" };
	skills_loaded: { name: string; hash?: string; at: string }[];
	tool: {
		title: string;
		// set for a tool of Stuarty's own MCP server, with the key of its plain description
		technical_name?: string;
		action?: string;
		description_key?: string;
		status: "pending" | "in_progress" | "completed" | "failed";
		// true when only the agent's own title is known
		from_agent: boolean;
	} | null;
	updated_at: string;
	untrusted_notice: string;
}

export type InboxSource = "chat" | "approval";
export type InboxState =
	| "waiting"
	| "approved"
	| "rejected"
	| "expired"
	| "cancelled";
export type InboxUndo = "can" | "cannot" | "not_verified";

// One request that waits for a person, or one answered last, from the chat or from the approval queue
// (GET /inbox, SDD-015 section 4.1). The UI draws it and decides nothing from it: a row is answered where
// its source is answered. agent, skill, tool, summary, item and destination are text an agent wrote.
export interface InboxRow {
	id: string;
	source: InboxSource;
	source_id: string;
	state: InboxState;
	agent: string;
	skill: string;
	tool: string;
	summary: string;
	// the message key of the plain description of a tool of Stuarty; empty for any other
	action_key: string;
	item: string;
	destination: string;
	// the estimate of an approval; null for a permission, which has none
	cost: Money | null;
	// what the service can say about undoing the action (D-140): "can" only when Stuarty proves it,
	// "cannot" for an approval, "not_verified" for every chat permission
	undo: InboxUndo;
	project_id: string;
	// the chat session that holds the request; empty for an approval
	session_id: string;
	created_at: string;
	answered_at: string | null;
}

export interface InboxList {
	rows: InboxRow[];
	waiting: number;
	untrusted_notice?: string;
}

// The event of GET /inbox/events: the data is the whole list as the caller reads it.
export const INBOX_EVENT_NAMES = ["inbox.snapshot"] as const;

export interface ChatTranscriptResult {
	session: ChatSession;
	events?: ChatEvent[];
	next_after?: number;
	markdown?: string;
}

export interface ChatSessionListResult {
	sessions: ChatSession[];
}

export interface AgentProfile {
	name: string;
	command: string;
	args: string[];
	// local_acp for a local agent; oauth or api_key for a provider profile, which names a connection and a model
	mode?: "local_acp" | "oauth" | "api_key";
	connection_id?: string;
	model?: string;
	created_by: string;
	created_at: string;
	updated_at: string;
}

export interface AgentSuggestion {
	name: string;
	title: string;
	executables: string[];
	args: string[];
	install: string;
	found: boolean;
	found_path?: string;
}

export interface AgentProfileListResult {
	profiles: AgentProfile[];
	suggestions: AgentSuggestion[];
	can_write: boolean;
	available: boolean;
}

// The event of GET /chat/sessions/{id}/events: the data is a ChatEvent.
export const CHAT_EVENT_NAMES = ["chat.event"] as const;

// The social networks and publishing (SDD-020). No result carries a credential.
export interface SocialLimits {
	title_max: number;
	description_max_bytes: number;
	tags_max_chars: number;
	file_max_bytes: number;
	formats: string[];
	// What the network takes besides the video; the dialog asks only for these (SDD-020 section 18).
	thumbnail_formats?: string[];
	visibilities?: string[];
	needs_kids_declaration?: boolean;
	source: string;
	read: string;
}

export interface SocialNetwork {
	network: string;
	name: string;
	publishes: string[];
	limits: SocialLimits;
	// The network takes a flag that says the video has synthetic content.
	ai_disclosure?: boolean;
	// What a post costs on a network that charges for one (X), as the service has it.
	price?: SocialPrice;
	// The network takes the file as a draft to be finished in its own app (TikTok): it ends sent_as_draft.
	draft?: boolean;
	endpoint: string;
	hosts: string[];
	scopes: string[];
	guide: string;
	guide_read: string;
}

// Amounts in millionths of the currency, with the page they were read from, the date, and the date a person
// edited them (SDD-020 section 35).
export interface SocialPrice {
	currency: string;
	post_micros: number;
	link_micros: number;
	source: string;
	read: string;
	edited?: string;
}

export interface SocialPriceRequest {
	connection_id: string;
	post_micros: number;
	link_micros: number;
}

export interface SocialNetworkListResult {
	networks: SocialNetwork[];
	redirect_path: string;
}

export interface SocialConnectRequest {
	network: string;
	label?: string;
	client_id?: string;
	client_secret?: string;
	connection_id?: string;
	redirect_uri: string;
}

export interface SocialConnectResult {
	connection_id: string;
	authorize_url: string;
}

export interface SocialCompleteRequest {
	state: string;
	code?: string;
	error?: string;
}

export interface SocialAccount {
	connection_id: string;
	network: string;
	label: string;
	account_id?: string;
	account_title?: string;
	// needs_account: the sign-in reached several accounts and a person has not chosen one (SDD-020 section 17).
	state: "ready" | "needs_sign_in" | "needs_account";
	choices?: SocialChoice[];
	price?: SocialPrice;
}

export interface SocialChoice {
	id: string;
	title: string;
}

export interface SocialSelectRequest {
	connection_id: string;
	account_id: string;
}

export interface SocialAccountListResult {
	accounts: SocialAccount[];
}

export interface PublishRequest {
	project_id: string;
	connection_id: string;
	export: string;
	thumbnail?: string;
	title: string;
	description?: string;
	tags?: string[];
	visibility?: string;
	made_for_kids?: boolean;
	ai_disclosure?: boolean;
}

export interface PublishIssue {
	path: string;
	code: string;
	message: string;
}

export interface PublishValidateResult {
	network: string;
	state: "prepared" | "invalid";
	issues: PublishIssue[];
	summary?: string;
}

export interface PublishResult {
	network: string;
	connection_id: string;
	remote_id: string;
	url: string;
	state: "processing" | "published";
	thumbnail_error?: string;
}

export interface StandaloneVideoCreateRequest {
	name?: string;
	preset?: "9:16" | "16:9" | "1:1" | "4:5";
	fps?: string;
	path?: string;
	asset_hash?: string;
	wait_ms?: number;
}

export interface StandaloneVideoResult {
	project_id: string;
	timeline_id: string;
	name: string;
	standalone: boolean;
	revision: number;
	width: number;
	height: number;
	fps: string;
	track_id?: string;
	asset_id?: string;
	asset_hash?: string;
	asset_state?: string;
	clip_id?: string;
	job_id?: string;
	created: boolean;
	text: string;
}

export interface StandalonePromoteRequest extends ProjectContextInput {
	kind?: ProjectCreateKind;
}
