import { type ReactNode, useRef, useState } from "react";

import UntrustedText from "@/components/UntrustedText";
import { cn } from "@/lib/cn";
import { useT } from "@/lib/i18n";
import type { SoundClip, SoundDocument, SoundTrack } from "../api/types";
import { useAudioEngine, useSound, useSoundStore } from "../state/context";
import {
	clipBox,
	clipEnd,
	DRAG_SLOP_PX,
	edgeWidth,
	formatTime,
	HEADER_WIDTH,
	movedStart,
	pxToSamples,
	RULER_HEIGHT,
	samplesToPx,
	TRACK_HEIGHT,
	tickSeconds,
	timelineWidth,
} from "./geometry";
import Waveform from "./Waveform";

type Gesture =
	| { kind: "move"; clip: SoundClip; track: string; x0: number; dx: number }
	| { kind: "trim"; clip: SoundClip; edge: "start" | "end"; x0: number }
	| { kind: "fade"; clip: SoundClip; side: "in" | "out"; x0: number };

// The ruler is also where the playhead is dragged: the engine plays a short burst of the render at each point, so a
// person hears where they are (SDD-026 section 5.1). The keyboard moves the playhead with the arrows of the transport.
function Ruler({ doc, zoom }: { doc: SoundDocument; zoom: number }): ReactNode {
	const store = useSoundStore();
	const engine = useAudioEngine();
	const dragging = useRef(false);
	const rate = doc.sample_rate;
	const move = (event: React.PointerEvent<HTMLElement>): void => {
		const left = event.currentTarget.getBoundingClientRect().left;
		const at = pxToSamples(event.clientX - left, rate, zoom);
		store.getState().setPlayhead(at);
		engine.seek(at / rate);
		if (!engine.playing) void engine.scrub(at / rate);
	};
	const step = tickSeconds(zoom);
	const count = Math.ceil(timelineWidth(doc, zoom) / (step * zoom));
	return (
		<div
			data-testid="sound-ruler"
			onPointerDown={(event) => {
				if (event.button !== 0) return;
				dragging.current = true;
				event.currentTarget.setPointerCapture(event.pointerId);
				move(event);
			}}
			onPointerMove={(event) => {
				if (dragging.current) move(event);
			}}
			// Also the end of a drag that the browser takes over, as a touch that scrolls the time line.
			onLostPointerCapture={() => {
				dragging.current = false;
			}}
			className="relative border-b border-border bg-ed-panel text-xs text-muted-foreground"
			style={{ height: RULER_HEIGHT }}
		>
			{Array.from({ length: count }, (_, i) => (
				<span
					// biome-ignore lint/suspicious/noArrayIndexKey: the ticks are positions, they have no other identity
					key={i}
					className="absolute top-0 h-full border-l border-border pl-1 leading-7 tabular-nums"
					style={{ left: i * step * zoom }}
				>
					{formatTime(i * step * rate, rate)}
				</span>
			))}
		</div>
	);
}

// One clip: its box, the waveform of its own sound, the fades and the handles (the body moves it, the two edges
// trim it, the two dots set the fades). A gesture ends in one command; the core decides the result.
function ClipView({
	doc,
	track,
	clip,
	zoom,
	selected,
	gesture,
	begin,
}: {
	doc: SoundDocument;
	track: SoundTrack;
	clip: SoundClip;
	zoom: number;
	selected: boolean;
	gesture: Gesture | null;
	begin(g: Gesture): void;
}): ReactNode {
	const t = useT();
	const store = useSoundStore();
	const rate = doc.sample_rate;
	const box = clipBox(clip, rate, zoom);
	const handle = edgeWidth(box.width);
	const live = gesture?.clip.id === clip.id ? gesture : null;
	const shift = live?.kind === "move" ? live.dx : 0;
	const name = doc.document.assets?.[clip.asset]?.name ?? clip.asset;
	const fadeIn = samplesToPx(clip.fade_in, rate, zoom);
	const fadeOut = samplesToPx(clip.fade_out, rate, zoom);

	const press = (
		event: React.PointerEvent<HTMLElement>,
		kind: "body" | "start" | "end",
	): void => {
		event.stopPropagation();
		store.getState().select({ trackId: track.id, clipId: clip.id });
		if (track.locked) return;
		event.currentTarget.setPointerCapture(event.pointerId);
		if (kind === "body") {
			begin({ kind: "move", clip, track: track.id, x0: event.clientX, dx: 0 });
		} else {
			begin({ kind: "trim", clip, edge: kind, x0: event.clientX });
		}
	};

	return (
		<div
			data-testid="sound-clip"
			data-clip-id={clip.id}
			aria-current={selected}
			className={cn(
				"absolute top-1 overflow-hidden rounded-md border bg-surface-raised",
				selected ? "border-accent ring-1 ring-accent" : "border-border-strong",
				track.mute && "opacity-50",
			)}
			style={{
				left: box.left + shift,
				width: box.width,
				height: TRACK_HEIGHT - 8,
			}}
		>
			<Waveform
				soundId={doc.sound_id}
				revision={doc.revision}
				clipId={clip.id}
				width={box.width}
				height={TRACK_HEIGHT - 10}
				label={t("ui.sound.clip.waveform", { name })}
			/>
			<div
				aria-hidden="true"
				className="absolute inset-y-0 left-0 bg-gradient-to-r from-black/30 to-transparent"
				style={{ width: fadeIn }}
			/>
			<div
				aria-hidden="true"
				className="absolute inset-y-0 right-0 bg-gradient-to-l from-black/30 to-transparent"
				style={{ width: fadeOut }}
			/>
			<span
				className="pointer-events-none absolute top-0.5 max-w-[80%] truncate text-xs font-medium"
				style={{ left: Math.max(handle, fadeIn) + 16 }}
			>
				<UntrustedText>{name}</UntrustedText>
			</span>
			<button
				type="button"
				aria-label={t("ui.sound.clip.move", { name })}
				className="absolute inset-0 cursor-grab"
				onPointerDown={(e) => press(e, "body")}
				onKeyDown={(e) => {
					if (e.key === "Delete" || e.key === "Backspace") {
						void store
							.getState()
							.send([{ op: "clip.delete", args: { clip_id: clip.id } }]);
					}
				}}
			/>
			{(["start", "end"] as const).map((edge) => (
				<button
					type="button"
					key={edge}
					aria-label={t(
						edge === "start"
							? "ui.sound.clip.trim_start"
							: "ui.sound.clip.trim_end",
					)}
					data-testid={`sound-trim-${edge}`}
					className={cn(
						"absolute inset-y-0 z-10 cursor-ew-resize hover:bg-accent/30",
						edge === "start" ? "left-0" : "right-0",
					)}
					style={{ width: handle }}
					onPointerDown={(e) => press(e, edge)}
				/>
			))}
			{(["in", "out"] as const).map((side) => (
				<div
					key={side}
					role="slider"
					aria-label={t(
						side === "in" ? "ui.sound.clip.fade_in" : "ui.sound.clip.fade_out",
					)}
					aria-valuemin={0}
					aria-valuenow={side === "in" ? clip.fade_in : clip.fade_out}
					tabIndex={-1}
					data-testid={`sound-fade-${side}`}
					className="absolute top-0 z-20 size-3 cursor-pointer rounded-full border border-accent bg-background"
					style={
						side === "in"
							? { left: Math.max(handle, fadeIn) }
							: { right: Math.max(handle, fadeOut) }
					}
					onPointerDown={(e) => {
						e.stopPropagation();
						store.getState().select({ trackId: track.id, clipId: clip.id });
						if (track.locked) return;
						e.currentTarget.setPointerCapture(e.pointerId);
						begin({ kind: "fade", clip, side, x0: e.clientX });
					}}
				/>
			))}
		</div>
	);
}

function TrackHeader({
	track,
	selected,
}: {
	track: SoundTrack;
	selected: boolean;
}): ReactNode {
	const t = useT();
	const store = useSoundStore();
	const send = (op: string, args: Record<string, unknown>): void => {
		void store.getState().send([{ op, args: { track_id: track.id, ...args } }]);
	};
	const button = (on: boolean): string =>
		cn(
			"size-6 rounded border text-xs",
			on ? "border-accent bg-accent-soft" : "border-border",
		);
	return (
		<div
			data-testid="sound-track-header"
			aria-current={selected}
			className={cn(
				"flex flex-col justify-between border-b border-border p-2",
				selected && "bg-accent-soft",
			)}
			style={{ height: TRACK_HEIGHT }}
		>
			<button
				type="button"
				className="truncate text-left text-sm font-medium"
				onClick={() =>
					store.getState().select({ trackId: track.id, clipId: null })
				}
			>
				<UntrustedText>{track.name}</UntrustedText>
				<span className="ml-1 text-xs text-muted-foreground">
					{t(`ui.sound.track.kind_${track.kind}`)}
				</span>
			</button>
			<div className="flex gap-1">
				<button
					type="button"
					aria-pressed={track.mute}
					aria-label={t("ui.sound.track.mute")}
					className={button(track.mute)}
					onClick={() => send("track.mute", { mute: !track.mute })}
				>
					{t("ui.sound.track.mute_short")}
				</button>
				<button
					type="button"
					aria-pressed={track.solo}
					aria-label={t("ui.sound.track.solo")}
					className={button(track.solo)}
					onClick={() => send("track.solo", { solo: !track.solo })}
				>
					{t("ui.sound.track.solo_short")}
				</button>
				<button
					type="button"
					aria-pressed={track.locked}
					aria-label={t("ui.sound.track.lock")}
					className={button(track.locked)}
					onClick={() => send("track.update", { locked: !track.locked })}
				>
					{t("ui.sound.track.lock_short")}
				</button>
			</div>
		</div>
	);
}

// The time line: the ruler, one lane per track with its clips, the markers and the playhead. A click on an empty
// lane moves the playhead; a gesture on a clip sends one command when it ends.
export default function Timeline(): ReactNode {
	const t = useT();
	const engine = useAudioEngine();
	const store = useSoundStore();
	const doc = useSound((s) => s.doc);
	const zoom = useSound((s) => s.zoom);
	const playhead = useSound((s) => s.playhead);
	const selection = useSound((s) => s.selection);
	const [gesture, setGesture] = useState<Gesture | null>(null);
	const moved = useRef(false);

	if (doc === null) return null;
	const rate = doc.sample_rate;
	const width = timelineWidth(doc, zoom);

	const update = (event: React.PointerEvent): void => {
		if (gesture === null) return;
		const dx = event.clientX - gesture.x0;
		if (Math.abs(dx) > DRAG_SLOP_PX) moved.current = true;
		if (gesture.kind === "move") setGesture({ ...gesture, dx });
	};

	const finish = (event: React.PointerEvent<HTMLDivElement>): void => {
		const g = gesture;
		setGesture(null);
		const didMove = moved.current;
		moved.current = false;
		if (g === null || !didMove) return;
		const dx = event.clientX - g.x0;
		const state = store.getState();
		if (g.kind === "move") {
			const box = event.currentTarget.getBoundingClientRect();
			const lane = Math.floor(
				(event.clientY - box.top - RULER_HEIGHT) / TRACK_HEIGHT,
			);
			const target = doc.document.tracks[lane];
			const args: Record<string, unknown> = {
				clip_id: g.clip.id,
				start: movedStart(g.clip.start, dx, rate, zoom),
			};
			if (target !== undefined && target.id !== g.track)
				args.track_id = target.id;
			void state.send([{ op: "clip.move", args }]);
		} else if (g.kind === "trim") {
			const edgeAt = g.edge === "start" ? g.clip.start : clipEnd(g.clip);
			void state.send([
				{
					op: "clip.trim",
					args: {
						clip_id: g.clip.id,
						edge: g.edge,
						to: movedStart(edgeAt, dx, rate, zoom),
					},
				},
			]);
		} else {
			const base = g.side === "in" ? g.clip.fade_in : g.clip.fade_out;
			void state.send([
				{
					op: "clip.set_fade",
					args: {
						clip_id: g.clip.id,
						[g.side === "in" ? "fade_in" : "fade_out"]: movedStart(
							base,
							g.side === "in" ? dx : -dx,
							rate,
							zoom,
						),
					},
				},
			]);
		}
	};

	const seek = (event: React.MouseEvent<HTMLElement>): void => {
		// A click on a clip comes up here too: it selects the clip and moves nothing.
		if (event.target !== event.currentTarget) return;
		const left = event.currentTarget.getBoundingClientRect().left;
		const at = pxToSamples(event.clientX - left, rate, zoom);
		store.getState().setPlayhead(at);
		engine.seek(at / rate);
		store.getState().select({ clipId: null });
	};

	return (
		<div
			className="flex min-h-0 flex-1 overflow-auto"
			data-testid="sound-timeline"
		>
			<div
				className="sticky left-0 z-30 shrink-0 border-r border-border bg-ed-panel"
				style={{ width: HEADER_WIDTH }}
			>
				<div
					style={{ height: RULER_HEIGHT }}
					className="border-b border-border"
				/>
				{doc.document.tracks.map((track) => (
					<TrackHeader
						key={track.id}
						track={track}
						selected={selection.trackId === track.id}
					/>
				))}
			</div>
			<div
				className="relative shrink-0"
				style={{ width }}
				onPointerMove={update}
				onPointerUp={finish}
				data-testid="sound-lanes"
			>
				<Ruler doc={doc} zoom={zoom} />
				{doc.document.tracks.map((track) => (
					// biome-ignore lint/a11y/useKeyWithClickEvents: seeking by key is the job of the transport
					// biome-ignore lint/a11y/noStaticElementInteractions: a pointer surface, see the lanes above
					<div
						key={track.id}
						data-testid="sound-lane"
						data-track-id={track.id}
						className={cn(
							"relative border-b border-border",
							selection.trackId === track.id && "bg-accent-soft/30",
						)}
						style={{ height: TRACK_HEIGHT }}
						onClick={seek}
					>
						{track.clips.map((clip) => (
							<ClipView
								key={clip.id}
								doc={doc}
								track={track}
								clip={clip}
								zoom={zoom}
								selected={selection.clipId === clip.id}
								gesture={gesture}
								begin={setGesture}
							/>
						))}
					</div>
				))}
				{doc.document.markers.map((marker) => (
					<div
						key={marker.id}
						data-testid="sound-marker"
						className={cn(
							"pointer-events-none absolute top-0 bottom-0 w-px",
							marker.chapter ? "bg-warning" : "bg-info",
						)}
						style={{ left: samplesToPx(marker.at, rate, zoom) }}
					>
						<span className="absolute top-0 left-1 whitespace-nowrap rounded bg-surface px-1 text-xs">
							<UntrustedText>{marker.name}</UntrustedText>
						</span>
					</div>
				))}
				<div
					aria-hidden="true"
					data-testid="sound-playhead"
					className="pointer-events-none absolute top-0 bottom-0 z-20 w-px bg-destructive"
					style={{ left: samplesToPx(playhead, rate, zoom) }}
				/>
				{doc.document.tracks.length === 0 && (
					<p className="absolute inset-x-0 top-12 text-center text-sm text-muted-foreground">
						{t("ui.sound.timeline.empty")}
					</p>
				)}
			</div>
		</div>
	);
}
