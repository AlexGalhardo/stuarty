import {
	type ReactNode,
	useCallback,
	useEffect,
	useMemo,
	useRef,
	useState,
} from "react";

import { type Failure, FailureNote, failureOf } from "@/components/Failure";
import { Button } from "@/components/ui/button";
import { useT } from "@/lib/i18n";
import type { ApiClient } from "../../editor/api/client";
import type { Recording, RecordingMarkKind } from "../../editor/api/types";
import { formatClock } from "../../editor/record/recordFlow";
import type { RecordFlow } from "../../editor/record/useRecordFlow";
import { LevelMeter, useAudioLevel } from "./MediaChecks";

// A recording of this tab sends no answer of its own to the page while it records, so the page asks the service for
// its marks and its limits now and then.
const FACTS_MS = 2000;

function useTakeFacts(
	client: ApiClient,
	id: string | undefined,
): { facts: Recording | null; refresh(): void } {
	const [facts, setFacts] = useState<Recording | null>(null);
	const alive = useRef(true);
	const refresh = useCallback((): void => {
		if (id === undefined) return;
		client.getRecording(id).then(
			(result) => {
				if (alive.current) setFacts(result);
			},
			() => undefined,
		);
	}, [client, id]);
	useEffect(() => {
		alive.current = true;
		refresh();
		const timer = window.setInterval(refresh, FACTS_MS);
		return () => {
			alive.current = false;
			window.clearInterval(timer);
		};
	}, [refresh]);
	return { facts, refresh };
}

const GIB = 1024 ** 3;

// Frame 24c: the clock, the level of the sound, what the service says is left, and the marks. Every number is the
// service's or the recorder's; the level of a browser microphone is drawn from its stream and never stored.
export function StudioLive({
	flow,
	client,
}: {
	flow: RecordFlow;
	client: ApiClient;
}): ReactNode {
	const t = useT();
	const view = flow.view;
	const native = view.step === "recording" ? view.recording : null;
	const browser = view.step === "browser_live" ? view.state : null;
	const id = native?.recording_id ?? browser?.recordingId;
	const { facts: polled, refresh } = useTakeFacts(
		client,
		browser === null ? undefined : id,
	);
	const facts = native ?? polled;
	const elapsed = native?.duration_ms ?? browser?.elapsedMs ?? 0;
	const paused = native
		? native.state === "paused"
		: browser?.phase === "paused";
	const live = native
		? native.state === "recording" || native.state === "paused"
		: browser?.phase === "recording" || browser?.phase === "paused";
	const stream = useMemo(
		() => (id === undefined ? null : (flow.browserMicrophone?.() ?? null)),
		[id, flow.browserMicrophone],
	);
	const level = useAudioLevel(browser === null ? null : stream);
	const [failure, setFailure] = useState<Failure | null>(null);
	const [marking, setMarking] = useState(false);

	const mark = useCallback(
		async (kind: RecordingMarkKind): Promise<void> => {
			if (id === undefined) return;
			setMarking(true);
			setFailure(null);
			try {
				await client.markRecording(id, kind, elapsed);
				refresh();
			} catch (error) {
				setFailure(failureOf(error));
			} finally {
				setMarking(false);
			}
		},
		[client, id, elapsed, refresh],
	);

	const limits = facts?.limits;
	const marks = facts?.marks ?? [];
	const micTrack = native?.tracks?.some((track) => track.kind === "microphone");
	return (
		<div className="grid gap-4" data-record-studio-live="">
			<div className="flex flex-wrap items-center gap-3">
				<span
					className={`inline-flex items-center gap-2 rounded-md px-3 py-1 text-sm font-semibold ${
						paused
							? "bg-surface-hover text-text"
							: "bg-danger text-text-on-danger"
					}`}
				>
					<span aria-hidden="true" className="size-2 rounded-full bg-current" />
					{paused ? t("ui.editor.record.paused") : t("ui.record.rec")}
				</span>
				<span
					role="timer"
					aria-label={t("ui.editor.record.elapsed", {
						time: formatClock(elapsed),
					})}
					data-record-clock=""
					className="text-5xl font-semibold tabular-nums"
				>
					{formatClock(elapsed)}
				</span>
			</div>
			<p
				role="status"
				className="sr-only"
				data-record-status=""
				data-record-browser-live={browser?.phase}
			>
				{paused
					? t("ui.editor.record.paused")
					: live
						? t("ui.editor.record.recording")
						: t("ui.editor.record.finishing")}
			</p>
			<section className="grid gap-2" aria-labelledby="record-levels">
				<h3 id="record-levels" className="text-sm font-semibold">
					{t("ui.record.levels")}
				</h3>
				{native !== null && micTrack === true && (
					<LevelMeter
						level={native.levels?.microphone ?? 0}
						label={t("ui.editor.record.meter_microphone")}
						kind="microphone"
					/>
				)}
				{native !== null &&
					native.tracks?.some((track) => track.kind === "system") === true && (
						<LevelMeter
							level={native.levels?.system ?? 0}
							label={t("ui.editor.record.meter_system")}
							kind="system"
						/>
					)}
				{browser !== null && stream !== null && (
					<LevelMeter
						level={level}
						label={t("ui.editor.record.meter_microphone")}
						kind="microphone"
					/>
				)}
				{(native !== null
					? micTrack !== true
					: browser !== null && stream === null) && (
					<p className="text-sm text-text-muted">{t("ui.record.no_levels")}</p>
				)}
			</section>
			<section className="grid gap-2" aria-labelledby="record-marks">
				<h3 id="record-marks" className="text-sm font-semibold">
					{t("ui.record.marks")}
				</h3>
				<div className="flex flex-wrap gap-2">
					<Button
						type="button"
						variant="outline"
						size="sm"
						disabled={marking || !live}
						data-record-mark="good"
						onClick={() => void mark("good")}
					>
						{t("ui.record.mark_take")}
					</Button>
					<Button
						type="button"
						variant="outline"
						size="sm"
						disabled={marking || !live}
						data-record-mark="mistake"
						onClick={() => void mark("mistake")}
					>
						{t("ui.record.mark_mistake")}
					</Button>
				</div>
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
								<span className="tabular-nums text-text-muted">
									{formatClock(entry.at_ms)}
								</span>
							</li>
						))}
					</ol>
				)}
				<p className="text-xs text-text-muted">{t("ui.record.marks_agent")}</p>
				<FailureNote failure={failure} />
			</section>
			{limits !== undefined && (
				<dl
					className="grid grid-cols-2 gap-x-4 gap-y-1 text-sm"
					data-record-limits=""
				>
					<dt className="text-text-muted">{t("ui.record.free_space")}</dt>
					<dd className="tabular-nums">
						{limits.free_bytes === undefined
							? t("ui.record.unknown")
							: t("ui.record.gigabytes", {
									size: (limits.free_bytes / GIB).toFixed(1),
								})}
					</dd>
					<dt className="text-text-muted">{t("ui.record.longest")}</dt>
					<dd className="tabular-nums">
						{t("ui.record.hours", {
							count: +(limits.max_seconds / 3600).toFixed(1),
						})}
					</dd>
				</dl>
			)}
		</div>
	);
}
