import { callJson, type Transport } from "@/lib/api";
import { ApiError } from "../../editor/api/errors";
import type {
	Checkpoint,
	SoundAnalyzeResult,
	SoundCheckpointListResult,
	SoundCreateResult,
	SoundDocument,
	SoundEditResult,
	SoundExportOptions,
	SoundExportResult,
	SoundHistoryResult,
	SoundImportRequest,
	SoundListResult,
	SoundOperation,
	SoundSpectrogramResult,
	SoundWaveformResult,
} from "./types";

// Timeouts of SDD-012 section 4.3 item 4. A render (analysis, waveform of a mix, export) reads and mixes audio,
// so it gets the longer ones.
const READ_TIMEOUT_MS = 10_000;
const EDIT_TIMEOUT_MS = 30_000;
const RENDER_TIMEOUT_MS = 60_000;
const EXPORT_TIMEOUT_MS = 180_000;
// An import waits for the ingest of the file, up to 25 seconds on the server (SDD-026 section 9).
const IMPORT_TIMEOUT_MS = 40_000;

export const API_BASE = "/api/v1";

// A caller has two renders at once on the server; a third is `E_QUEUE_FULL` and retryable (SDD-007 section 4.4). The
// reads that render the mix ask again, a little later, up to this many times.
const BUSY_RETRIES = 3;
const BUSY_DELAY_MS = 400;

// One typed function per call of the Sound Editor (SDD-012 section 26). The only place of the editor that reaches
// the network.
export interface SoundApi {
	list(projectId?: string): Promise<SoundListResult>;
	create(request: {
		name?: string;
		hash?: string;
		path?: string;
		sample_rate?: number;
		project_id?: string;
		wait_ms?: number;
	}): Promise<SoundCreateResult>;
	describe(id: string, signal?: AbortSignal): Promise<SoundDocument>;
	edit(
		id: string,
		baseRevision: number,
		operations: readonly SoundOperation[],
	): Promise<SoundEditResult>;
	undo(id: string): Promise<SoundEditResult>;
	redo(id: string): Promise<SoundEditResult>;
	exportSound(
		id: string,
		options: SoundExportOptions,
	): Promise<SoundExportResult>;
	analyze(
		id: string,
		options?: { series?: boolean; fxId?: string },
	): Promise<SoundAnalyzeResult>;
	waveform(
		id: string,
		options: { from: number; until: number; buckets: number; clipId?: string },
	): Promise<SoundWaveformResult>;
	spectrogram(
		id: string,
		options: { from: number; until: number; columns: number; bins: number },
	): Promise<SoundSpectrogramResult>;
	history(id: string, limit?: number): Promise<SoundHistoryResult>;
	checkpoints(id: string): Promise<SoundCheckpointListResult>;
	createCheckpoint(id: string, name: string): Promise<Checkpoint>;
	removeCheckpoint(id: string, name: string): Promise<Checkpoint>;
	revert(
		id: string,
		request: { checkpoint?: string; revision?: number; dry_run?: boolean },
	): Promise<{ text: string; target: number; same: boolean }>;
	// A file chosen or recorded in the browser, sent as the body of POST /audio-docs/import/file; `name` is the
	// label it travels under, and the other members of the request are the query.
	importFile(
		file: Blob,
		name: string,
		request?: SoundImportRequest,
	): Promise<SoundCreateResult>;
	// Active production projects the exported sound can be sent to (SDD-026 section 10).
	listProjects(): Promise<{ projects: { id: string; name: string }[] }>;
	// Adds an exported sound, kept in the library, to the media of a project for the video editor: by its hash, as
	// MediaImport takes a file of the library (a path inside the workspace is refused by the path guard).
	attachExportToProject(projectId: string, hash: string): Promise<unknown>;
}

export function createSoundApi(
	transport: Transport,
	sleep: (ms: number) => Promise<void> = (ms) =>
		new Promise((resolve) => setTimeout(resolve, ms)),
): SoundApi {
	async function whenBusy<T>(read: () => Promise<T>): Promise<T> {
		for (let n = 1; ; n++) {
			try {
				return await read();
			} catch (error) {
				if (
					n > BUSY_RETRIES ||
					!(error instanceof ApiError) ||
					error.code !== "E_QUEUE_FULL"
				)
					throw error;
				await sleep(BUSY_DELAY_MS * n);
			}
		}
	}

	async function call<T>(
		method: "GET" | "POST" | "DELETE",
		path: string,
		timeoutMs: number,
		body?: unknown,
		signal?: AbortSignal,
		file?: Blob,
	): Promise<T> {
		return callJson<T>(
			transport,
			{ method, path, body, file, timeoutMs, signal },
			{ retry: false },
		);
	}

	const sound = (id: string): string => `/audio-docs/${encodeURIComponent(id)}`;
	const query = (
		values: Record<string, string | number | undefined>,
	): string => {
		const q = new URLSearchParams();
		for (const [key, value] of Object.entries(values)) {
			if (value !== undefined && value !== "") q.set(key, String(value));
		}
		const text = q.toString();
		return text === "" ? "" : `?${text}`;
	};

	return {
		list: (projectId) =>
			call(
				"GET",
				`/audio-docs${query({ project_id: projectId })}`,
				READ_TIMEOUT_MS,
			),
		create: (request) =>
			call("POST", "/audio-docs", IMPORT_TIMEOUT_MS, request),
		// A list the server has none of is `null` in its JSON: the screen reads an empty one.
		describe: async (id, signal) => {
			const doc = await call<SoundDocument>(
				"GET",
				sound(id),
				READ_TIMEOUT_MS,
				undefined,
				signal,
			);
			return { ...doc, findings: doc.findings ?? [] };
		},
		edit: (id, baseRevision, operations) =>
			call("POST", `${sound(id)}/edit`, EDIT_TIMEOUT_MS, {
				base_revision: baseRevision,
				operations,
			}),
		undo: (id) => call("POST", `${sound(id)}/undo`, EDIT_TIMEOUT_MS, {}),
		redo: (id) => call("POST", `${sound(id)}/redo`, EDIT_TIMEOUT_MS, {}),
		exportSound: (id, options) =>
			call("POST", `${sound(id)}/export`, EXPORT_TIMEOUT_MS, options),
		analyze: (id, options) =>
			whenBusy(() =>
				call(
					"GET",
					`${sound(id)}/loudness${query({
						series: options?.series === true ? "true" : undefined,
						fx_id: options?.fxId,
					})}`,
					RENDER_TIMEOUT_MS,
				),
			),
		waveform: (id, options) =>
			whenBusy(() =>
				call(
					"GET",
					`${sound(id)}/waveform${query({
						from: options.from,
						until: options.until,
						buckets: options.buckets,
						clip_id: options.clipId,
					})}`,
					RENDER_TIMEOUT_MS,
				),
			),
		spectrogram: (id, options) =>
			whenBusy(() =>
				call(
					"GET",
					`${sound(id)}/spectrogram${query({
						from: options.from,
						until: options.until,
						columns: options.columns,
						bins: options.bins,
					})}`,
					RENDER_TIMEOUT_MS,
				),
			),
		history: (id, limit) =>
			call("GET", `${sound(id)}/history${query({ limit })}`, READ_TIMEOUT_MS),
		checkpoints: (id) =>
			call("GET", `${sound(id)}/checkpoints`, READ_TIMEOUT_MS),
		createCheckpoint: (id, name) =>
			call("POST", `${sound(id)}/checkpoints`, EDIT_TIMEOUT_MS, { name }),
		removeCheckpoint: (id, name) =>
			call(
				"DELETE",
				`${sound(id)}/checkpoints/${encodeURIComponent(name)}`,
				EDIT_TIMEOUT_MS,
			),
		revert: (id, request) =>
			call("POST", `${sound(id)}/revert`, EDIT_TIMEOUT_MS, request),
		importFile: (file, name, request) =>
			call(
				"POST",
				`/audio-docs/import/file${query({ file_name: name, ...request })}`,
				IMPORT_TIMEOUT_MS,
				undefined,
				undefined,
				file,
			),
		listProjects: () => call("GET", "/projects", READ_TIMEOUT_MS),
		attachExportToProject: (projectId, hash) =>
			call(
				"POST",
				`/projects/${encodeURIComponent(projectId)}/media`,
				IMPORT_TIMEOUT_MS,
				{ files: [{ hash }] },
			),
	};
}

// The rendered mix as an `audio` source: the player asks for it with range requests (SDD-026 section 9). `revision`
// is only a cache key, so a new revision loads a new sound.
export function previewUrl(id: string, revision: number): string {
	return `${API_BASE}/audio-docs/${encodeURIComponent(id)}/preview?rev=${revision}`;
}

// A file that an export wrote, as a link the browser downloads.
export function fileUrl(id: string, path: string): string {
	const name = path.split(/[/\\]/).pop() ?? path;
	return `${API_BASE}/audio-docs/${encodeURIComponent(id)}/exports/${encodeURIComponent(name)}`;
}
