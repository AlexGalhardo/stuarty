import { Film, Plus } from "lucide-react";
import {
	type ReactNode,
	useEffect,
	useState,
	useSyncExternalStore,
} from "react";
import { flushSync } from "react-dom";
import UntrustedText from "@/components/UntrustedText";
import { Button } from "@/components/ui/button";
import { Skeleton } from "@/components/ui/skeleton";
import { Textarea } from "@/components/ui/textarea";
import {
	canDropPaths,
	canPickFiles,
	getDesktopBridge,
	subscribeDesktopBridge,
} from "@/lib/desktopBridge";
import { useLocale, useT } from "@/lib/i18n";
import { localizeError } from "@/lib/localizeError";
import { AssetDropzone } from "../../assetlibrary/AssetDropzone";
import { useImportFlow } from "../../assetlibrary/ImportFlow";
import { itemsOfFiles, itemsOfPaths } from "../../assetlibrary/importItems";
import { OPEN_IMPORT_EVENT } from "../commands/openImport";
import { useCanEdit } from "../commands/useActions";
import RecordDialog from "../record/RecordDialog";
import { useStore } from "../state/createStore";
import { useDocumentState, useRuntime } from "../state/EditorContext";
import EmptyState from "../ui/EmptyState";
import AssetCard, { type AssetDragStart } from "./AssetCard";
import { parsePastedPaths } from "./importPaths";
import { PanelTitle } from "./PanelFrame";
import TrashGroup from "./TrashGroup";

// The media library of SDD-012 section 13: import by path, cards with their
// state and progress from events, and "Add to timeline". A browser page cannot
// see the path of a dropped file, so a drop only explains that; the desktop
// shell (window.vukemDesktop, feature-detected) adds "Choose files" and drops
// that carry absolute paths, which go to the same importPaths.
export default function Library({
	onAssetDragStart,
}: {
	onAssetDragStart?: AssetDragStart;
}): ReactNode {
	const t = useT();
	const locale = useLocale();
	const canEdit = useCanEdit();
	const runtime = useRuntime();
	// A library still waiting for the project is loading, not empty.
	const loading = useDocumentState((s) => s.status === "loading");
	const entries = useStore(runtime.library, (s) => s.entries);
	const dismissed = useStore(runtime.library, (s) => s.dismissed);
	const importError = useStore(runtime.library, (s) => s.importError);
	const [text, setText] = useState("");
	const [busy, setBusy] = useState(false);
	const [dropped, setDropped] = useState(false);
	const [recordOpen, setRecordOpen] = useState(false);
	// The panel shows only the media; the import controls open from the button of the header (final design 05).
	const [importOpen, setImportOpen] = useState(false);
	useEffect(() => {
		// Rendered at once: openImport focuses the path field on the next frame, and a plain state update from a
		// window event may land after it, while the field is still hidden.
		const open = (): void => flushSync(() => setImportOpen(true));
		window.addEventListener(OPEN_IMPORT_EVENT, open);
		return () => window.removeEventListener(OPEN_IMPORT_EVENT, open);
	}, []);
	const bridge = useSyncExternalStore(
		subscribeDesktopBridge,
		getDesktopBridge,
		() => null,
	);
	const pick = canPickFiles(bridge);
	const drops = canDropPaths(bridge);

	// Every import asks first whether to keep a copy in the asset library, or to use the file only in this project
	// (epic 106); the runtime sends the answer with the files.
	const flow = useImportFlow({
		where: "here",
		run: async (items, save) => {
			setBusy(true);
			try {
				const files: File[] = [];
				const paths: string[] = [];
				for (const item of items) {
					if (item.kind === "file") files.push(item.file);
					else paths.push(item.path);
				}
				if (files.length > 0) await runtime.importFiles(files, save);
				if (paths.length > 0) await runtime.importPaths(paths, save);
				return null;
			} finally {
				setBusy(false);
			}
		},
	});

	function submit(): void {
		const paths = parsePastedPaths(text);
		if (paths.length === 0) return;
		setText("");
		flow.begin(itemsOfPaths(paths));
	}

	const visible = entries.filter(
		(entry) => !entry.trashed && !dismissed.includes(entry.asset_id),
	);
	const trashed = entries.filter((entry) => entry.trashed);

	return (
		<section
			aria-label={t("ui.editor.panels.library")}
			className="flex min-h-0 min-w-0 flex-col gap-2 overflow-auto bg-ed-panel p-3"
			onDragOver={(event) => event.preventDefault()}
			onDrop={(event) => {
				event.preventDefault();
				const files = Array.from(event.dataTransfer?.files ?? []);
				if (canEdit && files.length > 0) flow.begin(itemsOfFiles(files));
				else if (!drops) setDropped(true);
			}}
		>
			<PanelTitle>
				{t("ui.editor.panels.library")}
				<Button
					type="button"
					size="sm"
					variant="ghost"
					className="ms-auto h-7 px-2"
					aria-expanded={importOpen}
					aria-controls="library-import"
					data-import-open=""
					onClick={() => setImportOpen((open) => !open)}
				>
					<Plus aria-hidden="true" />
					{t("ui.editor.library.import_open")}
				</Button>
			</PanelTitle>
			<div
				id="library-import"
				hidden={!importOpen}
				className="flex flex-col gap-2"
			>
				<AssetDropzone
					compact
					disabled={!canEdit || busy}
					accept="video/*,audio/*,image/*,.cube"
					onItems={flow.begin}
				/>
				<details data-testid="library-server-path">
					<summary className="cursor-pointer text-xs text-muted-foreground">
						{t("ui.assets.import.server_path")}
					</summary>
					<div className="mt-2 flex flex-col gap-2">
						<form
							className="flex gap-1"
							onSubmit={(event) => {
								event.preventDefault();
								submit();
							}}
						>
							<Textarea
								value={text}
								rows={1}
								className="min-h-8 resize-y"
								data-import-path=""
								onChange={(event) => setText(event.target.value)}
								onKeyDown={(event) => {
									if (event.key === "Enter" && !event.shiftKey) {
										event.preventDefault();
										submit();
									}
								}}
								placeholder={t("ui.editor.library.path")}
								aria-label={t("ui.editor.library.path")}
								aria-describedby={
									pick || drops ? undefined : "library-path-why"
								}
							/>
							<Button
								type="submit"
								size="sm"
								disabled={!canEdit || text.trim() === ""}
							>
								{t("ui.editor.library.import")}
							</Button>
						</form>
						{!(pick || drops) && (
							<p
								id="library-path-why"
								// Read as the description of the field; the text is not repeated in the tree.
								aria-hidden="true"
								className="text-xs text-muted-foreground"
							>
								{t("ui.editor.library.path_why")}
							</p>
						)}
					</div>
				</details>
				<Button
					type="button"
					size="sm"
					variant="outline"
					disabled={!canEdit}
					data-record-open=""
					onClick={() => setRecordOpen(true)}
				>
					{t("ui.editor.record.open")}
				</Button>
			</div>
			{flow.modal}
			<RecordDialog
				client={runtime.client}
				projectId={runtime.projectId}
				open={recordOpen}
				onOpenChange={setRecordOpen}
			/>
			{dropped && !drops && (
				<p role="status" className="text-xs text-muted-foreground">
					{t("ui.editor.library.drop")}
				</p>
			)}
			{importError !== null &&
				(() => {
					const err = localizeError(t, importError, { locale });
					const lang = err.localized ? undefined : "en";
					return (
						<div role="alert" className="text-xs text-destructive">
							<p className="font-medium">{err.headline}</p>
							<p lang={lang}>
								<UntrustedText>{err.message}</UntrustedText>
							</p>
							{err.hint !== undefined && (
								<p lang={lang} className="text-muted-foreground">
									<UntrustedText>{err.hint}</UntrustedText>
								</p>
							)}
						</div>
					);
				})()}
			{loading ? (
				<div aria-busy="true" className="flex flex-col gap-2">
					<Skeleton className="h-16" />
					<Skeleton className="h-16" />
				</div>
			) : visible.length === 0 ? (
				<EmptyState
					icon={Film}
					title={t("ui.editor.library.empty")}
					hint={t(
						pick || drops
							? "ui.editor.library.empty_hint_desktop"
							: "ui.editor.library.empty_hint",
					)}
				/>
			) : (
				<ul className="grid grid-cols-[repeat(auto-fill,minmax(min(100%,16rem),1fr))] gap-2">
					{visible.map((entry) => (
						<AssetCard
							key={entry.asset_id}
							entry={entry}
							onDragStart={onAssetDragStart}
						/>
					))}
				</ul>
			)}
			<TrashGroup entries={trashed} />
		</section>
	);
}
