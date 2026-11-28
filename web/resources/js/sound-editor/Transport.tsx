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
import { type ReactNode, useEffect, useRef, useState } from "react";

import { Button } from "@/components/ui/button";
import { useT } from "@/lib/i18n";
import { previewUrl } from "./api/soundApi";
import { useSound, useSoundStore } from "./state/context";
import { MAX_ZOOM, MIN_ZOOM } from "./state/store";
import { formatTime } from "./timeline/geometry";

// The player: the rendered mix of the revision on screen, as the server draws it (SDD-026 section 9). The browser
// plays a file, it mixes nothing. The playhead follows the player while it plays.
function useMixPlayer(): {
	playing: boolean;
	toggle(): void;
	audio: ReactNode;
} {
	const store = useSoundStore();
	const doc = useSound((s) => s.doc);
	const el = useRef<HTMLAudioElement>(null);
	const [playing, setPlaying] = useState(false);
	const rate = doc?.sample_rate ?? 48000;

	useEffect(() => {
		if (!playing) return;
		let frame = 0;
		const tick = (): void => {
			const audio = el.current;
			if (audio !== null) {
				store.getState().setPlayhead(Math.round(audio.currentTime * rate));
			}
			frame = requestAnimationFrame(tick);
		};
		frame = requestAnimationFrame(tick);
		return () => cancelAnimationFrame(frame);
	}, [playing, rate, store]);

	const toggle = (): void => {
		const audio = el.current;
		if (audio === null) return;
		if (playing) {
			audio.pause();
			setPlaying(false);
			return;
		}
		audio.currentTime = store.getState().playhead / rate;
		void audio.play().then(
			() => setPlaying(true),
			() => setPlaying(false),
		);
	};

	return {
		playing,
		toggle,
		audio:
			doc === null ? null : (
				// biome-ignore lint/a11y/useMediaCaption: the mix of a document has no spoken track to caption
				<audio
					ref={el}
					src={previewUrl(doc.sound_id, doc.revision)}
					preload="auto"
					onEnded={() => setPlaying(false)}
					data-testid="sound-audio"
					className="hidden"
				/>
			),
	};
}

// Records a take from the microphone and puts it on the selected track at the playhead: a punch-in is a take
// started with the playhead inside a clip. The file travels as the body of the import; the server ingests it.
function RecordButton(): ReactNode {
	const t = useT();
	const store = useSoundStore();
	const [recording, setRecording] = useState(false);
	const [denied, setDenied] = useState(false);
	const recorder = useRef<MediaRecorder | null>(null);

	const start = async (): Promise<void> => {
		try {
			const stream = await navigator.mediaDevices.getUserMedia({ audio: true });
			const chunks: Blob[] = [];
			const rec = new MediaRecorder(stream);
			const at = store.getState().playhead;
			const trackId = store.getState().selection.trackId ?? undefined;
			rec.ondataavailable = (event) => chunks.push(event.data);
			rec.onstop = () => {
				for (const track of stream.getTracks()) track.stop();
				const blob = new Blob(chunks, { type: rec.mimeType });
				void store.getState().importFile(blob, `take-${Date.now()}.webm`, {
					trackId,
					start: at,
				});
			};
			rec.start();
			recorder.current = rec;
			setDenied(false);
			setRecording(true);
		} catch {
			setDenied(true);
		}
	};

	const stop = (): void => {
		recorder.current?.stop();
		recorder.current = null;
		setRecording(false);
	};

	return (
		<>
			<Button
				type="button"
				variant={recording ? "destructive" : "outline"}
				size="sm"
				aria-pressed={recording}
				data-testid="sound-record"
				onClick={() => (recording ? stop() : void start())}
			>
				{recording ? (
					<Square aria-hidden="true" className="size-4" />
				) : (
					<Mic aria-hidden="true" className="size-4" />
				)}
				{t(recording ? "ui.sound.record.stop" : "ui.sound.record.start")}
			</Button>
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
	const { playing, toggle, audio } = useMixPlayer();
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
			{audio}
			<Button
				type="button"
				size="sm"
				aria-pressed={playing}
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
			<RecordButton />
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
