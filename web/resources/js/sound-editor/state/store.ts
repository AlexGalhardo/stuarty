import { createStore, type StoreApi } from "zustand/vanilla";

import { ApiError } from "../../editor/api/errors";
import type { SoundApi } from "../api/soundApi";
import type {
	Checkpoint,
	SoundAnalyzeResult,
	SoundCreateResult,
	SoundDocument,
	SoundEditResult,
	SoundOperation,
} from "../api/types";

// A view of the document in the browser (SDD-012 section 26): the last answer of the server, the selection, the
// zoom, the playhead and the analysis the meters read. Nothing here is a result of an edit: every change goes out
// as a batch, and the answer replaces `doc`.

export type LoadState = "loading" | "ready" | "failed";

export interface Selection {
	trackId: string | null;
	clipId: string | null;
	fxId: string | null;
}

export interface SoundState {
	soundId: string;
	doc: SoundDocument | null;
	load: LoadState;
	error: ApiError | null;
	busy: boolean;
	selection: Selection;
	// Pixels per second of the time line.
	zoom: number;
	// The playhead, in samples of the document.
	playhead: number;
	// The loudness series and the spectrum of the mix, 100 ms a point, for the meters and the analyzer.
	analysis: SoundAnalyzeResult | null;
	checkpoints: readonly Checkpoint[];
}

export const MIN_ZOOM = 10;
export const MAX_ZOOM = 800;
export const DEFAULT_ZOOM = 80;

export type Operations =
	| readonly SoundOperation[]
	| ((doc: SoundDocument) => readonly SoundOperation[]);

export interface SoundActions {
	open(): Promise<void>;
	// Sends one batch against the revision on screen; resolves with the result, or null when it failed (the
	// failure is in `error`).
	send(operations: Operations): Promise<SoundEditResult | null>;
	undo(): Promise<void>;
	redo(): Promise<void>;
	reload(): Promise<void>;
	// Another actor may have changed the document: reads it again and keeps it when its revision is newer.
	poll(): Promise<void>;
	// Puts a file or a take on a track as one more clip; the answer of the server is the only thing it knows.
	importFile(
		file: Blob,
		name: string,
		options?: { trackId?: string; start?: number },
	): Promise<SoundCreateResult | null>;
	// Measures the mix again: the meters and the spectrum read it.
	analyze(): Promise<void>;
	createCheckpoint(name: string): Promise<void>;
	removeCheckpoint(name: string): Promise<void>;
	revertTo(checkpoint: string): Promise<void>;
	select(selection: Partial<Selection>): void;
	setZoom(zoom: number): void;
	setPlayhead(sample: number): void;
	clearError(): void;
}

export type SoundStore = StoreApi<SoundState & SoundActions>;

function asApiError(error: unknown): ApiError {
	return error instanceof ApiError
		? error
		: new ApiError(0, { code: "E_INTERNAL", message: String(error) });
}

export function createSoundStore(api: SoundApi, soundId: string): SoundStore {
	let queue: Promise<unknown> = Promise.resolve();
	// Every call that changes the document runs after the one before it, so each batch is planned against the
	// revision the previous one made.
	const enqueue = <T>(task: () => Promise<T>): Promise<T> => {
		const next = queue.then(task, task);
		queue = next.catch(() => undefined);
		return next;
	};

	return createStore<SoundState & SoundActions>()((set, get) => {
		const replace = (
			doc: SoundDocument,
			extra: Partial<SoundState> = {},
		): void => {
			const sel = get().selection;
			const tracks = doc.document.tracks;
			const track = tracks.find((t) => t.id === sel.trackId);
			const clip = tracks
				.flatMap((t) => t.clips)
				.find((c) => c.id === sel.clipId);
			set({
				doc,
				load: "ready",
				selection: {
					trackId: track === undefined ? null : sel.trackId,
					clipId: clip === undefined ? null : sel.clipId,
					fxId: sel.fxId,
				},
				...extra,
			});
		};

		const refreshCheckpoints = async (): Promise<void> => {
			try {
				set({ checkpoints: (await api.checkpoints(soundId)).checkpoints });
			} catch {
				// The list is a convenience: the next command shows its own errors.
			}
		};

		const step = (kind: "undo" | "redo"): Promise<void> =>
			enqueue(async () => {
				if (get().doc === null) return;
				set({ busy: true, error: null });
				try {
					await (kind === "undo" ? api.undo(soundId) : api.redo(soundId));
					replace(await api.describe(soundId), { busy: false });
				} catch (error) {
					set({ busy: false, error: asApiError(error) });
				}
			});

		return {
			soundId,
			doc: null,
			load: "loading",
			error: null,
			busy: false,
			selection: { trackId: null, clipId: null, fxId: null },
			zoom: DEFAULT_ZOOM,
			playhead: 0,
			analysis: null,
			checkpoints: [],

			async open() {
				try {
					replace(await api.describe(soundId), { error: null });
					await refreshCheckpoints();
				} catch (error) {
					set({ load: "failed", error: asApiError(error) });
				}
			},

			send(operations) {
				return enqueue(async () => {
					const doc = get().doc;
					if (doc === null) return null;
					const ops =
						typeof operations === "function" ? operations(doc) : operations;
					if (ops.length === 0) return null;
					set({ busy: true, error: null });
					try {
						const result = await api.edit(soundId, doc.revision, ops);
						replace(await api.describe(soundId), { busy: false });
						return result;
					} catch (error) {
						const failure = asApiError(error);
						set({ busy: false, error: failure });
						// A refused batch leaves the screen as it was; a stale base means another actor moved on.
						if (failure.code === "E_REVISION_CONFLICT") {
							try {
								replace(await api.describe(soundId));
							} catch {
								// The next command catches up.
							}
						}
						return null;
					}
				});
			},

			undo: () => step("undo"),
			redo: () => step("redo"),

			async reload() {
				try {
					replace(await api.describe(soundId), { error: null });
					await refreshCheckpoints();
				} catch (error) {
					set({ error: asApiError(error) });
				}
			},

			async poll() {
				const now = get().doc;
				if (now === null || get().busy) return;
				try {
					const fresh = await api.describe(soundId);
					if (fresh.revision > now.revision && !get().busy) replace(fresh);
				} catch {
					// The next tick tries again; a command shows its own errors.
				}
			},

			importFile(file, name, options) {
				return enqueue(async () => {
					const doc = get().doc;
					if (doc === null) return null;
					set({ busy: true, error: null });
					try {
						const result = await api.importFile(file, name, {
							sound_id: soundId,
							base_revision: doc.revision,
							track_id: options?.trackId,
							start: options?.start,
						});
						if (result.state === "pending") {
							// The server is still reading the file: no clip was made.
							set({
								busy: false,
								error: new ApiError(0, {
									code: "E_ASSET_NOT_READY",
									message: result.text,
									retryable: true,
								}),
							});
							return null;
						}
						replace(await api.describe(soundId), { busy: false });
						if (result.clip_id !== undefined) {
							set({
								selection: {
									trackId: result.track_id ?? null,
									clipId: result.clip_id,
									fxId: null,
								},
							});
						}
						return result;
					} catch (error) {
						set({ busy: false, error: asApiError(error) });
						return null;
					}
				});
			},

			async analyze() {
				try {
					set({ analysis: await api.analyze(soundId, { series: true }) });
				} catch (error) {
					set({ error: asApiError(error) });
				}
			},

			createCheckpoint: (name) =>
				enqueue(async () => {
					try {
						await api.createCheckpoint(soundId, name);
						await refreshCheckpoints();
					} catch (error) {
						set({ error: asApiError(error) });
					}
				}),

			removeCheckpoint: (name) =>
				enqueue(async () => {
					try {
						await api.removeCheckpoint(soundId, name);
						await refreshCheckpoints();
					} catch (error) {
						set({ error: asApiError(error) });
					}
				}),

			revertTo: (checkpoint) =>
				enqueue(async () => {
					set({ busy: true, error: null });
					try {
						await api.revert(soundId, { checkpoint });
						replace(await api.describe(soundId), { busy: false });
					} catch (error) {
						set({ busy: false, error: asApiError(error) });
					}
				}),

			select: (selection) =>
				set({ selection: { ...get().selection, ...selection } }),
			setZoom: (zoom) =>
				set({ zoom: Math.min(MAX_ZOOM, Math.max(MIN_ZOOM, zoom)) }),
			setPlayhead: (sample) => set({ playhead: Math.max(0, sample) }),
			clearError: () => set({ error: null }),
		};
	});
}
