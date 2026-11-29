import {
	Copy,
	Mic,
	Pause,
	Play,
	Redo2,
	Scissors,
	Square,
	Trash2,
	Undo2,
	ZoomIn,
	ZoomOut,
} from "lucide-react";
import {
	type ReactNode,
	useEffect,
	useId,
	useMemo,
	useReducer,
	useRef,
	useState,
} from "react";

import { Button } from "@/components/ui/button";
import { Switch } from "@/components/ui/switch";
import { useT } from "@/lib/i18n";
import { previewUrl } from "./api/soundApi";
import type { AudioEngine } from "./audioEngine";
import { belongsToAControl, nudgeSamples, shortcutOf } from "./keys";
import { hasMix, mixStart } from "./preview";
import { useAudioEngine, useSound, useSoundStore } from "./state/context";
import { MAX_ZOOM, MIN_ZOOM } from "./state/store";
import { TakeRecorder } from "./takeRecorder";
import { formatTime } from "./timeline/geometry";

// How long the edits pause before the render of the new revision is asked for.
const PREVIEW_DELAY_MS = 400;

// A bar for a level that the engine hears: the signal that plays, or the microphone. It is a picture, drawn on
// every frame from a number between 0 and 1 and shown with no figure and no unit (SDD-026 section 5.1): never a
// measurement, never stored or sent. The text next to it says so.
function LevelBar({
	read,
	label,
	help,
	testId,
}: {
	read: () => number;
	label: string;
	help?: string;
	testId: string;
}): ReactNode {
	const bar = useRef<HTMLSpanElement>(null);
	const readRef = useRef(read);
	readRef.current = read;

	useEffect(() => {
		let frame = 0;
		const draw = (): void => {
			if (bar.current !== null) {
				bar.current.style.transform = `scaleX(${readRef.current()})`;
			}
			frame = requestAnimationFrame(draw);
		};
		frame = requestAnimationFrame(draw);
		return () => cancelAnimationFrame(frame);
	}, []);

	return (
		<span
			className="flex items-center gap-1.5 text-xs text-muted-foreground"
			title={help}
			data-testid={testId}
		>
			{label}
			<span
				aria-hidden="true"
				className="relative h-2 w-20 overflow-hidden rounded-full bg-border"
			>
				<span
					ref={bar}
					className="absolute inset-0 origin-left scale-x-0 rounded-full bg-accent"
				/>
			</span>
		</span>
	);
}

// The player: the render of the revision on screen, as the server draws it (SDD-026 section 9), through the
// engine. The browser plays a file, it mixes nothing. The playhead follows the engine while it plays; a new
// revision loads next to the one that plays and takes over at the playhead.
function useMixPlayer(engine: AudioEngine): {
	playing: boolean;
	updating: boolean;
	failed: boolean;
	toggle(): void;
} {
	const store = useSoundStore();
	const soundId = useSound((s) => s.doc?.sound_id);
	const revision = useSound((s) => s.doc?.revision);
	const rate = useSound((s) => s.doc?.sample_rate ?? 48000);
	const audible = useSound((s) => hasMix(s.doc));
	const [state, setState] = useState({
		playing: false,
		updating: false,
		failed: false,
	});

	// A render is a heavy call of the server, so a run of quick edits asks for one: the first revision at once, the
	// others when the edits pause.
	const first = useRef(true);
	const [queued, setQueued] = useState(false);
	useEffect(() => {
		if (soundId === undefined || revision === undefined) return;
		// A sound with no clip has no render to ask for, and the one of the clips it had is not played any more.
		if (!audible) {
			first.current = true;
			setQueued(false);
			engine.clear();
			return;
		}
		const url = previewUrl(soundId, revision);
		if (first.current) {
			first.current = false;
			engine.load(url);
			return;
		}
		setQueued(true);
		const timer = window.setTimeout(() => {
			setQueued(false);
			engine.load(url);
		}, PREVIEW_DELAY_MS);
		return () => window.clearTimeout(timer);
	}, [engine, soundId, revision, audible]);

	useEffect(() => {
		const sync = (): void => {
			setState((was) =>
				was.playing === engine.playing &&
				was.updating === engine.updating &&
				was.failed === engine.failed
					? was
					: {
							playing: engine.playing,
							updating: engine.updating,
							failed: engine.failed,
						},
			);
		};
		sync();
		return engine.subscribe(sync);
	}, [engine]);

	const { playing } = state;
	useEffect(() => {
		if (!playing) return;
		let frame = 0;
		const tick = (): void => {
			store.getState().setPlayhead(Math.round(engine.time * rate));
			frame = requestAnimationFrame(tick);
		};
		frame = requestAnimationFrame(tick);
		return () => cancelAnimationFrame(frame);
	}, [engine, playing, rate, store]);

	const toggle = (): void => {
		if (engine.playing) {
			engine.pause();
			return;
		}
		void engine.play(store.getState().playhead / rate);
	};

	return { ...state, updating: state.updating || queued, toggle };
}

// Records a take from the microphone and puts it on the selected track at the playhead: a punch-in is a take
// started with the playhead inside a clip. The file travels as the body of the import; the server ingests it.
// While the microphone is open a bar shows its level; the mix can play during the take (on by default), and the
// microphone can be heard in the output (off by default: the speakers entering the microphone make a feedback).
function RecordButton({ engine }: { engine: AudioEngine }): ReactNode {
	const t = useT();
	const store = useSoundStore();
	const [hearMix, setHearMix] = useState(true);
	const [hearMic, setHearMic] = useState(false);
	const [, redraw] = useReducer((n: number) => n + 1, 0);
	const mixId = useId();
	const micId = useId();
	const hearMixRef = useRef(hearMix);
	hearMixRef.current = hearMix;

	const take = useMemo(
		() =>
			new TakeRecorder(engine, {
				begin: () => {
					const { doc, playhead, selection } = store.getState();
					const trackId = selection.trackId ?? undefined;
					const seconds = playhead / (doc?.sample_rate ?? 48000);
					return {
						mixFrom: hearMixRef.current ? mixStart(doc, seconds) : null,
						done: (blob) => {
							void store
								.getState()
								.importFile(blob, `take-${Date.now()}.webm`, {
									trackId,
									start: playhead,
								});
						},
					};
				},
			}),
		[engine, store],
	);

	useEffect(() => {
		const unsubscribe = take.subscribe(redraw);
		return () => {
			unsubscribe();
			take.stop();
		};
	}, [take]);

	useEffect(() => {
		take.hear(hearMic);
	}, [take, hearMic]);

	const { phase, count, denied, listening } = take;
	const active = phase !== "idle";
	const toggle = (): void => {
		if (active) {
			take.stop();
			return;
		}
		// The playhead is where the take goes, so it does not move in the count-in.
		engine.pause();
		void take.start();
	};

	return (
		<>
			<Button
				type="button"
				variant={active ? "destructive" : "outline"}
				size="sm"
				aria-pressed={active}
				data-testid="sound-record"
				onClick={toggle}
			>
				{active ? (
					<Square aria-hidden="true" className="size-4" />
				) : (
					<Mic aria-hidden="true" className="size-4" />
				)}
				{t(active ? "ui.sound.record.stop" : "ui.sound.record.start")}
			</Button>
			{phase === "counting" && (
				<output
					aria-live="assertive"
					data-testid="sound-record-count"
					className="text-xs font-semibold tabular-nums"
				>
					{t("ui.sound.record.count_in", { n: count })}
				</output>
			)}
			{listening && (
				<LevelBar
					read={() => take.level()}
					label={t("ui.sound.record.input_level")}
					testId="sound-input-level"
				/>
			)}
			<span className="flex items-center gap-1.5 text-xs">
				<Switch
					id={mixId}
					size="sm"
					checked={hearMix}
					onCheckedChange={setHearMix}
					data-testid="sound-hear-mix"
				/>
				<label htmlFor={mixId}>{t("ui.sound.record.hear_mix")}</label>
			</span>
			<span
				className="flex items-center gap-1.5 text-xs"
				title={t("ui.sound.record.headphones")}
			>
				<Switch
					id={micId}
					size="sm"
					checked={hearMic}
					onCheckedChange={setHearMic}
					data-testid="sound-hear-mic"
				/>
				<label htmlFor={micId}>{t("ui.sound.record.hear_mic")}</label>
			</span>
			{(hearMic || (active && hearMix)) && (
				<span className="text-xs text-muted-foreground">
					{t("ui.sound.record.headphones")}
				</span>
			)}
			{denied && (
				<span role="alert" className="text-xs text-destructive">
					{t("ui.sound.record.denied")}
				</span>
			)}
		</>
	);
}

// The transport bar: play, the time, the clip tools, the microphone and the zoom. Each tool sends one command.
export default function Transport(): ReactNode {
	const t = useT();
	const store = useSoundStore();
	const doc = useSound((s) => s.doc);
	const busy = useSound((s) => s.busy);
	const playhead = useSound((s) => s.playhead);
	const zoom = useSound((s) => s.zoom);
	const clipId = useSound((s) => s.selection.clipId);
	const engine = useAudioEngine();
	const { playing, updating, failed, toggle } = useMixPlayer(engine);
	const toggleRef = useRef(toggle);
	toggleRef.current = toggle;

	// The keys of the editor (SDD-012 section 26.2); each sends one command, as the buttons do.
	useEffect(() => {
		const onKey = (event: KeyboardEvent): void => {
			const shortcut = shortcutOf(event);
			if (shortcut === null || belongsToAControl(event.target, shortcut))
				return;
			const state = store.getState();
			const current = state.doc;
			if (current === null) return;
			event.preventDefault();
			const rate = current.sample_rate;
			switch (shortcut) {
				case "play":
					toggleRef.current();
					return;
				case "undo":
					void state.undo();
					return;
				case "redo":
					void state.redo();
					return;
				case "split":
					if (state.selection.clipId !== null)
						void state.send([
							{
								op: "clip.split",
								args: { clip_id: state.selection.clipId, at: state.playhead },
							},
						]);
					return;
				case "marker":
					void state.send([
						{
							op: "marker.add",
							args: {
								at: state.playhead,
								name: t("ui.sound.markers.default_name", {
									time: formatTime(state.playhead, rate),
								}),
							},
						},
					]);
					return;
				default: {
					const far = shortcut.endsWith("_far");
					const step = nudgeSamples(rate, state.zoom, far);
					const back = shortcut.startsWith("back");
					const next = Math.max(0, state.playhead + (back ? -step : step));
					state.setPlayhead(next);
					engine.seek(next / rate);
				}
			}
		};
		window.addEventListener("keydown", onKey);
		return () => window.removeEventListener("keydown", onKey);
	}, [store, t, engine]);

	if (doc === null) return null;

	const onClip = (op: string, args: Record<string, unknown>): void => {
		if (clipId === null) return;
		void store.getState().send([{ op, args: { clip_id: clipId, ...args } }]);
	};

	return (
		<div
			role="toolbar"
			aria-label={t("ui.sound.transport.label")}
			className="flex flex-wrap items-center gap-2 border-b border-border bg-ed-panel px-3 py-2"
			data-testid="sound-transport"
		>
			<Button
				type="button"
				size="sm"
				aria-pressed={playing}
				disabled={!hasMix(doc)}
				data-testid="sound-play"
				onClick={toggle}
			>
				{playing ? (
					<Pause aria-hidden="true" className="size-4" />
				) : (
					<Play aria-hidden="true" className="size-4" />
				)}
				{t(playing ? "ui.sound.transport.pause" : "ui.sound.transport.play")}
			</Button>
			<output
				data-testid="sound-time"
				className="min-w-20 font-mono text-sm tabular-nums"
			>
				{formatTime(playhead, doc.sample_rate)}
			</output>
			<LevelBar
				read={() => engine.level()}
				label={t("ui.sound.preview.label")}
				help={t("ui.sound.preview.help")}
				testId="sound-preview-level"
			/>
			{updating && (
				<output
					data-testid="sound-preview-updating"
					className="text-xs text-muted-foreground"
				>
					{t("ui.sound.preview.updating")}
				</output>
			)}
			{failed && (
				<span
					role="alert"
					data-testid="sound-preview-failed"
					className="text-xs text-destructive"
				>
					{t("ui.sound.preview.failed")}
				</span>
			)}
			<span className="mx-1 h-5 w-px bg-border" aria-hidden="true" />
			<Button
				type="button"
				variant="outline"
				size="sm"
				disabled={busy || clipId === null}
				data-testid="sound-split"
				onClick={() => onClip("clip.split", { at: playhead })}
			>
				<Scissors aria-hidden="true" className="size-4" />
				{t("ui.sound.tool.split")}
			</Button>
			<Button
				type="button"
				variant="outline"
				size="sm"
				disabled={busy || clipId === null}
				data-testid="sound-duplicate"
				onClick={() => onClip("clip.duplicate", {})}
			>
				<Copy aria-hidden="true" className="size-4" />
				{t("ui.sound.tool.duplicate")}
			</Button>
			<Button
				type="button"
				variant="outline"
				size="sm"
				disabled={busy || clipId === null}
				data-testid="sound-delete"
				onClick={() => onClip("clip.delete", {})}
			>
				<Trash2 aria-hidden="true" className="size-4" />
				{t("ui.sound.tool.delete")}
			</Button>
			<span className="mx-1 h-5 w-px bg-border" aria-hidden="true" />
			<Button
				type="button"
				variant="ghost"
				size="icon-sm"
				aria-label={t("ui.sound.tool.undo")}
				disabled={busy}
				data-testid="sound-undo"
				onClick={() => void store.getState().undo()}
			>
				<Undo2 aria-hidden="true" />
			</Button>
			<Button
				type="button"
				variant="ghost"
				size="icon-sm"
				aria-label={t("ui.sound.tool.redo")}
				disabled={busy}
				data-testid="sound-redo"
				onClick={() => void store.getState().redo()}
			>
				<Redo2 aria-hidden="true" />
			</Button>
			<RecordButton engine={engine} />
			<span className="ml-auto flex items-center gap-1">
				<Button
					type="button"
					variant="ghost"
					size="icon-sm"
					aria-label={t("ui.sound.zoom.out")}
					disabled={zoom <= MIN_ZOOM}
					onClick={() => store.getState().setZoom(zoom / 1.5)}
				>
					<ZoomOut aria-hidden="true" />
				</Button>
				<Button
					type="button"
					variant="ghost"
					size="icon-sm"
					aria-label={t("ui.sound.zoom.in")}
					disabled={zoom >= MAX_ZOOM}
					data-testid="sound-zoom-in"
					onClick={() => store.getState().setZoom(zoom * 1.5)}
				>
					<ZoomIn aria-hidden="true" />
				</Button>
			</span>
		</div>
	);
}
