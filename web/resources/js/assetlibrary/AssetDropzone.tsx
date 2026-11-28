import { Upload } from "lucide-react";
import {
	type DragEvent,
	type ReactNode,
	useEffect,
	useId,
	useRef,
	useState,
	useSyncExternalStore,
} from "react";

import { Button } from "@/components/ui/button";
import { cn } from "@/lib/cn";
import {
	canDropPaths,
	canPickFiles,
	cleanPaths,
	getDesktopBridge,
	subscribeDesktopBridge,
} from "@/lib/desktopBridge";
import { useT } from "@/lib/i18n";
import { type ImportItem, itemsOfFiles, itemsOfPaths } from "./importItems";

// The place to drop files, or to choose them from the computer, on every surface that imports (epic 106). In a
// browser the files are File objects; in the desktop shell the native dialog and the native drop give absolute
// paths. Either way the answer is a list of items for the import flow: this component sends nothing.
export function AssetDropzone({
	accept,
	hint,
	disabled = false,
	compact = false,
	multiple = true,
	inputTestId = "asset-file-input",
	onItems,
}: {
	// The `accept` of the file input: a filter for the dialog, never a check (the service probes the bytes).
	accept?: string;
	hint?: string;
	disabled?: boolean;
	compact?: boolean;
	// False takes the first file only (the dialog of one image).
	multiple?: boolean;
	inputTestId?: string;
	onItems(items: ImportItem[]): void;
}): ReactNode {
	const t = useT();
	const id = useId();
	const input = useRef<HTMLInputElement>(null);
	const [over, setOver] = useState(false);
	const bridge = useSyncExternalStore(
		subscribeDesktopBridge,
		getDesktopBridge,
		() => null,
	);
	const picks = canPickFiles(bridge);
	const drops = canDropPaths(bridge);

	useEffect(() => {
		if (disabled || bridge?.onDropPaths === undefined) return;
		return bridge.onDropPaths((paths) => {
			const clean = cleanPaths(paths);
			if (clean.length > 0) onItems(itemsOfPaths(clean));
		});
	}, [bridge, disabled, onItems]);

	async function choose(): Promise<void> {
		if (picks && bridge?.pickFiles !== undefined) {
			try {
				const picked = cleanPaths(await bridge.pickFiles());
				if (picked.length > 0) onItems(itemsOfPaths(picked));
			} catch {
				// The dialog failed or the shell went away: nothing was picked.
			}
			return;
		}
		input.current?.click();
	}

	function drop(event: DragEvent<HTMLFieldSetElement>): void {
		event.preventDefault();
		setOver(false);
		if (disabled) return;
		const files = Array.from(event.dataTransfer?.files ?? []);
		if (files.length > 0) onItems(itemsOfFiles(files));
	}

	return (
		<fieldset
			aria-label={t("ui.assets.import.choose")}
			data-testid="asset-dropzone"
			data-over={over ? "true" : "false"}
			className={cn(
				"flex flex-col items-center justify-center gap-2 rounded-lg border-2 border-dashed border-border-strong bg-surface text-center text-sm text-text",
				compact ? "p-3" : "p-6",
				over && "border-primary bg-surface-hover",
				disabled && "opacity-60",
			)}
			onDragOver={(event) => {
				event.preventDefault();
				if (!disabled) setOver(true);
			}}
			onDragLeave={() => setOver(false)}
			onDrop={drop}
		>
			<Upload aria-hidden="true" className="size-5 text-text-muted" />
			<p id={`${id}-text`}>
				{over ? t("ui.assets.import.dragging") : t("ui.assets.import.drop")}
			</p>
			<input
				ref={input}
				type="file"
				multiple={multiple}
				hidden
				accept={accept}
				data-testid={inputTestId}
				aria-label={t("ui.assets.import.choose")}
				onChange={(event) => {
					const files = Array.from(event.target.files ?? []);
					// The same file can be chosen again.
					event.target.value = "";
					if (files.length > 0) onItems(itemsOfFiles(files));
				}}
			/>
			<Button
				type="button"
				variant="outline"
				disabled={disabled}
				aria-describedby={`${id}-text`}
				data-testid="asset-choose"
				data-import-choose=""
				onClick={() => void choose()}
			>
				{t("ui.assets.import.choose")}
			</Button>
			{hint !== undefined && <p className="text-text-muted">{hint}</p>}
			{drops && (
				<p className="text-xs text-text-muted">
					{t("ui.assets.import.desktop_drop")}
				</p>
			)}
		</fieldset>
	);
}
