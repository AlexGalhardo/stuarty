import { FileImage, Film, Palette } from "lucide-react";
import type { ComponentType, ReactNode } from "react";

import RenameMenu from "@/components/RenameMenu";
import UntrustedText from "@/components/UntrustedText";
import { ContextMenuItem } from "@/components/ui/context-menu";
import { cn } from "@/lib/cn";
import { formatDate } from "@/lib/format";
import { useLocale, useT } from "@/lib/i18n";
import { createClient } from "../editor/api/client";
import { HttpTransport } from "../editor/api/http";
import type { LibraryAsset } from "../editor/api/types";
import { libraryThumbnailUrl, thumbnailUrl } from "../editor/api/urls";
import { formatSeconds } from "../editor/ui/timeFormat";
import { AssetSize } from "./AssetSize";
import { OriginBadge, ReusableBadge, TagChip } from "./badges";
import { type Reveal, RevealMenuItem } from "./reveal";

const POSTER_WIDTH = 320;

const KIND_ICON: Record<string, ComponentType<{ className?: string }>> = {
	image: FileImage,
	video: Film,
	lut: Palette,
};

function hasPicture(asset: LibraryAsset): boolean {
	return asset.kind === "image" || asset.kind === "video";
}

// The picture of a card: from the timeline that holds the file, or, for a file no project holds, from the library
// by its hash (SDD-011 section 14.13).
function pictureUrl(asset: LibraryAsset): string {
	return asset.poster === undefined
		? libraryThumbnailUrl(asset.hash, POSTER_WIDTH)
		: thumbnailUrl(
				asset.poster.timeline_id,
				asset.poster.asset_id,
				POSTER_WIDTH,
			);
}

// Destination route when double-clicking or choosing "Open in editor" on an asset card.
export function assetEditorTarget(asset: LibraryAsset): string | null {
	const hash = encodeURIComponent(asset.hash);
	if (asset.kind === "video") {
		if (asset.poster?.timeline_id) {
			return `/editor/${encodeURIComponent(asset.poster.timeline_id)}?asset=${hash}`;
		}
		return `/edit-video?asset=${hash}`;
	}
	if (asset.kind === "image") {
		return `/edit-image?asset=${hash}`;
	}
	return null;
}

// One file of the video and visual libraries: its picture, the name, where it came from, whether it is
// reusable, its size and its tags. Everything is what the service listed; the card decides nothing. Its
// poster stays a plain button so the file opens with Enter, and the menu is the rename menu of epic 60 with
// the folder action of epic 94. Two files may share a name: the size and the day it was added tell them apart.
export function MediaCard({
	asset,
	selected,
	onOpen,
	onOpenEditor,
	onRenamed,
	reveal,
	onReveal,
}: {
	asset: LibraryAsset;
	selected: boolean;
	onOpen(): void;
	// Double-click or context-menu action to open the asset directly in its editor (epic 104).
	onOpenEditor?(asset: LibraryAsset): void;
	// The file was renamed: the page reads the list again, which the service orders by name.
	onRenamed?(): void;
	// What the person may do with the folder of the file, and the call that does it (epic 94).
	reveal?: Pick<Reveal, "kind" | "disabled">;
	onReveal?(hash: string): void;
}): ReactNode {
	const t = useT();
	const locale = useLocale();
	const Fallback = KIND_ICON[asset.kind] ?? FileImage;
	const editorLabel =
		asset.kind === "video"
			? t("ui.assets.open_video_editor")
			: asset.kind === "image"
				? t("ui.assets.open_image_editor")
				: null;
	return (
		<RenameMenu
			name={asset.name}
			rename={async (name) => {
				await createClient(new HttpTransport("/api/v1")).renameAsset(
					asset.hash,
					name,
				);
				onRenamed?.();
			}}
			returnFocus={() =>
				document.querySelector<HTMLElement>(
					`button[data-asset-hash="${CSS.escape(asset.hash)}"]`,
				)
			}
			extra={
				<>
					{onOpenEditor !== undefined && editorLabel !== null && (
						<ContextMenuItem onSelect={() => onOpenEditor(asset)}>
							{editorLabel}
						</ContextMenuItem>
					)}
					{reveal !== undefined && (
						<RevealMenuItem
							reveal={reveal}
							onSelect={() => onReveal?.(asset.hash)}
						/>
					)}
				</>
			}
		>
			<li>
				<button
					type="button"
					onClick={onOpen}
					onDoubleClick={
						onOpenEditor !== undefined && editorLabel !== null
							? () => onOpenEditor(asset)
							: undefined
					}
					aria-pressed={selected}
					data-asset-hash={asset.hash}
					className={cn(
						"flex w-full flex-col gap-2 rounded-lg border border-border bg-surface p-2 text-left text-text transition-colors hover:bg-surface-hover focus-visible:outline-2 focus-visible:outline-offset-2 focus-visible:outline-focus",
						"aria-pressed:border-accent aria-pressed:bg-accent-soft",
					)}
				>
					<span className="relative flex aspect-video items-center justify-center overflow-hidden rounded-md bg-surface-hover text-sm text-text-muted">
						{hasPicture(asset) ? (
							<img
								src={pictureUrl(asset)}
								alt=""
								loading="lazy"
								className="size-full object-cover"
							/>
						) : (
							<span className="flex flex-col items-center gap-1">
								<Fallback aria-hidden="true" className="size-6" />
								{t(`ui.assets.kind.${asset.kind}`)}
							</span>
						)}
						{asset.duration_ms !== undefined && (
							<span
								data-testid="media-duration"
								className="absolute bottom-1 left-1 rounded border border-border bg-surface px-1.5 py-0.5 font-mono text-sm text-text tabular-nums"
							>
								{formatSeconds(asset.duration_ms / 1000, "timecode")}
							</span>
						)}
					</span>
					<span className="truncate text-sm font-medium">
						<UntrustedText className="block truncate">
							{asset.name}
						</UntrustedText>
					</span>
					<span className="flex flex-wrap items-center justify-between gap-x-2 gap-y-1 text-sm text-text-muted">
						<span className="flex flex-wrap items-center gap-1">
							<OriginBadge kind={asset.origin?.kind} />
							{asset.reusable === true && <ReusableBadge />}
						</span>
						<AssetSize asset={asset} />
					</span>
					{asset.created_at !== undefined && (
						<span
							data-testid="asset-added"
							className="text-sm text-text-subtle"
						>
							{t("ui.assets.added", {
								date: formatDate(asset.created_at, locale),
							})}
						</span>
					)}
					{(asset.tags ?? []).length > 0 && (
						<span className="flex flex-wrap gap-1">
							{(asset.tags ?? []).map((tag) => (
								<TagChip key={tag} tag={tag} />
							))}
						</span>
					)}
				</button>
			</li>
		</RenameMenu>
	);
}
