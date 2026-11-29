import type { ReactNode } from "react";

import { DataList, DataRow } from "@/components/DataRow";
import { Notice } from "@/components/Notice";
import UntrustedText from "@/components/UntrustedText";
import { Button } from "@/components/ui/button";
import { useT } from "@/lib/i18n";
import type { Recording, RecordingSourcesResult } from "../../editor/api/types";
import { namedProject } from "../../editor/record/recordingProject";

const CARD = "grid gap-3 rounded-lg border border-border bg-surface p-4";

// Frame 24e: what an agent or a person left ready. The names are the ones the desktop helper gives the sources and
// the devices now, never a name the plan wrote. Nothing is captured until the person presses Start, and Adjust only
// copies the plan to the setup below.
export function PreparedPlans({
	prepared,
	sources,
	busy,
	onStart,
	onAdjust,
	onDelete,
	onScript,
}: {
	prepared: readonly Recording[];
	sources: RecordingSourcesResult;
	busy: boolean;
	onStart(id: string): void;
	onAdjust(recording: Recording): void;
	onDelete(id: string): void;
	onScript(projectId: string): void;
}): ReactNode {
	const t = useT();
	const onOff = (on: boolean | undefined): string =>
		t(on === true ? "ui.record.on" : "ui.record.off");
	return (
		<div className="grid gap-4" data-record-prepared="">
			<Notice tone="info" title={t("ui.record.prepared_title")}>
				{t("ui.record.prepared_note")}
			</Notice>
			<div className="grid items-start gap-4 lg:grid-cols-[minmax(0,3fr)_minmax(0,2fr)]">
				<div className="grid gap-4">
					{prepared.map((recording) => {
						const { plan } = recording;
						if (plan === undefined) return null;
						const target = namedProject(t, recording);
						const list =
							recording.source.kind === "window"
								? sources.windows
								: sources.displays;
						const source = list.find((s) => s.id === plan.source_id);
						const microphone = sources.microphones.find((m) =>
							plan.microphone === "default"
								? m.default
								: m.id === plan.microphone,
						);
						const camera = sources.cameras.find((c) => c.id === plan.camera);
						return (
							<section
								key={recording.recording_id}
								className={CARD}
								data-record-prepared-item={recording.recording_id}
							>
								<h2 className="text-base font-semibold">
									{t("ui.record.prepared_what")}
								</h2>
								<p className="text-sm text-text-muted">
									{t("ui.editor.record.prepared_by", {
										actor: recording.actor,
									})}
								</p>
								<DataList>
									<DataRow label={t("ui.record.review_project")}>
										<UntrustedText>{target.label}</UntrustedText>
									</DataRow>
									<DataRow label={t("ui.record.prepared_source")}>
										{source === undefined ? (
											t(`ui.record.source.${recording.source.kind}`)
										) : (
											<>
												<UntrustedText>{source.name}</UntrustedText>
												{`, ${source.width} × ${source.height}`}
											</>
										)}
									</DataRow>
									<DataRow label={t("ui.record.track.microphone")}>
										{microphone === undefined ? (
											onOff(Boolean(plan.microphone))
										) : (
											<UntrustedText>{microphone.name}</UntrustedText>
										)}
									</DataRow>
									<DataRow label={t("ui.record.track.system")}>
										{onOff(plan.system_audio)}
									</DataRow>
									<DataRow label={t("ui.record.track.camera")}>
										{camera === undefined ? (
											onOff(Boolean(plan.camera))
										) : (
											<UntrustedText>{camera.name}</UntrustedText>
										)}
									</DataRow>
									<DataRow label={t("ui.record.facts.clicks")}>
										{onOff(plan.events)}
									</DataRow>
									{plan.script_id !== undefined && (
										<DataRow label={t("ui.record.teleprompter")}>
											<Button
												type="button"
												size="sm"
												variant="outline"
												onClick={() => onScript(recording.project_id)}
											>
												{t("ui.record.prepared_script")}
											</Button>
										</DataRow>
									)}
									{plan.notes !== undefined && plan.notes !== "" && (
										<DataRow label={t("ui.record.prepared_notes")}>
											<span
												className="whitespace-pre-line"
												data-record-prepared-notes=""
											>
												<UntrustedText>{plan.notes}</UntrustedText>
											</span>
										</DataRow>
									)}
								</DataList>
								<div className="flex flex-wrap gap-2">
									<Button
										type="button"
										disabled={busy || !target.known}
										data-record-prepared-start={recording.recording_id}
										onClick={() => onStart(recording.recording_id)}
									>
										{t("ui.record.prepared_start")}
									</Button>
									<Button
										type="button"
										variant="outline"
										disabled={busy}
										data-record-prepared-adjust={recording.recording_id}
										onClick={() => onAdjust(recording)}
									>
										{t("ui.record.prepared_adjust")}
									</Button>
									<Button
										type="button"
										variant="ghost"
										disabled={busy}
										data-record-prepared-delete={recording.recording_id}
										onClick={() => onDelete(recording.recording_id)}
									>
										{t("ui.editor.record.delete")}
									</Button>
								</div>
							</section>
						);
					})}
				</div>
				{/* What an agent may do with a capture. The rules are the service's (ADR-0051); this text only tells them. */}
				<section
					aria-labelledby="record-who"
					className={CARD}
					data-record-who=""
				>
					<h2 id="record-who" className="text-base font-semibold">
						{t("ui.record.who_title")}
					</h2>
					<ul className="grid gap-2 text-sm">
						<li>{t("ui.record.who_prepare")}</li>
						<li>{t("ui.record.who_pause")}</li>
						<li className="font-medium text-danger-text">
							{t("ui.record.who_start")}
						</li>
					</ul>
				</section>
			</div>
		</div>
	);
}
