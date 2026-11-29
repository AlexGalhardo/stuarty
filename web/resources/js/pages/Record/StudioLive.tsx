import { Flag } from "lucide-react";
import { type ReactNode, useCallback, useEffect, useState } from "react";

import { type Failure, FailureNote, failureOf } from "@/components/Failure";
import { Button } from "@/components/ui/button";
import { useLocale, useT } from "@/lib/i18n";
import type { ApiClient } from "../../editor/api/client";
import type { Recording, RecordingMarkKind } from "../../editor/api/types";
import {
	type BrowserStreams,
	NO_STREAMS,
} from "../../editor/record/browserRecorder";
import { formatClock } from "../../editor/record/recordFlow";
import type { RecordFlow } from "../../editor/record/useRecordFlow";
import { LevelMeter, useAudioLevel } from "./MediaChecks";
import type { TakeStyle } from "./PolishTake";
import { StagePreview } from "./StagePreview";

// A recording of this tab sends no answer of its own to the page while it records, so the page asks the service for
// its marks and its limits now and then.
const FACTS_MS = 2000;
const GIB = 1024 ** 3;
const CARD = "grid gap-3 rounded-lg border border-border bg-surface p-4";

// What the live stage draws. Every number is the service's or the recorder's.
export interface LiveTake {
	elapsedMs: number;
	phase: "recording" | "paused" | "finishing";
	browserPhase: string | undefined;
	streams: BrowserStreams;
	// what the take holds besides the screen
	tracks: readonly ("microphone" | "system" | "camera")[];
	surface: "browser" | "display" | "window";
	facts: Recording | null;
	marking: boolean;
	failure: Failure | null;
	mark(kind: RecordingMarkKind): void;
}

// The take that is being recorded, or null: the native one the service reports, or the one this tab makes.
export function useLiveTake(
	flow: RecordFlow,
	client: ApiClient,
): LiveTake | null {
	const { view } = flow;
	const native = view.step === "recording" ? view.recording : null;
	const browser = view.step === "browser_live" ? view.state : null;
	const id = native?.recording_id ?? browser?.recordingId;
	const polledId = browser?.recordingId;

	const [polled, setPolled] = useState<Recording | null>(null);
	const [asked, setAsked] = useState(0);
	useEffect(() => {
		if (polledId === undefined) return;
		let active = true;
		const ask = (): void => {
			client.getRecording(polledId).then(
				(result) => {
					if (active) setPolled(result);
				},
				() => undefined,
			);
		};
		if (asked >= 0) ask();
		const timer = window.setInterval(ask, FACTS_MS);
		return () => {
			active = false;
			window.clearInterval(timer);
		};
	}, [client, polledId, asked]);

	const elapsedMs = native?.duration_ms ?? browser?.elapsedMs ?? 0;
	// one message for one take: a mark that failed on the last one is not the next one's
	const [failed, setFailed] = useState<{ id: string; failure: Failure }>();
	const [marking, setMarking] = useState(false);
	const mark = useCallback(
		async (kind: RecordingMarkKind): Promise<void> => {
			if (id === undefined) return;
			setMarking(true);
			setFailed(undefined);
			try {
				await client.markRecording(id, kind, elapsedMs);
				setAsked((n) => n + 1);
			} catch (error) {
				setFailed({ id, failure: failureOf(error) });
			} finally {
				setMarking(false);
			}
		},
		[client, id, elapsedMs],
	);

	if (native === null && browser === null) return null;

	const kinds = new Set(native?.tracks?.map((track) => track.kind));
	const phase = native?.state ?? browser?.phase;
	return {
		elapsedMs,
		phase: phase === "recording" || phase === "paused" ? phase : "finishing",
		browserPhase: browser?.phase,
		streams: flow.browserStreams?.() ?? NO_STREAMS,
		tracks: (["microphone", "system", "camera"] as const).filter((kind) =>
			browser === null
				? kinds.has(kind)
				: {
						microphone: browser.shared.microphone,
						system: browser.shared.displayAudio,
						camera: browser.shared.camera,
					}[kind],
		),
		surface:
			native === null
				? "browser"
				: native.source.kind === "window"
					? "window"
					: "display",
		facts: native ?? (polled?.recording_id === id ? polled : null),
		marking,
		failure: failed?.id === id ? (failed?.failure ?? null) : null,
		mark: (kind) => void mark(kind),
	};
}

// The band of frames 24c and 24f: it stays at the top of the page while a capture is on (ADR-0051 item 4).
export function LiveBand({ take }: { take: LiveTake }): ReactNode {
	const t = useT();
	return (
		<div
			className="sticky top-16 z-20 flex items-center gap-2 rounded-md border border-danger-text bg-danger-soft px-3 py-2 text-sm font-semibold text-danger-text"
			data-record-band={take.phase}
		>
			<span aria-hidden="true" className="size-2 rounded-full bg-current" />
			<span role="status" data-record-browser-live={take.browserPhase}>
				{take.phase === "paused"
					? t("ui.editor.record.paused")
					: take.phase === "recording"
						? t("ui.editor.record.recording")
						: t("ui.editor.record.finishing")}
			</span>
			<span className="tabular-nums">{formatClock(take.elapsedMs)}</span>
		</div>
	);
}

// Frame 24c, the picture: the streams of this tab, or a drawing when the desktop helper captures (it sends no frame).
export function LiveStage({
	take,
	style,
}: {
	take: LiveTake;
	style: TakeStyle;
}): ReactNode {
	const t = useT();
	const shown =
		take.tracks.includes("camera") && style.layout !== "screen_only"
			? style
			: { ...style, layout: "screen_only" as const };
	return (
		<div className="grid gap-3" data-record-studio-live="">
			<StagePreview
				style={shown}
				screen={take.streams.screen}
				camera={take.streams.camera}
				label={t("ui.record.live_preview")}
				screenLabel={t("ui.record.screen_view")}
				cameraLabel={t("ui.record.camera_view")}
			>
				<div
					className={`absolute left-3 top-3 z-20 inline-flex items-center gap-2 rounded-md px-3 py-1 font-semibold ${
						take.phase === "recording"
							? "bg-danger text-text-on-danger"
							: "border border-border bg-surface text-text"
					}`}
				>
					<span aria-hidden="true" className="size-2 rounded-full bg-current" />
					<span className="text-sm">
						{take.phase === "paused"
							? t("ui.editor.record.paused")
							: t("ui.record.rec")}
					</span>
					<span
						role="timer"
						aria-label={t("ui.editor.record.elapsed", {
							time: formatClock(take.elapsedMs),
						})}
						data-record-clock=""
						className="text-2xl tabular-nums"
					>
						{formatClock(take.elapsedMs)}
					</span>
				</div>
			</StagePreview>
		</div>
	);
}

// The marks of frame 24c, beside Pause and Stop.
export function LiveActions({ take }: { take: LiveTake }): ReactNode {
	const t = useT();
	const disabled = take.marking || take.phase === "finishing";
	return (
		<>
			<Button
				type="button"
				variant="outline"
				disabled={disabled}
				data-record-mark="good"
				onClick={() => take.mark("good")}
			>
				<Flag aria-hidden="true" />
				{t("ui.record.mark_take")}
			</Button>
			<Button
				type="button"
				variant="outline"
				disabled={disabled}
				data-record-mark="mistake"
				onClick={() => take.mark("mistake")}
			>
				{t("ui.record.mark_mistake")}
			</Button>
		</>
	);
}

// Frame 24c, the side: the level of each sound track, the marks, and the free space and the limit the service reports.
// The level of a browser track is drawn from its stream and never stored.
export function LiveSide({ take }: { take: LiveTake }): ReactNode {
	const t = useT();
	const locale = useLocale();
	const browser = take.surface === "browser";
	const microphone = useAudioLevel(take.streams.microphone);
	const system = useAudioLevel(take.streams.screen);
	const levels = take.facts?.levels;
	const limits = take.facts?.limits;
	const marks = take.facts?.marks ?? [];
	return (
		<>
			<section className={CARD} aria-labelledby="record-levels">
				<h2 id="record-levels" className="text-base font-semibold">
					{t("ui.record.levels")}
				</h2>
				{take.tracks.includes("microphone") && (
					<LevelMeter
						level={browser ? microphone : (levels?.microphone ?? 0)}
						label={t("ui.record.track.microphone")}
						kind="microphone"
					/>
				)}
				{take.tracks.includes("system") && (
					<>
						<LevelMeter
							level={browser ? system : (levels?.system ?? 0)}
							label={t("ui.record.track.system")}
							kind="system"
						/>
						<p className="text-xs text-text-muted">
							{t("ui.record.system_note")}
						</p>
					</>
				)}
				{!take.tracks.includes("microphone") &&
					!take.tracks.includes("system") && (
						<p className="text-sm text-text-muted">
							{t("ui.record.no_levels")}
						</p>
					)}
			</section>
			<section className={CARD} aria-labelledby="record-marks">
				<h2 id="record-marks" className="text-base font-semibold">
					{t("ui.record.marks")}
				</h2>
				{marks.length === 0 ? (
					<p className="text-sm text-text-muted">
						{t("ui.record.marks_empty")}
					</p>
				) : (
					<ol className="grid gap-1 text-sm" data-record-marks="">
						{marks.map((entry) => (
							<li key={entry.n} className="flex justify-between gap-3">
								<span>
									{t(`ui.record.mark_kind.${entry.kind}`, { n: entry.n })}
								</span>
								<span className="font-semibold tabular-nums">
									{formatClock(entry.at_ms)}
								</span>
							</li>
						))}
					</ol>
				)}
				<p className="text-xs text-text-muted">{t("ui.record.marks_agent")}</p>
				<FailureNote failure={take.failure} />
			</section>
			{limits !== undefined && (
				<section className={CARD} aria-labelledby="record-disk">
					<h2 id="record-disk" className="text-base font-semibold">
						{t("ui.record.disk")}
					</h2>
					<dl className="grid gap-1 text-sm" data-record-limits="">
						<div className="flex justify-between gap-3">
							<dt className="text-text-muted">{t("ui.record.free_space")}</dt>
							<dd className="font-semibold tabular-nums">
								{limits.free_bytes === undefined
									? t("ui.record.unknown")
									: gigabytes(limits.free_bytes, locale)}
							</dd>
						</div>
						<div className="flex justify-between gap-3">
							<dt className="text-text-muted">{t("ui.record.longest")}</dt>
							<dd className="font-semibold tabular-nums">
								{longest(limits.max_seconds)}
							</dd>
						</div>
						<div className="flex justify-between gap-3">
							<dt className="text-text-muted">{t("ui.record.largest")}</dt>
							<dd className="font-semibold tabular-nums">
								{gigabytes(limits.max_bytes, locale)}
							</dd>
						</div>
					</dl>
				</section>
			)}
		</>
	);
}

function gigabytes(bytes: number, locale: string): string {
	return new Intl.NumberFormat(locale, {
		style: "unit",
		unit: "gigabyte",
		minimumFractionDigits: 1,
		maximumFractionDigits: 1,
	}).format(bytes / GIB);
}

// The limit as hours and minutes, so that 90 seconds is not "0 hours".
function longest(seconds: number): string {
	const hours = Math.floor(seconds / 3600);
	const minutes = Math.floor((seconds % 3600) / 60);
	const rest = seconds % 60;
	return [
		...(hours > 0 ? [`${hours} h`] : []),
		...(minutes > 0 ? [`${minutes} min`] : []),
		...(rest > 0 ? [`${rest} s`] : []),
	].join(" ");
}
