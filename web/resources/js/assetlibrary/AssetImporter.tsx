import type { ReactNode } from "react";

import { FailureNote } from "@/components/Failure";
import { useT } from "@/lib/i18n";
import { AssetDropzone } from "./AssetDropzone";
import { sendItems, useImportFlow } from "./ImportFlow";
import { ServerPath } from "./ServerPath";

// What each section of the library accepts in the file dialog; a filter for the person, never a check.
export const SECTION_ACCEPT: Record<"visual" | "video" | "audio", string> = {
	visual: "image/*,.cube",
	video: "video/*",
	audio: "audio/*",
};

// The import of a section of the library: drop or choose files, answer the library copy question, and the files
// are in the library whether or not any project exists (epic 106). Used by Visual, Video and Sound Assets.
export function AssetImporter({
	section,
	onImported,
}: {
	section: "visual" | "video" | "audio";
	onImported(): void;
}): ReactNode {
	const t = useT();
	const flow = useImportFlow({
		where: "library",
		run: (items, save) => sendItems(items, save),
		onDone: onImported,
	});

	return (
		<div className="flex flex-col gap-2" data-testid="asset-importer">
			<AssetDropzone
				accept={SECTION_ACCEPT[section]}
				hint={t(`ui.assets.import.hint.${section}`)}
				disabled={flow.busy}
				onItems={flow.begin}
			/>
			<ServerPath disabled={flow.busy} onItems={flow.begin} />
			<FailureNote failure={flow.failure} />
			{flow.busy && (
				<p role="status" className="text-sm text-text-muted">
					{t("ui.assets.import.sending")}
				</p>
			)}
			{!flow.busy && flow.failure === null && flow.imported !== null && (
				<p
					role="status"
					className="text-sm text-text-muted"
					data-testid="asset-import-done"
				>
					{t("ui.assets.import.done", { count: String(flow.imported) })}
				</p>
			)}
			{flow.modal}
		</div>
	);
}
