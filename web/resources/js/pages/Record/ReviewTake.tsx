import { type ReactNode, useState } from "react";

import { DataList, DataRow } from "@/components/DataRow";
import { OptionSelect } from "@/components/OptionSelect";
import UntrustedText from "@/components/UntrustedText";
import { Button } from "@/components/ui/button";
import { useT } from "@/lib/i18n";
import type { Recording } from "../../editor/api/types";
import { formatClock } from "../../editor/record/recordFlow";
import { namedProject } from "../../editor/record/recordingProject";
import { type ProjectChoices, ProjectsNote } from "./Projects";

// The notice a person reads before a take enters a project: agents with access to it can read it (ADR-0051 item 7).
export function AgentsNotice(): ReactNode {
	const t = useT();
	return (
		<div
			role="note"
			className="rounded-md border border-warning-text bg-warning-soft p-3 text-sm text-text"
			data-record-notice=""
		>
			<p className="font-semibold">{t("ui.editor.record.review_notice")}</p>
			<p>{t("ui.record.review_includes")}</p>
		</div>
	);
}

// Frame 24d: what the person decides on when the take stops. Every value is the service's, and nothing enters a
// project until the person confirms. The take of a standalone session can go to a project instead. The confirm sends
// the project on the screen, and it is off while the page cannot name it (SDD-025 section 21.7).
export function ReviewTake({
	recording,
	projects,
	busy,
	onConfirm,
	onCheckAgain,
	onDismiss,
	onDelete,
}: {
	recording: Recording;
	projects: ProjectChoices;
	busy: boolean;
	onConfirm(projectId: string): void;
	// asks the service for the take again
	onCheckAgain(): void;
	onDismiss(): void;
	onDelete(): void;
}): ReactNode {
	const t = useT();
	// another project the person picked; "" is the one the take is in
	const [picked, setPicked] = useState("");
	const own = namedProject(t, recording);
	// a pick counts only while it is on the screen
	const choosing = own.standalone && projects.options.length > 0;
	const target =
		choosing && projects.options.some((option) => option.value === picked)
			? picked
			: "";
	const tracks = (recording.tracks ?? []).map((track) =>
		t(`ui.record.track.${track.kind}`),
	);
	return (
		<section
			aria-labelledby="record-review"
			className="mx-auto grid w-full max-w-2xl gap-4 rounded-lg border border-border bg-surface p-6"
		>
			<div>
				<h2 id="record-review" className="text-xl font-semibold">
					{t("ui.record.review_title")}
				</h2>
				<p className="mt-1 text-text-muted">{t("ui.record.review_text")}</p>
			</div>
			<AgentsNotice />
			<div data-record-review-facts="">
				<DataList>
					<DataRow label={t("ui.record.review_duration")}>
						<span className="tabular-nums">
							{formatClock(recording.duration_ms)}
						</span>
					</DataRow>
					{tracks.length > 0 && (
						<DataRow label={t("ui.record.review_tracks")}>
							{tracks.join(", ")}
						</DataRow>
					)}
					<DataRow label={t("ui.record.review_marks")}>
						<span className="tabular-nums">
							{(recording.marks ?? []).length}
						</span>
					</DataRow>
					<DataRow label={t("ui.record.review_project")}>
						{choosing ? (
							<div data-record-review-project="">
								<OptionSelect
									label={t("ui.record.review_project")}
									value={target}
									disabled={busy}
									options={[
										{ value: "", label: own.label },
										...projects.options,
									]}
									onChange={setPicked}
								/>
							</div>
						) : (
							<UntrustedText>{own.label}</UntrustedText>
						)}
					</DataRow>
				</DataList>
			</div>
			{own.standalone && <ProjectsNote projects={projects} />}
			{!own.known && (
				<div className="grid justify-items-start gap-2">
					<p role="alert" className="text-sm">
						{t("ui.record.unknown_project_note")}
					</p>
					<Button
						type="button"
						size="sm"
						variant="outline"
						disabled={busy}
						data-record-check-again=""
						onClick={onCheckAgain}
					>
						{t("ui.record.check_again")}
					</Button>
				</div>
			)}
			{recording.dropped > 0 && (
				<p className="text-sm text-text-muted">
					{t("ui.editor.record.review_dropped", { count: recording.dropped })}
				</p>
			)}
			<p className="text-sm text-text-muted">{t("ui.record.review_local")}</p>
			<div className="flex flex-wrap justify-end gap-2">
				<Button
					type="button"
					variant="ghost"
					disabled={busy}
					data-record-delete=""
					onClick={onDelete}
				>
					{t("ui.editor.record.delete")}
				</Button>
				<Button
					type="button"
					variant="outline"
					disabled={busy}
					data-record-not-now=""
					onClick={onDismiss}
				>
					{t("ui.editor.record.not_now")}
				</Button>
				<Button
					type="button"
					disabled={busy || !own.known}
					data-record-add=""
					onClick={() =>
						onConfirm(target === "" ? recording.project_id : target)
					}
				>
					{t(
						own.standalone && target === ""
							? "ui.record.review_keep"
							: "ui.record.review_confirm",
					)}
				</Button>
			</div>
		</section>
	);
}
