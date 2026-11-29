import { Head } from "@inertiajs/react";
import { Monitor, Video } from "lucide-react";
import { type ReactNode, useEffect, useMemo, useState } from "react";

import { PageHeader } from "@/components/PageHeader";
import UntrustedText from "@/components/UntrustedText";
import { Button } from "@/components/ui/button";
import { apiTransport } from "@/lib/api";
import { useT } from "@/lib/i18n";
import { useUnsavedGuard } from "@/lib/unsaved";
import { createClient } from "../../editor/api/client";
import type { Recording } from "../../editor/api/types";
import RecordPanel from "../../editor/record/RecordPanel";
import RecordTeleprompter from "../../editor/record/RecordTeleprompter";
import { formatClock } from "../../editor/record/recordFlow";
import { useRecordFlow } from "../../editor/record/useRecordFlow";
import { MediaChecks } from "./MediaChecks";
import { PolishTake, StyleControls, type TakeStyle } from "./PolishTake";
import { StudioLive } from "./StudioLive";
import { SystemFacts } from "./SystemFacts";

type Client = ReturnType<typeof createClient>;
type Projects = Awaited<ReturnType<Client["listProjects"]>>["projects"];

function useProjects(client: Client): Projects {
	const [projects, setProjects] = useState<Projects>([]);
	useEffect(() => {
		let active = true;
		void client.listProjects().then(
			(result) => {
				if (active) setProjects(result.projects);
			},
			() => undefined,
		);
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
	// "" is a standalone session: the take needs no project (SDD-025 section 21.1)
	const [destination, setDestination] = useState("");
	const flow = useRecordFlow(
		client,
		destination === "" ? undefined : destination,
		true,
	);
	const [style, setStyle] = useState<TakeStyle>({
		layout: "screen_only",
		corner: "bottom_right",
		background: "",
	});
	const [script, setScript] = useState("");
	const [teleprompter, setTeleprompter] = useState(false);
	const view = flow.view;
	const live = view.step === "recording" || view.step === "browser_live";
	const take = view.step === "added" ? view.recording : null;
	const setup = view.step === "pick" || view.step === "browser";
	const prepared = view.step === "pick" ? (view.prepared ?? []) : [];
	useUnsavedGuard(live, t("ui.record.leave"));

	const destinationName =
		projects.find((project) => project.id === destination)?.name ??
		t("ui.record.standalone");

	return (
		<div className="mx-auto flex max-w-6xl flex-col gap-5">
			<Head title={t("ui.record.title")} />
			<PageHeader
				title={t("ui.record.title")}
				description={t("ui.record.description")}
				actions={
					setup && (
						<span
							className="inline-flex items-center gap-2 rounded-md border border-border px-3 py-2 text-sm"
							data-record-mode={view.step === "pick" ? "native" : "browser"}
						>
							<Monitor aria-hidden="true" className="size-4" />
							{t(
								view.step === "pick" ? "ui.record.native" : "ui.record.browser",
							)}
						</span>
					)
				}
			/>
			<div className="grid min-w-0 items-start gap-4 lg:grid-cols-[minmax(0,6fr)_minmax(0,5fr)]">
				<section
					aria-label={t("ui.record.source_card")}
					className="grid min-w-0 gap-3 rounded-lg border border-border bg-surface p-4"
				>
					{setup && (
						<>
							<h2 className="text-base font-semibold">
								{t("ui.record.source_card")}
							</h2>
							<p className="text-sm text-text-muted">
								{t(
									view.step === "pick"
										? "ui.record.source_native"
										: "ui.record.source_browser",
								)}
							</p>
							<label className="grid gap-1 text-sm">
								{t("ui.record.destination")}
								<select
									className="rounded-md border border-border bg-background p-2"
									value={destination}
									onChange={(event) => setDestination(event.target.value)}
									data-record-destination=""
								>
									<option value="">{t("ui.record.standalone")}</option>
									{projects.map((project) => (
										<option key={project.id} value={project.id}>
											{project.name}
										</option>
									))}
								</select>
							</label>
						</>
					)}
					{view.step !== "added" ? (
						<RecordPanel
							flow={flow}
							onClose={flow.reset}
							studio
							studioLive={
								live ? <StudioLive flow={flow} client={client} /> : undefined
							}
							setupExtras={(kind) =>
								kind === "browser" && view.step === "browser" ? (
									view.capability.ok && (
										<MediaChecks
											microphone={view.capability.microphone}
											camera={view.capability.camera}
										/>
									)
								) : (
									<p className="text-xs text-text-muted">
										{t("ui.record.native_levels")}
									</p>
								)
							}
							reviewExtra={
								view.step === "review" ? (
									<ReviewFacts
										recording={view.recording}
										destination={destinationName}
									/>
								) : undefined
							}
						/>
					) : (
						take && (
							<PolishTake
								key={take.recording_id}
								client={client}
								take={take}
								style={style}
								setStyle={setStyle}
								onReset={flow.reset}
							/>
						)
					)}
				</section>
				{setup && (
					<div className="grid min-w-0 gap-4">
						<section className="rounded-lg border border-border bg-surface p-4">
							<StyleControls value={style} onChange={setStyle} />
						</section>
						<section className="grid gap-3 rounded-lg border border-border bg-surface p-4">
							<h2 className="text-base font-semibold">
								{t("ui.record.teleprompter")}
							</h2>
							{script !== "" ? (
								<RecordTeleprompter projectId={script} />
							) : (
								<>
									<Button
										type="button"
										variant="outline"
										aria-expanded={teleprompter}
										onClick={() => setTeleprompter(!teleprompter)}
									>
										{t("ui.editor.teleprompter.title")}
									</Button>
									{teleprompter && (
										<label className="grid gap-1 text-sm">
											{t("ui.record.script_project")}
											<select
												className="rounded-md border border-border bg-background p-2"
												defaultValue=""
												onChange={(event) => setScript(event.target.value)}
											>
												<option value="">
													{t("ui.record.select_project")}
												</option>
												{projects.map((project) => (
													<option key={project.id} value={project.id}>
														{project.name}
													</option>
												))}
											</select>
										</label>
									)}
								</>
							)}
						</section>
					</div>
				)}
			</div>
			{prepared.length > 0 && <WhoCanDoWhat />}
			{view.step === "pick" && <SystemFacts sources={view.sources} />}
			{view.step === "browser" && <SystemFacts capability={view.capability} />}
			<section
				aria-labelledby="record-recent"
				className="rounded-lg border border-border bg-surface p-4"
			>
				<h2 id="record-recent" className="mb-2 text-base font-semibold">
					{t("ui.record.recent")}
				</h2>
				{(flow.recent ?? []).length === 0 && (
					<p className="text-sm text-text-muted">{t("ui.record.empty")}</p>
				)}
				<ul className="divide-y divide-border">
					{(flow.recent ?? []).map((recording) => (
						<li
							key={recording.recording_id}
							className="flex flex-wrap items-center gap-3 py-2"
						>
							<Video aria-hidden="true" className="size-4" />
							<div className="min-w-0 flex-1">
								<UntrustedText>
									{recording.source.name ||
										t(`ui.record.source.${recording.source.kind}`)}
								</UntrustedText>
								<p className="text-sm tabular-nums text-text-muted">
									{formatClock(recording.duration_ms)} ·{" "}
									{t(`ui.record.state.${recording.state}`)}
								</p>
							</div>
							{recording.state === "ready" && (
								<Button
									type="button"
									variant="outline"
									size="sm"
									disabled={live || flow.busy}
									onClick={() => void flow.openTake?.(recording.recording_id)}
								>
									{t("ui.record.open_take")}
								</Button>
							)}
							{(recording.state === "ready" ||
								recording.state === "failed") && (
								<Button
									type="button"
									variant="ghost"
									size="sm"
									disabled={live || flow.busy}
									onClick={() => void flow.remove(recording.recording_id)}
								>
									{t("ui.editor.record.delete")}
								</Button>
							)}
						</li>
					))}
				</ul>
			</section>
		</div>
	);
}

// Frame 24d: what the person decides on when the take stops. Every value is the service's.
function ReviewFacts({
	recording,
	destination,
}: {
	recording: Recording;
	destination: string;
}): ReactNode {
	const t = useT();
	const tracks = (recording.tracks ?? []).map((track) =>
		t(`ui.record.track.${track.kind}`),
	);
	return (
		<dl
			className="grid grid-cols-[auto_1fr] gap-x-4 gap-y-1 text-sm"
			data-record-review-facts=""
		>
			<dt className="text-text-muted">{t("ui.record.review_project")}</dt>
			<dd>
				<UntrustedText>{destination}</UntrustedText>
			</dd>
			<dt className="text-text-muted">{t("ui.record.review_duration")}</dt>
			<dd className="tabular-nums">{formatClock(recording.duration_ms)}</dd>
			{tracks.length > 0 && (
				<>
					<dt className="text-text-muted">{t("ui.record.review_tracks")}</dt>
					<dd>{tracks.join(", ")}</dd>
				</>
			)}
			<dt className="text-text-muted">{t("ui.record.review_marks")}</dt>
			<dd className="tabular-nums">{(recording.marks ?? []).length}</dd>
		</dl>
	);
}

// Frame 24e: what an agent may do with a capture, said where its prepared plan is. The rules are the service's
// (ADR-0051); this text only tells the person.
function WhoCanDoWhat(): ReactNode {
	const t = useT();
	return (
		<section
			aria-labelledby="record-who"
			className="grid gap-2 rounded-lg border border-border bg-surface p-4"
			data-record-who=""
		>
			<h2 id="record-who" className="text-base font-semibold">
				{t("ui.record.who_title")}
			</h2>
			<ul className="grid gap-1 text-sm">
				<li>{t("ui.record.who_prepare")}</li>
				<li>{t("ui.record.who_pause")}</li>
				<li className="font-medium">{t("ui.record.who_start")}</li>
			</ul>
		</section>
	);
}
