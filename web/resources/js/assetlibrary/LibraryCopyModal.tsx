import type { ReactNode } from "react";

import UntrustedText from "@/components/UntrustedText";
import { Button } from "@/components/ui/button";
import {
	Dialog,
	DialogContent,
	DialogDescription,
	DialogHeader,
	DialogTitle,
} from "@/components/ui/dialog";
import { useLocale, useT } from "@/lib/i18n";
import { type ImportItem, itemName, itemSize, itemType } from "./importItems";

// The files that will be imported and the answers; drawn inside the dialog, and on its own in the tests.
export function LibraryCopyBody({
	items,
	where,
	busy = false,
	onChoose,
	onCancel,
}: {
	items: readonly ImportItem[];
	where: "library" | "here";
	busy?: boolean;
	onChoose(saveToLibrary: boolean): void;
	onCancel(): void;
}): ReactNode {
	const t = useT();
	const locale = useLocale();
	const bytes = new Intl.NumberFormat(locale);

	return (
		<>
			<ul
				className="flex max-h-48 flex-col gap-2 overflow-y-auto text-sm"
				aria-label={t("ui.assets.copy.files")}
			>
				{items.map((item, index) => {
					const size = itemSize(item);
					const type = itemType(item);
					return (
						<li
							// A list that is never reordered while the dialog is open.
							// biome-ignore lint/suspicious/noArrayIndexKey: two files may share a name
							key={index}
							className="flex min-w-0 flex-wrap items-baseline gap-x-2"
						>
							<UntrustedText className="min-w-0 truncate font-medium">
								{itemName(item)}
							</UntrustedText>
							<span className="text-text-muted">
								{[type, size === null ? "" : `${bytes.format(size)} B`]
									.filter((part) => part !== "")
									.join(" · ")}
							</span>
						</li>
					);
				})}
			</ul>
			<DialogFooterButtons
				where={where}
				busy={busy}
				onChoose={onChoose}
				onCancel={onCancel}
			/>
		</>
	);
}

function DialogFooterButtons({
	where,
	busy,
	onChoose,
	onCancel,
}: {
	where: "library" | "here";
	busy: boolean;
	onChoose(saveToLibrary: boolean): void;
	onCancel(): void;
}): ReactNode {
	const t = useT();

	return (
		<div className="flex flex-col-reverse gap-2 sm:flex-row sm:justify-end">
			<Button
				type="button"
				variant="outline"
				disabled={busy}
				onClick={onCancel}
			>
				{t("ui.assets.copy.cancel")}
			</Button>
			{where === "here" && (
				<Button
					type="button"
					variant="outline"
					disabled={busy}
					data-testid="library-copy-only-here"
					onClick={() => onChoose(false)}
				>
					{t("ui.assets.copy.only_here")}
				</Button>
			)}
			<Button
				type="button"
				disabled={busy}
				data-testid="library-copy-keep"
				onClick={() => onChoose(true)}
			>
				{t("ui.assets.copy.keep")}
			</Button>
		</div>
	);
}

// The question every import asks before it completes (epic 106, author decision D-160): keep a copy of the file in
// the asset library of Stuarty, or use it only where it is being imported. In the library itself there is nothing
// else to choose, so the only answers are to keep it or to cancel. The rule (a kept file is a row of the library)
// is the service's; this dialog sends the answer.
export function LibraryCopyModal({
	open,
	items,
	where,
	busy = false,
	onChoose,
	onCancel,
}: {
	open: boolean;
	items: readonly ImportItem[];
	// "library": the page of the library, "here": an editor or a project, which may use the file only there.
	where: "library" | "here";
	busy?: boolean;
	onChoose(saveToLibrary: boolean): void;
	onCancel(): void;
}): ReactNode {
	const t = useT();

	return (
		<Dialog open={open} onOpenChange={(next) => !next && !busy && onCancel()}>
			<DialogContent data-testid="library-copy-modal">
				<DialogHeader>
					<DialogTitle>{t("ui.assets.copy.title")}</DialogTitle>
					<DialogDescription data-testid="library-copy-prompt">
						{t("ui.assets.copy.prompt")}
					</DialogDescription>
				</DialogHeader>
				<LibraryCopyBody
					items={items}
					where={where}
					busy={busy}
					onChoose={onChoose}
					onCancel={onCancel}
				/>
			</DialogContent>
		</Dialog>
	);
}
