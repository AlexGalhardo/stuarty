import { type FormEvent, type ReactNode, useState } from "react";

import { type Failure, FailureNote, failureOf } from "@/components/Failure";
import { FieldLabel } from "@/components/FieldHelp";
import { Button } from "@/components/ui/button";
import {
	Dialog,
	DialogContent,
	DialogDescription,
	DialogFooter,
	DialogHeader,
	DialogTitle,
} from "@/components/ui/dialog";
import { Input } from "@/components/ui/input";
import { Label } from "@/components/ui/label";
import { cn } from "@/lib/cn";
import { useT } from "@/lib/i18n";
import { AssetDropzone } from "../../assetlibrary/AssetDropzone";
import { sendItems } from "../../assetlibrary/ImportFlow";
import type { ImportItem } from "../../assetlibrary/importItems";
import { LibraryCopyBody } from "../../assetlibrary/LibraryCopyModal";
import { createClient } from "../../editor/api/client";
import { HttpTransport } from "../../editor/api/http";
import { SELECT_CLASS } from "../Settings/SettingsSection";
import { SIZE_PRESETS } from "./kinds";

const TITLE_MAX = 120;

// "Add media" of a project that began as something else, a text for example: it adds the video, with its format,
// as the first timeline of the project. The service then adds the steps of a video to the workflow and keeps the
// finished ones as they are; the page only asks it to read again (onAdded).
export default function AddMedia({
	projectId,
	projectName,
	label,
	onAdded,
}: {
	projectId: string;
	projectName: string;
	label?: string;
	onAdded(): void;
}): ReactNode {
	const t = useT();
	const [open, setOpen] = useState(false);
	const [title, setTitle] = useState("");
	const [format, setFormat] = useState<string>(SIZE_PRESETS[0]);
	const [busy, setBusy] = useState(false);
	const [failure, setFailure] = useState<Failure | null>(null);
	// A file to start the video with, and the question about keeping a copy of it in the library (epic 106).
	const [items, setItems] = useState<ImportItem[]>([]);
	const [asking, setAsking] = useState(false);

	const create = async (saveToLibrary: boolean | null): Promise<void> => {
		setBusy(true);
		setFailure(null);
		setAsking(false);
		try {
			const added = await createClient(
				new HttpTransport("/api/v1"),
			).addProjectItem(projectId, {
				kind: "timeline",
				title:
					title.trim() === "" ? projectName.slice(0, TITLE_MAX) : title.trim(),
				preset: format,
			});
			if (saveToLibrary !== null && items.length > 0) {
				const refused = await sendItems(items, saveToLibrary, {
					projectId: added.item.timeline_id ?? projectId,
				});
				if (refused !== null) {
					setFailure(refused);
					onAdded();
					return;
				}
			}
			setOpen(false);
			setTitle("");
			setItems([]);
			onAdded();
		} catch (error) {
			setFailure(failureOf(error));
		} finally {
			setBusy(false);
		}
	};

	const submit = async (event: FormEvent<HTMLFormElement>): Promise<void> => {
		event.preventDefault();
		if (items.length > 0) {
			setAsking(true);
			return;
		}
		await create(null);
	};

	return (
		<>
			<Button type="button" variant="outline" onClick={() => setOpen(true)}>
				{label ?? t("ui.projects.add_media.open")}
			</Button>
			<Dialog
				open={open}
				onOpenChange={(next) => {
					setOpen(next);
					setFailure(null);
					setAsking(false);
				}}
			>
				<DialogContent>
					<DialogHeader>
						<DialogTitle>{t("ui.projects.add_media.title")}</DialogTitle>
						<DialogDescription>
							{t("ui.projects.add_media.description")}
						</DialogDescription>
					</DialogHeader>
					{asking && (
						<div className="flex flex-col gap-3" data-testid="add-media-copy">
							<p className="text-sm" data-testid="library-copy-prompt">
								{t("ui.assets.copy.prompt")}
							</p>
							<LibraryCopyBody
								items={items}
								where="here"
								busy={busy}
								onChoose={(save) => void create(save)}
								onCancel={() => setAsking(false)}
							/>
						</div>
					)}
					<form
						className="flex flex-col gap-3"
						hidden={asking}
						onSubmit={(event) => void submit(event)}
					>
						<div className="flex flex-col gap-1">
							<FieldLabel
								htmlFor="add-media-title"
								label={t("ui.projects.add_media.name")}
								help={t("ui.help.g2.add_media_title_help")}
							/>
							<Input
								id="add-media-title"
								value={title}
								maxLength={TITLE_MAX}
								placeholder={projectName}
								autoComplete="off"
								onChange={(event) => setTitle(event.target.value)}
							/>
						</div>
						<div className="flex flex-col gap-1">
							<Label htmlFor="add-media-format">
								{t("ui.projects.new_project.format")}
							</Label>
							<select
								id="add-media-format"
								value={format}
								onChange={(event) => setFormat(event.target.value)}
								className={cn(SELECT_CLASS, "w-fit")}
							>
								{SIZE_PRESETS.map((p) => (
									<option key={p} value={p}>
										{p}
									</option>
								))}
							</select>
						</div>
						<div className="flex flex-col gap-1">
							<span className="text-sm font-medium">
								{t("ui.projects.add_media.file")}
							</span>
							<AssetDropzone
								compact
								multiple={false}
								disabled={busy}
								accept="video/*,audio/*,image/*"
								onItems={(next) => setItems(next.slice(0, 1))}
							/>
							{items.length > 0 && (
								<p className="text-xs text-muted-foreground">
									{items[0]?.kind === "file"
										? items[0].file.name
										: (items[0]?.path ?? "")}
								</p>
							)}
						</div>
						<FailureNote failure={failure} />
						<DialogFooter>
							<Button
								type="button"
								variant="outline"
								onClick={() => setOpen(false)}
							>
								{t("ui.projects.card.cancel")}
							</Button>
							<Button type="submit" disabled={busy}>
								{t("ui.projects.add_media.submit")}
							</Button>
						</DialogFooter>
					</form>
				</DialogContent>
			</Dialog>
		</>
	);
}
