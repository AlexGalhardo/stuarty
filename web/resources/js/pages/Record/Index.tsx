import { Head } from "@inertiajs/react";
import { Circle, Monitor, ShieldCheck, Video } from "lucide-react";
import {
	type ReactNode,
	useCallback,
	useEffect,
	useMemo,
	useRef,
	useState,
} from "react";

import { FailureNote } from "@/components/Failure";
import { Notice } from "@/components/Notice";
import { type Option, OptionSelect } from "@/components/OptionSelect";
import { PageHeader, PageHeaderAction } from "@/components/PageHeader";
import UntrustedText from "@/components/UntrustedText";
import { Button } from "@/components/ui/button";
import { apiTransport, scopedToTimeline } from "@/lib/api";
import { useT } from "@/lib/i18n";
import { useUnsavedGuard } from "@/lib/unsaved";
import { createClient } from "../../editor/api/client";
import type { Recording } from "../../editor/api/types";
import type { CaptureChoice } from "../../editor/record/browserRecorder";
import RecordPanel, {
	Decided,
	ProposalList,
} from "../../editor/record/RecordPanel";
import RecordTeleprompter from "../../editor/record/RecordTeleprompter";
import {
	DEFAULT_FPS,
	formatClock,
	NO_EXTRAS,
	needsDecision,
} from "../../editor/record/recordFlow";
import {
	type RecordFlow,
	useRecordFlow,
} from "../../editor/record/useRecordFlow";
import { useDeviceCheck } from "./MediaChecks";
import { PolishTake, StyleControls, type TakeStyle } from "./PolishTake";
import { PreparedPlans } from "./Prepared";
import { ReviewTake } from "./ReviewTake";
import {
	BrowserSetup,
	type NativeChoice,
	NativeSetup,
	nativeSource,
	SETUP_FORM,
} from "./Setup";
import { Live, StagePreview } from "./StagePreview";
import {
	LiveActions,
	LiveBand,
	LiveSide,
	LiveStage,
	useLiveTake,
} from "./StudioLive";
import { BrowserNotes, SystemFacts } from "./SystemFacts";

type Client = ReturnType<typeof createClient>;

const CARD = "grid gap-3 rounded-lg border border-border bg-surface p-4";
const COUNTDOWN_SECONDS = 3;
const PAGE_OF_PROJECTS = 100;

// Every project of the person, page by page; null until the first answer.
function useProjects(client: Client): Option[] | null {
	const [projects, setProjects] = useState<Option[] | null>(null);
	useEffect(() => {
		let active = true;
		const read = async (): Promise<void> => {
			const all: Option[] = [];
			let cursor: string | undefined;
			do {
				const page = await client.listProjects({
					limit: PAGE_OF_PROJECTS,
					...(cursor === undefined ? {} : { cursor }),
				});
				all.push(
					...page.projects.map((p) => ({
						value: p.id,
						label: p.name,
					})),
				);
				cursor = page.next_cursor ?? undefined;
			} while (active && cursor !== undefined);
			if (active) setProjects(all);
		};
		void read().catch(() => undefined);
		return () => {
			active = false;
		};
	}, [client]);
	return projects;
}

export default function Index(): ReactNode {
	const t = useT();
	const client = useMemo(() => createClient(apiTransport), []);
	const projects = useProjects(client);
	const projectList = projects ?? [];
	// "" is a standalone session: the take needs no project (SDD-025 section 21.1)
	const [destination, setDestination] = useState("");
	const flow = useRecordFlow(
		client,
		destination === "" ? undefined : destination,
		true,
		{ countdown: COUNTDOWN_SECONDS },
	);
	const [style, setStyle] = useState<TakeStyle>({
		layout: "screen_only",
		corner: "bottom_right",
		background: "",
	});
	const [native, setNative] = useState<NativeChoice>({
		kind: "display",
		source: "",
		fps: DEFAULT_FPS,
		extras: NO_EXTRAS,
	});
	const [choice, setChoice] = useState<CaptureChoice>({
		microphone: true,
		camera: false,
		displayAudio: false,
		surface: "monitor",
	});
	const microphone = useDeviceCheck("microphone", choice.microphoneId);
	const camera = useDeviceCheck("camera", choice.cameraId);
	const [script, setScript] = useState("");
	// the take the person has just confirmed or attached: it goes on the timeline by itself
	const [fresh, setFresh] = useState<string | null>(null);

	const { view } = flow;
	const live = useLiveTake(flow, client);
	const setup = view.step === "pick" || view.step === "browser";
	const counting = flow.countdown ?? null;
	useUnsavedGuard(live !== null, t("ui.record.leave"));

	const nameOf = (id: string): string =>
		projectList.find((project) => project.value === id)?.label ??
		t("ui.record.standalone");
	const isSession = (id: string): boolean =>
		projects !== null && !projects.some((project) => project.value === id);

	const ready =
		view.step === "pick"
			? nativeSource(view.sources, native) !== undefined
			: view.step === "browser" && view.capability.ok;

	function startNative(): void {
		if (view.step !== "pick" || flow.busy) return;
		const source = nativeSource(view.sources, native);
		if (source === undefined) return;
		void flow.start(
			native.kind,
			source.id,
			native.kind === "window" ? source.name : "",
			native.fps,
			native.extras,
		);
	}

	function startBrowser(): void {
		if (flow.busy) return;
		// the recording asks for the devices itself
		microphone.release();
		camera.release();
		void flow.startBrowser(choice);
	}

	function adjust(recording: Recording): void {
		const { plan } = recording;
		if (plan === undefined) return;
		setNative({
			kind: recording.source.kind === "window" ? "window" : "display",
			source: plan.source_id,
			fps: plan.fps,
			extras: {
				microphone: plan.microphone ?? "",
				systemAudio: plan.system_audio === true,
				camera: plan.camera ?? "",
				events: plan.events === true,
			},
		});
		setDestination(isSession(recording.project_id) ? "" : recording.project_id);
		document.getElementById(SETUP_FORM)?.scrollIntoView({ block: "start" });
	}

	const attach = useCallback(
		async (id: string, projectId: string): Promise<void> => {
			await client.confirmRecording(id, projectId);
			setFresh(id);
			await flow.openTake?.(id);
		},
		[client, flow.openTake],
	);

	const destinationField = {
		value: destination,
		options: [{ value: "", label: t("ui.record.standalone") }, ...projectList],
		onChange: setDestination,
	};
	const take = view.step === "added" ? view.recording : null;
	// The first timeline of a project has the id of the project, so in a project of several an id alone does not say
	// which one is edited: every call of the polish names its timeline, as the editor does.
	const takeTimeline = take?.timeline_id ?? take?.project_id ?? "";
	const takeClient = useMemo(
		() => createClient(scopedToTimeline(apiTransport, takeTimeline)),
		[takeTimeline],
	);
	const withCamera =
		view.step === "pick" ? native.extras.camera !== "" : choice.camera;

	return (
		<div className="mx-auto flex max-w-6xl flex-col gap-5">
			<Head title={t("ui.record.title")} />
			<PageHeader
				title={
					live === null
						? t("ui.record.title")
						: t("ui.record.live_title", {
								project: nameOf(live.facts?.project_id ?? destination),
							})
				}
				description={
					live !== null
						? t("ui.record.live_text", {
								what: [
									t(`ui.record.live_source.${live.surface}`),
									...live.tracks.map((kind) =>
										t(`ui.record.live_track.${kind}`),
									),
								].join(", "),
							})
						: setup
							? t(
									view.step === "browser"
										? "ui.record.description_browser"
										: "ui.record.description",
								)
							: undefined
				}
				actions={
					setup && (
						<>
							<span
								className="inline-flex items-center gap-2 rounded-md border border-border px-3 py-2 text-sm"
								data-record-mode={view.step === "pick" ? "native" : "browser"}
							>
								<Monitor aria-hidden="true" className="size-4" />
								{t(
									view.step === "pick"
										? "ui.record.native"
										: "ui.record.browser",
								)}
							</span>
							<Button asChild variant="outline" size="lg">
								<a href="#record-facts">
									<ShieldCheck aria-hidden="true" />
									{t("ui.record.permissions")}
								</a>
							</Button>
							<PageHeaderAction
								type="submit"
								form={SETUP_FORM}
								disabled={!ready || flow.busy}
								data-record-start=""
							>
								<Circle aria-hidden="true" />
								{flow.busy
									? t("ui.editor.record.starting")
									: t("ui.editor.record.start")}
							</PageHeaderAction>
						</>
					)
				}
			/>
			{counting !== null && (
				<Countdown left={counting} cancel={flow.cancelCountdown} />
			)}
			{live !== null && <LiveBand take={live} />}
			{view.step === "browser" && (
				<Notice tone="warning" title={t("ui.record.web_title")}>
					{t("ui.record.web_text")}
				</Notice>
			)}
			{view.step === "pick" && (view.prepared ?? []).length > 0 && (
				<PreparedPlans
					prepared={view.prepared ?? []}
					sources={view.sources}
					busy={flow.busy}
					onStart={(id) => void flow.startPrepared(id)}
					onAdjust={adjust}
					onDelete={(id) => void flow.remove(id)}
					onScript={setScript}
				/>
			)}
			{view.step === "review" ? (
				<div data-record-step="review">
					<ReviewTake
						key={view.recording.recording_id}
						recording={view.recording}
						projectName={nameOf(view.recording.project_id)}
						standalone={isSession(view.recording.project_id)}
						projects={projectList}
						busy={flow.busy}
						onConfirm={(projectId) => {
							setFresh(view.recording.recording_id);
							void flow.confirm(undefined, projectId);
						}}
						onDismiss={() => void flow.dismiss()}
						onDelete={() => void flow.remove()}
					/>
					<FailureNote failure={flow.failure} />
				</div>
			) : take !== null ? (
				<div className="grid gap-4" data-record-step="added">
					<Decided notice={flow.notice} />
					{needsDecision(take) && (
						<section className={CARD}>
							<ProposalList recordings={[take]} flow={flow} />
						</section>
					)}
					<PolishTake
						key={`${take.recording_id} ${take.project_id}`}
						client={takeClient}
						take={take}
						style={style}
						setStyle={setStyle}
						fresh={fresh === take.recording_id}
						projects={projectList}
						attach={(projectId) => attach(take.recording_id, projectId)}
						onReset={() => {
							setFresh(null);
							flow.reset();
						}}
					/>
					<FailureNote failure={flow.failure} />
				</div>
			) : (
				<div
					className={`grid min-w-0 items-start gap-4 ${
						live === null
							? "lg:grid-cols-[minmax(0,6fr)_minmax(0,5fr)]"
							: "lg:grid-cols-[minmax(0,5fr)_minmax(0,2fr)]"
					}`}
				>
					<div className={setup ? "grid min-w-0 gap-4" : `${CARD} min-w-0`}>
						<RecordPanel
							flow={flow}
							onClose={flow.reset}
							studio
							studioLive={
								live === null ? undefined : (
									<LiveStage take={live} style={style} />
								)
							}
							studioActions={
								live === null ? undefined : <LiveActions take={live} />
							}
							studioSetup={
								view.step === "pick" ? (
									<NativeSetup
										sources={view.sources}
										choice={native}
										setChoice={setNative}
										destination={destinationField}
										onStart={startNative}
									/>
								) : view.step === "browser" ? (
									<BrowserSetup
										capability={view.capability}
										choice={choice}
										setChoice={setChoice}
										destination={destinationField}
										microphone={microphone}
										camera={camera}
										onStart={startBrowser}
									/>
								) : undefined
							}
						/>
						{live !== null && (
							<p className="text-sm text-text-muted">
								{t("ui.record.live_note")}
							</p>
						)}
						{setup && (
							<section className={CARD}>
								<StyleControls value={style} onChange={setStyle} />
								{style.layout !== "screen_only" && !withCamera && (
									<p className="text-sm text-text-muted">
										{t("ui.record.turn_camera_on")}
									</p>
								)}
							</section>
						)}
						{view.step === "loading" && flow.failure !== null && (
							<Button
								type="button"
								variant="outline"
								className="justify-self-start"
								onClick={flow.reset}
							>
								{t("ui.record.try_again")}
							</Button>
						)}
					</div>
					{(setup || live !== null) && (
						<div className="grid min-w-0 gap-4">
							{setup && (
								<section className={CARD}>
									<h2 className="text-base font-semibold">
										{t("ui.record.preview_card")}
									</h2>
									<StagePreview
										style={style}
										screen={null}
										camera={camera.stream}
										label={t("ui.record.preview_label", {
											layout: t(`ui.record.layouts.${style.layout}`),
										})}
										screenLabel={t("ui.record.screen_view")}
										cameraLabel={t("ui.record.camera_view")}
									/>
									{camera.stream !== null && style.layout === "screen_only" && (
										<div className="aspect-video w-1/2 overflow-hidden rounded-md border border-border">
											<Live
												stream={camera.stream}
												label={t("ui.record.camera_view")}
											/>
										</div>
									)}
									<p className="text-sm text-text-muted">
										{t(
											view.step === "pick"
												? "ui.record.keys_native"
												: "ui.record.keys_browser",
										)}
									</p>
								</section>
							)}
							{live !== null && <LiveSide take={live} />}
							{(setup || script !== "") && (
								<TeleprompterCard
									key="teleprompter"
									script={script}
									setScript={setScript}
									projects={projectList}
								/>
							)}
						</div>
					)}
				</div>
			)}
			{view.step === "browser" && view.capability.ok && <BrowserNotes />}
			{view.step === "pick" && <SystemFacts sources={view.sources} />}
			{view.step === "browser" && <SystemFacts capability={view.capability} />}
			<RecentTakes
				flow={flow}
				busy={live !== null || flow.busy}
				nameOf={nameOf}
				onOpen={(id) => {
					setFresh(null);
					void flow.openTake?.(id);
				}}
			/>
		</div>
	);
}

// The seconds before the capture. The focus goes to Cancel, so a key stops it before anything is recorded.
function Countdown({
	left,
	cancel,
}: {
	left: number;
	cancel: (() => void) | undefined;
}): ReactNode {
	const t = useT();
	const button = useRef<HTMLButtonElement>(null);
	useEffect(() => button.current?.focus(), []);
	return (
		<div
			className="flex flex-wrap items-center gap-4 rounded-lg border border-accent bg-accent-soft p-4"
			data-record-countdown={left}
		>
			<span
				aria-hidden="true"
				className="text-5xl font-semibold tabular-nums text-accent-text"
			>
				{left}
			</span>
			<p role="status" className="min-w-0 flex-1">
				{t("ui.record.countdown", { seconds: left })}
			</p>
			<Button ref={button} type="button" variant="outline" onClick={cancel}>
				{t("ui.record.cancel")}
			</Button>
		</div>
	);
}

// The teleprompter stays on the page while the take is recorded: it is read then. Its speed, size and mirror are its
// own controls (SDD-025 section 20.3).
function TeleprompterCard({
	script,
	setScript,
	projects,
}: {
	script: string;
	setScript(id: string): void;
	projects: readonly Option[];
}): ReactNode {
	const t = useT();
	return (
		<section className={CARD} data-record-script="">
			<h2 className="text-base font-semibold">{t("ui.record.teleprompter")}</h2>
			<div className="grid gap-1 text-sm">
				<span aria-hidden="true">{t("ui.record.script_project")}</span>
				<OptionSelect
					label={t("ui.record.script_project")}
					className="w-full"
					value={script}
					options={[
						{ value: "", label: t("ui.record.select_project") },
						...projects,
					]}
					onChange={setScript}
				/>
			</div>
			{script !== "" && <RecordTeleprompter key={script} projectId={script} />}
		</section>
	);
}

// The takes of every project, newest first. An added take is an asset of its project and is deleted there, so it
// opens in the editor and has no Delete here.
function RecentTakes({
	flow,
	busy,
	nameOf,
	onOpen,
}: {
	flow: RecordFlow;
	busy: boolean;
	nameOf(id: string): string;
	onOpen(id: string): void;
}): ReactNode {
	const t = useT();
	const takes = (flow.recent ?? []).filter((r) => r.state !== "cancelled");
	return (
		<section
			aria-labelledby="record-recent"
			className="rounded-lg border border-border bg-surface p-4"
		>
			<h2 id="record-recent" className="mb-2 text-base font-semibold">
				{t("ui.record.recent")}
			</h2>
			{takes.length === 0 && (
				<p className="text-sm text-text-muted">{t("ui.record.empty")}</p>
			)}
			<ul className="divide-y divide-border">
				{takes.map((recording) => {
					const added =
						recording.state === "ready" && recording.review === "added";
					const kind = t(`ui.record.source.${recording.source.kind}`);
					return (
						<li
							key={recording.recording_id}
							className="flex flex-wrap items-center gap-3 py-2"
							data-record-take={recording.recording_id}
						>
							<Video aria-hidden="true" className="size-4 shrink-0" />
							<div className="min-w-0 flex-1 basis-48">
								<UntrustedText>{recording.source.name || kind}</UntrustedText>
								<p className="text-sm tabular-nums text-text-muted">
									{kind} · {formatClock(recording.duration_ms)} ·{" "}
									{t(`ui.record.state.${recording.state}`)} ·{" "}
									<UntrustedText>{nameOf(recording.project_id)}</UntrustedText>
								</p>
							</div>
							{recording.state === "ready" && (
								<Button
									type="button"
									variant="outline"
									size="sm"
									disabled={busy}
									onClick={() => onOpen(recording.recording_id)}
								>
									{t("ui.record.open_take")}
								</Button>
							)}
							{added && !busy && (
								<Button asChild variant="outline" size="sm">
									<a
										href={`/editor/${encodeURIComponent(
											recording.timeline_id ?? recording.project_id,
										)}`}
									>
										{t("ui.record.open_editor")}
									</a>
								</Button>
							)}
							{((recording.state === "ready" && !added) ||
								recording.state === "failed") && (
								<Button
									type="button"
									variant="ghost"
									size="sm"
									disabled={busy}
									onClick={() => void flow.remove(recording.recording_id)}
								>
									{t("ui.editor.record.delete")}
								</Button>
							)}
						</li>
					);
				})}
			</ul>
		</section>
	);
}
