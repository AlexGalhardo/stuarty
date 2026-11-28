import { type ReactNode, useCallback, useState } from "react";

import { type Failure, failureOf } from "@/components/Failure";
import { createClient } from "../editor/api/client";
import { HttpTransport } from "../editor/api/http";
import type { AssetImportResult } from "../editor/api/types";
import type { ImportItem } from "./importItems";
import { LibraryCopyModal } from "./LibraryCopyModal";

// The import flow every surface shares (epic 106): the person picks or drops files, the library copy modal asks
// whether to keep a copy in the asset library, and only then the files go to the service. The page decides nothing
// about the files: it hands each File to the upload route, and each path to the import route.

function api() {
	return createClient(new HttpTransport("/api/v1"));
}

// Where the files are used: nowhere yet (the library), or a project (an editor, a project page).
export interface ImportTarget {
	projectId?: string;
	timelineId?: string;
}

// The first refusal in an answer of the service, as a Failure; null when every file went in.
export function firstFailure(result: AssetImportResult): Failure | null {
	for (const entry of result.assets) {
		if (entry.error !== undefined) {
			return {
				code: entry.error.code,
				message: entry.error.message,
				hint: entry.error.hint,
			};
		}
	}
	return null;
}

// Sends the items to the service: a File to POST /assets/upload, the paths of the desktop shell or of a typed
// server path to POST /assets/import. A refusal of one file does not stop the others; the first one is returned.
export async function sendItems(
	items: readonly ImportItem[],
	saveToLibrary: boolean,
	target: ImportTarget = {},
): Promise<Failure | null> {
	const client = api();
	const project = {
		...(target.projectId === undefined ? {} : { project_id: target.projectId }),
		...(target.timelineId === undefined
			? {}
			: { timeline_id: target.timelineId }),
	};
	let first: Failure | null = null;
	const remember = (failure: Failure | null): void => {
		if (first === null) first = failure;
	};
	const paths: string[] = [];
	for (const item of items) {
		if (item.kind === "path") {
			paths.push(item.path);
			continue;
		}
		try {
			remember(
				firstFailure(
					await client.uploadAsset(item.file, {
						save_to_library: saveToLibrary,
						...project,
					}),
				),
			);
		} catch (error) {
			remember(failureOf(error));
		}
	}
	if (paths.length > 0) {
		try {
			remember(
				firstFailure(
					await client.importAssets({
						paths,
						save_to_library: saveToLibrary,
						...project,
					}),
				),
			);
		} catch (error) {
			remember(failureOf(error));
		}
	}
	return first;
}

export interface ImportFlow {
	// Starts an import: the modal asks, then `run` sends.
	begin(items: readonly ImportItem[]): void;
	busy: boolean;
	failure: Failure | null;
	// The last answer, for a status line; null before any import.
	imported: number | null;
	// The modal to render once, anywhere in the surface.
	modal: ReactNode;
}

// `run` sends the items once the person has answered, and returns the first refusal, or null. `where` is "library"
// on the library page and "here" in an editor or a project.
export function useImportFlow({
	where,
	run,
	onDone,
}: {
	where: "library" | "here";
	run(
		items: readonly ImportItem[],
		saveToLibrary: boolean,
	): Promise<Failure | null>;
	onDone?(): void;
}): ImportFlow {
	const [pending, setPending] = useState<readonly ImportItem[] | null>(null);
	const [busy, setBusy] = useState(false);
	const [failure, setFailure] = useState<Failure | null>(null);
	const [imported, setImported] = useState<number | null>(null);

	const begin = useCallback((items: readonly ImportItem[]): void => {
		if (items.length === 0) return;
		setFailure(null);
		setImported(null);
		setPending(items);
	}, []);

	async function choose(saveToLibrary: boolean): Promise<void> {
		if (pending === null) return;
		const items = pending;
		setBusy(true);
		try {
			const refused = await run(items, saveToLibrary);
			setFailure(refused);
			setImported(items.length);
			setPending(null);
			onDone?.();
		} finally {
			setBusy(false);
		}
	}

	return {
		begin,
		busy,
		failure,
		imported,
		modal: (
			<LibraryCopyModal
				open={pending !== null}
				items={pending ?? []}
				where={where}
				busy={busy}
				onChoose={(save) => void choose(save)}
				onCancel={() => setPending(null)}
			/>
		),
	};
}
