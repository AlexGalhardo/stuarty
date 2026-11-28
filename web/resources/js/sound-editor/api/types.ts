import type { Checkpoint } from "../../editor/api/types";

export type { Checkpoint };

// The read model of an audio document and the answers of /api/v1/audio-docs (SDD-026 sections 2, 5 and 9). The
// browser draws these and sends commands; it computes no edit result (SDD-012 section 26).

export interface SoundFx {
	id: string;
	kind: string;
	enabled: boolean;
	params?: Record<string, number>;
}

export interface SoundPoint {
	at: number;
	value: number;
}

export interface SoundClip {
	id: string;
	asset: string;
	start: number;
	source_in: number;
	length: number;
	gain_db: number;
	fade_in: number;
	fade_out: number;
	reverse: boolean;
	speed: number;
}

export interface SoundTrack {
	id: string;
	name: string;
	kind: "voice" | "music" | "sfx" | "bus";
	order: number;
	gain_db: number;
	pan: number;
	mute: boolean;
	solo: boolean;
	locked: boolean;
	volume?: SoundPoint[];
	pan_env?: SoundPoint[];
	fx?: SoundFx[];
	clips: SoundClip[];
}

export interface SoundMarker {
	id: string;
	at: number;
	name: string;
	chapter: boolean;
}

export interface SoundMaster {
	fx?: SoundFx[];
	gain_db: number;
	target_lufs: number | null;
	ceiling_dbtp: number;
}

export interface SoundAssetRef {
	name: string;
	samples: number;
	channels: number;
}

// The document as the server stores it, with the fields the screen reads.
export interface SoundDocumentBody {
	schema_version: number;
	id: string;
	name: string;
	sample_rate: number;
	tracks: SoundTrack[];
	master: SoundMaster;
	markers: SoundMarker[];
	assets?: Record<string, SoundAssetRef>;
}

export interface Finding {
	code: string;
	severity: "error" | "warning";
	item?: string;
	message: string;
	hint: string;
}

export interface LintTotals {
	errors: number;
	warnings: number;
}

// GET /audio-docs/{id}: the document, its revision and the lint findings.
export interface SoundDocument {
	sound_id: string;
	revision: number;
	name: string;
	sample_rate: number;
	duration_ms: number;
	project_id: string | null;
	document: SoundDocumentBody;
	findings: Finding[];
	lint: LintTotals;
	text: string;
}

export interface SoundOperation {
	op: string;
	args: Record<string, unknown>;
}

export interface SoundEditResult {
	sound_id: string;
	revision: number;
	base_revision: number;
	applied: boolean;
	dry_run: boolean;
	replayed: boolean;
	created: string[];
	findings: Finding[];
	lint: LintTotals;
	description: string;
}

export interface SoundSummary {
	sound_id: string;
	name: string;
	revision: number;
	sample_rate: number;
	duration_samples: number;
	duration_ms: number;
	tracks: number;
	project_id: string | null;
	updated_ms: number;
}

export interface SoundListResult {
	sounds: SoundSummary[];
	next_cursor: string | null;
	text: string;
}

export interface SoundCreateResult {
	state: "ready" | "pending";
	sound_id?: string;
	revision?: number;
	clip_id?: string;
	track_id?: string;
	hash?: string;
	job_id?: string;
	applied: boolean;
	project_id?: string;
	findings: Finding[];
	text: string;
}

export interface Loudness {
	integrated_lufs: number | null;
	true_peak_dbtp: number | null;
	noise_floor_dbfs: number;
	speech_to_noise_db: number | null;
	lra: number;
}

export interface LevelPoint {
	momentary: number | null;
	short_term: number | null;
	true_peak_dbtp: number | null;
	spectrum?: number[];
}

export interface SoundAnalyzeResult {
	sound_id: string;
	revision: number;
	duration_ms: number;
	loudness: Loudness;
	series?: LevelPoint[];
	response?: number[];
	frequency?: number[];
	findings: Finding[];
	text: string;
}

export interface SoundWaveformResult {
	sound_id: string;
	revision: number;
	from: number;
	until: number;
	min: number[];
	max: number[];
}

export interface SoundSpectrogramResult {
	sound_id: string;
	revision: number;
	from: number;
	until: number;
	columns: number;
	bins: number;
	// One base64 string per column, the lowest frequency first.
	data: string[];
}

export interface SoundExportOptions {
	format: "wav" | "flac" | "mp3" | "aac" | "opus";
	bit_depth?: number;
	bitrate_kbps?: number;
	vbr_quality?: number;
	title?: string;
	artist?: string;
	album?: string;
	date?: string;
	comment?: string;
	to_library?: boolean;
}

export interface SoundVerified {
	codec: string;
	sample_rate: number;
	chapters: number;
}

export interface SoundExportResult {
	sound_id: string;
	revision: number;
	format: string;
	file: string;
	path: string;
	bytes: number;
	duration_ms: number;
	chapters: number;
	measured: Loudness;
	final: Loudness;
	gain_db: number;
	passes: number;
	verified: SoundVerified;
	asset?: string;
	findings: Finding[];
	text: string;
}

export interface SoundHistoryEntry {
	revision: number;
	kind: string;
	actor: string;
	at_ms: number;
	description: string;
}

export interface SoundHistoryResult {
	sound_id: string;
	revision: number;
	entries: SoundHistoryEntry[];
}

export interface SoundCheckpointListResult {
	sound_id: string;
	revision: number;
	checkpoints: Checkpoint[];
}

export interface SoundImportRequest {
	sound_id?: string;
	track_id?: string;
	start?: number;
	name?: string;
	base_revision?: number;
	wait_ms?: number;
	project_id?: string;
}
