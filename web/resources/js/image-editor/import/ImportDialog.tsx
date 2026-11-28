import { type FormEvent, type ReactNode, useState } from "react";

import { type Failure, FailureNote } from "@/components/Failure";
import { FieldLabel } from "@/components/FieldHelp";
import { Button } from "@/components/ui/button";
import {
	Dialog,
	DialogContent,
	DialogDescription,
	DialogTitle,
} from "@/components/ui/dialog";
import { Input } from "@/components/ui/input";
import { Label } from "@/components/ui/label";
import { useT } from "@/lib/i18n";
import { AssetDropzone } from "../../assetlibrary/AssetDropzone";
import {
	type ImportItem,
	itemsOfFiles,
	itemsOfPaths,
} from "../../assetlibrary/importItems";
import { LibraryCopyBody } from "../../assetlibrary/LibraryCopyModal";

// What a person gives to bring a file into an image (SDD-021 section 10): a file chosen in the browser, or the path
// of a file on the machine of the server, and for a new image its name and its size. The screen sends it and shows
// the answer; every rule about the file is the server's.
export interface ImportValues {
	file?: File;
	path?: string;
	name?: string;
	preset?: string;
	// The answer of the library copy question: true keeps a copy in the asset library as well (epic 106).
	saveToLibrary?: boolean;
}

const PRESETS = ["video_thumbnail", "square_post", "vertical_cover"] as const;
const FROM_FILE = "file";
const NAME_MAX = 120;

// The dialog of "Import image" (a new document) and of "Put a file in this image" (one more layer).
export default function ImportDialog({
	open,
	onOpenChange,
	mode,
	busy,
	failure,
	onImport,
}: {
	open: boolean;
	onOpenChange(open: boolean): void;
	mode: "new" | "layer";
	busy: boolean;
	failure: Failure | null;
	onImport(values: ImportValues): void;
}): ReactNode {
	const t = useT();
	const [file, setFile] = useState<File | null>(null);
	const [path, setPath] = useState("");
	const [name, setName] = useState("");
	const [size, setSize] = useState<string>(FROM_FILE);
	const [missing, setMissing] = useState(false);
	// The question of the library copy, asked once the person has chosen what to import (epic 106).
	const [asking, setAsking] = useState<ImportItem[] | null>(null);

	function values(): ImportValues {
		return {
			...(file === null ? { path: path.trim() } : { file }),
			...(name.trim() === "" ? {} : { name: name.trim() }),
			...(mode === "new" && size !== FROM_FILE ? { preset: size } : {}),
		};
	}

	function submit(event: FormEvent<HTMLFormElement>): void {
		event.preventDefault();
		if (file === null && path.trim() === "") {
			setMissing(true);
			return;
		}
		setMissing(false);
		setAsking(
			file === null ? itemsOfPaths([path.trim()]) : itemsOfFiles([file]),
		);
	}

	// The answer travels with the import itself (`save_to_library`, SDD-011 section 14.13): the file is sent once,
	// and the service keeps the library copy when the person asked for it.
	function choose(saveToLibrary: boolean): void {
		if (asking === null) return;
		setAsking(null);
		onImport({ ...values(), saveToLibrary });
	}

	return (
		<Dialog open={open} onOpenChange={onOpenChange}>
			<DialogContent data-testid="image-import-dialog">
				<DialogTitle>{t(`ui.image.import.title_${mode}`)}</DialogTitle>
				<DialogDescription>
					{t(`ui.image.import.description_${mode}`)}
				</DialogDescription>
				{asking !== null && (
					<div className="flex flex-col gap-3" data-testid="image-import-copy">
						<p className="text-sm" data-testid="library-copy-prompt">
							{t("ui.assets.copy.prompt")}
						</p>
						<LibraryCopyBody
							items={asking}
							where="here"
							busy={busy}
							onChoose={(save) => void choose(save)}
							onCancel={() => setAsking(null)}
						/>
					</div>
				)}
				<form
					onSubmit={submit}
					className="flex flex-col gap-3"
					hidden={asking !== null}
				>
					<div className="flex flex-col gap-1">
						<span className="text-sm font-medium">
							{t("ui.image.import.file")}
						</span>
						<AssetDropzone
							compact
							multiple={false}
							accept="image/*"
							inputTestId="image-import-file"
							disabled={busy}
							onItems={(items) => {
								const first = items[0];
								if (first === undefined) return;
								if (first.kind === "file") {
									setFile(first.file);
									setPath("");
								} else {
									setFile(null);
									setPath(first.path);
								}
							}}
						/>
						{(file !== null || path !== "") && (
							<p
								className="text-xs text-muted-foreground"
								data-testid="image-import-chosen"
							>
								{file?.name ?? path}
							</p>
						)}
						<p className="text-xs text-muted-foreground">
							{t("ui.image.import.file_help")}
						</p>
					</div>
					<details data-testid="image-import-server-path">
						<summary className="cursor-pointer text-sm text-muted-foreground">
							{t("ui.assets.import.server_path")}
						</summary>
						<div className="mt-2 flex flex-col gap-1">
							<FieldLabel
								htmlFor="image-import-path"
								label={t("ui.image.import.path")}
								help={t("ui.help.g5.img_import_path_help")}
							/>
							<Input
								id="image-import-path"
								value={path}
								onChange={(event) => {
									setPath(event.target.value);
									if (event.target.value !== "") setFile(null);
								}}
								placeholder={t("ui.image.import.path_placeholder")}
								data-testid="image-import-path"
							/>
						</div>
					</details>
					<div className="flex flex-col gap-1">
						<FieldLabel
							htmlFor="image-import-name"
							label={t("ui.image.import.name")}
							help={t("ui.help.g5.img_import_name_help")}
						/>
						<Input
							id="image-import-name"
							value={name}
							maxLength={NAME_MAX}
							onChange={(event) => setName(event.target.value)}
							placeholder={t("ui.image.import.name_placeholder")}
						/>
					</div>
					{mode === "new" && (
						<div className="flex flex-col gap-1">
							<Label htmlFor="image-import-size">
								{t("ui.image.import.size")}
							</Label>
							<select
								id="image-import-size"
								value={size}
								onChange={(event) => setSize(event.target.value)}
								className="h-8 rounded-lg border border-input bg-background px-2 text-sm"
							>
								<option value={FROM_FILE}>
									{t("ui.image.import.size_file")}
								</option>
								{PRESETS.map((p) => (
									<option key={p} value={p}>
										{t(`ui.image.preset.${p}`)}
									</option>
								))}
							</select>
						</div>
					)}
					{missing && (
						<p role="alert" className="text-sm text-destructive">
							{t("ui.image.import.need_source")}
						</p>
					)}
					<FailureNote failure={failure} />
					<div className="flex justify-end gap-2">
						<Button
							type="button"
							variant="outline"
							onClick={() => onOpenChange(false)}
						>
							{t("ui.image.import.cancel")}
						</Button>
						<Button
							type="submit"
							disabled={busy}
							data-testid="image-import-submit"
						>
							{busy
								? t("ui.image.import.working")
								: t("ui.image.import.submit")}
						</Button>
					</div>
				</form>
			</DialogContent>
		</Dialog>
	);
}
