import { useCallback, useEffect, useRef, useState } from "react";

import { type Failure, failureOf } from "@/components/Failure";
import type { ApiClient } from "../api/client";
import type { Recording } from "../api/types";
import { currentCapability } from "./browserCapture";
import {
	type BrowserRecording,
	type BrowserStreams,
	type CaptureChoice,
	GAVE_UP,
	NO_STREAMS,
	type RecorderState,
	startBrowserRecording,
} from "./browserRecorder";
import { type Countdown, startCountdown } from "./countdown";
import {
	browserOffered,
	browserViewOf,
	isKept,
	isLive,
	isPrepared,
	LIVE_POLL_MS,
	needsDecision,
	type RecordView,
	type StartOptions,
	unavailableReason,
	viewOf,
} from "./recordFlow";

export interface RecordFlow {
	view: RecordView;
	failure: Failure | null;
	busy: boolean;
	// the recording was placed on the timeline by this dialog
	placed: boolean;
	// what the service said about the last decision on a proposal of cuts
	notice: string | null;
	recent?: Recording[];
	start(
		kind: "display" | "window",
		id: string,
		name: string,
		fps: number,
		extras: StartOptions,
	): Promise<void>;
	stop(): Promise<void>;
	// a person starts a recording that was prepared: the stored plan is the request (SDD-025 section 19.2)
	startPrepared(id: string): Promise<void>;
	// a person decides every range of a proposal of cuts: accept[i] is the yes or no of range i
	decide(id: string, proposalId: string, accept: boolean[]): Promise<void>;
	// a recording made in the browser (SDD-025 section 18): the browser captures and uploads, the server decides
	startBrowser(choice: CaptureChoice): Promise<void>;
	stopBrowser(): Promise<void>;
	// pausing is for anyone; resuming restarts the capture of the screen, so the service asks for a person
	pause(): Promise<void>;
	resume(): Promise<void>;
	// confirm and remove act on the recording on screen, or on a kept one named by its id
	// confirm with a project sends the take of a standalone session there (SDD-025 section 21.6)
	confirm(id?: string, projectId?: string): Promise<void>;
	dismiss(): Promise<void>;
	remove(id?: string): Promise<void>;
	openTake?(id: string): Promise<void>;
	toggleBrowserPause?(): void;
	// the streams of the recording this tab makes, for a level and a picture (display only)
	browserStreams?(): BrowserStreams;
	cancelBrowser?(): Promise<void>;
	// the seconds left before the recording begins, null when none is about to; cancel starts nothing
	countdown?: number | null;
	cancelCountdown?(): void;
	place(): Promise<void>;
	// back to the picker, to record again
	reset(): void;
}

// One recording at a time (SDD-025 section 9.1). On opening, the dialog asks the service for the sources and for
// the recordings of the project: one still running, or one finished and waiting for a person, is picked up again,
// so closing the dialog never loses a take. While a recording runs it asks again every second; the clock it shows
// is the one the service reports.
//
// The studio page works on the recordings of every project: there `projectId` is only where the next take goes, so
// choosing it keeps what the person already picked, and a countdown runs between the press of the person and the
// capture.
export function useRecordFlow(
	client: ApiClient,
	projectId: string | undefined,
	open: boolean,
	studio?: { countdown: number },
): RecordFlow {
	const workspace = studio !== undefined;
	const scope = workspace ? undefined : projectId;
	const countdownSeconds = studio?.countdown ?? 0;
	const [countdown, setCountdown] = useState<number | null>(null);
	const counting = useRef<Countdown | null>(null);
	const [view, setView] = useState<RecordView>({ step: "loading" });
	const [failure, setFailure] = useState<Failure | null>(null);
	const [busy, setBusy] = useState(false);
	const [placed, setPlaced] = useState(false);
	const [notice, setNotice] = useState<string | null>(null);
	const [recent, setRecent] = useState<Recording[]>([]);
	const alive = useRef(true);
	// the recording this tab is making in the browser, if any: it outlives the dialog being closed
	const browser = useRef<BrowserRecording | null>(null);

	useEffect(() => {
		alive.current = true;
		return () => {
			alive.current = false;
			counting.current?.cancel();
			if (browser.current !== null) {
				const running = browser.current;
				browser.current = null;
				void running.stop().catch(() => undefined);
			}
		};
	}, []);

	const load = useCallback(async (): Promise<void> => {
		setView({ step: "loading" });
		setFailure(null);
		try {
			const list = await client.listRecordings(scope);
			if (alive.current && workspace) setRecent(list.recordings);
			const waiting = list.recordings.find(
				(r) => isLive(r) || (r.state === "ready" && r.review === "pending"),
			);
			if (waiting !== undefined) {
				const own = browser.current;
				if (own !== null && own.recordingId === waiting.recording_id) {
					if (alive.current)
						setView({ step: "browser_live", state: own.state() });
				} else if (alive.current) setView(viewOf(waiting));
				return;
			}
			const sources = await client.recordingSources();
			if (alive.current)
				setView({
					step: "pick",
					sources,
					kept: list.recordings.filter(isKept),
					prepared: list.recordings.filter(isPrepared),
					proposals: list.recordings.filter(needsDecision),
				});
		} catch (error) {
			const reason = unavailableReason(error);
			if (!alive.current) return;
			if (reason !== null && browserOffered(reason)) {
				// no native capture here: the browser records and uploads instead
				try {
					const list = await client.listRecordings(scope);
					if (alive.current && workspace) setRecent(list.recordings);
					if (alive.current)
						setView({
							step: "browser",
							capability: currentCapability(),
							kept: list.recordings.filter(isKept),
							prepared: list.recordings.filter(isPrepared),
							proposals: list.recordings.filter(needsDecision),
						});
				} catch (inner) {
					if (alive.current) {
						setView({ step: "loading" });
						setFailure(failureOf(inner));
					}
				}
			} else if (reason !== null) setView({ step: "unavailable", reason });
			else {
				setView({ step: "loading" });
				setFailure(failureOf(error));
			}
		}
	}, [client, scope, workspace]);

	useEffect(() => {
		if (open) void load();
	}, [open, load]);

	const recordingId =
		view.step === "recording" ||
		view.step === "interrupted" ||
		view.step === "review" ||
		view.step === "added" ||
		view.step === "failed"
			? view.recording.recording_id
			: null;
	const polling = view.step === "recording";

	useEffect(() => {
		if (!open || !polling || recordingId === null) return;
		let active = true;
		const timer = setInterval(() => {
			client
				.getRecording(recordingId)
				.then((rec) => {
					if (active) setView(viewOf(rec));
				})
				.catch((error: unknown) => {
					if (active) setFailure(failureOf(error));
				});
		}, LIVE_POLL_MS);
		return () => {
			active = false;
			clearInterval(timer);
		};
	}, [client, open, polling, recordingId]);

	const refreshRecent = useCallback((): void => {
		void client.listRecordings().then(
			(list) => {
				if (alive.current) setRecent(list.recordings);
			},
			() => undefined,
		);
	}, [client]);

	// Every new screen of a take is a new state of it in the list, also one the poll or the browser brought. The
	// picker and the first load read the list themselves.
	const shown = `${view.step} ${recordingId}`;
	useEffect(() => {
		if (!workspace || !open || /^(loading|pick|browser) /.test(shown)) return;
		refreshRecent();
	}, [workspace, open, shown, refreshRecent]);

	// One call of the person: the answer decides the next screen.
	async function run(call: () => Promise<RecordView | null>): Promise<void> {
		setFailure(null);
		setBusy(true);
		try {
			const next = await call();
			if (next !== null && alive.current) setView(next);
		} catch (error) {
			if (alive.current) setFailure(failureOf(error));
		} finally {
			if (alive.current) setBusy(false);
		}
	}

	const current = (): string => recordingId ?? "";

	// Waits out the countdown; false when the person cancelled it or left the page.
	async function ready(): Promise<boolean> {
		const running = startCountdown(countdownSeconds, (left) => {
			if (alive.current) setCountdown(left);
		});
		counting.current = running;
		const reached = await running.done;
		if (counting.current === running) counting.current = null;
		return reached && alive.current;
	}

	// What the recorder of this tab reports. A recorder that ended, by the Stop of the person or on its own (Stop
	// sharing in the browser, a limit, a failed upload), is no longer this tab's: the dialog follows the server's
	// answer, and a dialog opened again finds the take like any other.
	const showBrowser = (state: RecorderState): void => {
		if (state.phase === "ended") browser.current = null;
		if (!alive.current) return;
		setView(browserViewOf(state));
		if (
			state.phase === "ended" &&
			state.recording === null &&
			state.error !== null
		) {
			setFailure(failureOf(state.error));
		}
	};

	return {
		view,
		failure,
		busy,
		placed,
		notice,
		recent,
		countdown,
		cancelCountdown: () => counting.current?.cancel(),
		startPrepared: (id) =>
			run(async () => {
				setNotice(null);
				if (!(await ready())) return null;
				return viewOf(await client.startRecording({ recording_id: id }));
			}),
		decide: async (id, proposalId, accept) => {
			let done = false;
			await run(async () => {
				const res = await client.decideRecordingProposal(
					id,
					proposalId,
					accept,
				);
				if (alive.current) setNotice(res.text);
				done = true;
				return null;
			});
			if (done) await load();
		},
		start: (kind, id, name, fps, extras) =>
			run(async () => {
				if (!(await ready())) return null;
				return viewOf(
					await client.startRecording({
						...(projectId ? { project_id: projectId } : {}),
						source: name === "" ? { kind, id } : { kind, id, name },
						fps,
						...(extras.microphone === ""
							? {}
							: { microphone: extras.microphone }),
						...(extras.systemAudio ? { system_audio: true } : {}),
						...(extras.camera === "" ? {} : { camera: extras.camera }),
						...(extras.events ? { events: true } : {}),
					}),
				);
			}),
		stop: () => run(async () => viewOf(await client.stopRecording(current()))),
		// The browser asks the person for the screen on this click; a refusal is the browser's answer, not a failure of
		// the product, and leaves the dialog as it was.
		startBrowser: (choice) =>
			run(async () => {
				const capability = currentCapability();
				if (!capability.ok) return null;
				let handle: BrowserRecording;
				try {
					handle = await startBrowserRecording({
						client,
						projectId,
						mimeType: capability.mimeType,
						container: capability.container,
						choice: {
							...choice,
							microphone: choice.microphone && capability.microphone,
							camera: choice.camera && capability.camera,
						},
						beforeRecord: ready,
						onChange: (state: RecorderState) => {
							if (browser.current !== null) showBrowser(state);
						},
					});
				} catch (error) {
					if (
						error instanceof DOMException &&
						(error.name === "NotAllowedError" || error.name === GAVE_UP)
					) {
						return null;
					}
					throw error;
				}
				if (!alive.current) {
					// the person left the page while the server was asked: nobody would see or stop this recording
					await handle.cancel().catch(() => undefined);
					return null;
				}
				// It may have ended already, so its state decides the screen.
				browser.current = handle;
				showBrowser(handle.state());
				return null;
			}),
		stopBrowser: async () => {
			const own = browser.current;
			if (own === null) return;
			setBusy(true);
			try {
				showBrowser(await own.stop());
			} finally {
				if (alive.current) setBusy(false);
			}
		},
		toggleBrowserPause: () => browser.current?.togglePause(),
		browserStreams: () => browser.current?.streams() ?? NO_STREAMS,
		cancelBrowser: async () => {
			const own = browser.current;
			if (own === null) return;
			await run(async () => {
				await own.cancel();
				browser.current = null;
				return { step: "gone" };
			});
		},
		pause: () =>
			run(async () => viewOf(await client.pauseRecording(current()))),
		resume: () =>
			run(async () => viewOf(await client.resumeRecording(current()))),
		confirm: (id, project) =>
			run(async () =>
				viewOf(await client.confirmRecording(id ?? current(), project)),
			),
		// "Not now": the recording stays out of the project; the picker lists it the next time, to add or delete.
		dismiss: () =>
			run(async () => {
				await client.dismissRecording(current());
				return { step: "kept" };
			}),
		remove: async (id) => {
			// A take deleted from the list of the studio leaves the one on screen as it is.
			const other = workspace && id !== undefined && id !== recordingId;
			let done = false;
			await run(async () => {
				const next = viewOf(await client.cancelRecording(id ?? current()));
				done = true;
				return other ? null : next;
			});
			if (!done || !other) return;
			if (view.step === "pick" || view.step === "browser") await load();
			else refreshRecent();
		},
		openTake: (id) =>
			run(async () => {
				setPlaced(false);
				return viewOf(await client.getRecording(id));
			}),
		place: async () => {
			await run(async () => {
				await client.placeRecording(current());
				if (alive.current) setPlaced(true);
				return null;
			});
		},
		reset: () => {
			setPlaced(false);
			setNotice(null);
			void load();
		},
	};
}
