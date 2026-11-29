import { type ReactNode, useState } from "react";

import { type Failure, FailureNote, failureOf } from "@/components/Failure";
import { OptionSelect } from "@/components/OptionSelect";
import { Button } from "@/components/ui/button";
import {
	Dialog,
	DialogContent,
	DialogDescription,
	DialogFooter,
	DialogHeader,
	DialogTitle,
} from "@/components/ui/dialog";
import { useT } from "@/lib/i18n";
import { type ProjectChoices, ProjectsNote } from "./Projects";
import { AgentsNotice } from "./ReviewTake";

// Sends the take of a standalone session to a project (SDD-025 section 21.6). It is the same decision as adding it,
// so the person reads the same notice, and what stays behind is said before they confirm.
export function AttachTake({
	projects,
	attach,
	onOpenChange,
}: {
	projects: ProjectChoices;
	attach(projectId: string): Promise<void>;
	onOpenChange(open: boolean): void;
}): ReactNode {
	const t = useT();
	const [target, setTarget] = useState("");
	const [busy, setBusy] = useState(false);
	const [failure, setFailure] = useState<Failure | null>(null);
	return (
		<Dialog open onOpenChange={onOpenChange}>
			<DialogContent data-testid="record-attach-dialog">
				<DialogHeader>
					<DialogTitle>{t("ui.record.attach_title")}</DialogTitle>
					<DialogDescription>{t("ui.record.attach_text")}</DialogDescription>
				</DialogHeader>
				{projects.state !== "ready" ? (
					<ProjectsNote projects={projects} />
				) : projects.options.length === 0 ? (
					<p className="text-sm">{t("ui.record.attach_none")}</p>
				) : (
					<>
						<AgentsNotice />
						<OptionSelect
							label={t("ui.record.attach_project")}
							className="w-full"
							value={target}
							disabled={busy}
							options={[
								{ value: "", label: t("ui.record.select_project") },
								...projects.options,
							]}
							onChange={setTarget}
						/>
					</>
				)}
				<FailureNote failure={failure} />
				<DialogFooter>
					<Button
						type="button"
						variant="outline"
						disabled={busy}
						onClick={() => onOpenChange(false)}
					>
						{t("ui.record.cancel")}
					</Button>
					<Button
						type="button"
						disabled={busy || target === ""}
						data-record-attach=""
						onClick={() => {
							setBusy(true);
							setFailure(null);
							attach(target).catch((error: unknown) => {
								setFailure(failureOf(error));
								setBusy(false);
							});
						}}
					>
						{t("ui.record.attach")}
					</Button>
				</DialogFooter>
			</DialogContent>
		</Dialog>
	);
}
