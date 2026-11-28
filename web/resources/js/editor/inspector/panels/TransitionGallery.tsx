import {
	ArrowDown,
	ArrowLeft,
	ArrowRight,
	ArrowUp,
	Blend,
	Droplet,
	Focus,
	type LucideIcon,
	Maximize2,
	Minimize2,
	MoveHorizontal,
	RotateCw,
	SquareSplitHorizontal,
	SunMedium,
	TvMinimal,
	Wind,
	Zap,
	ZoomIn,
	ZoomOut,
} from "lucide-react";
import { type ReactNode, useId, useState } from "react";

import { cn } from "@/lib/cn";
import { useT } from "@/lib/i18n";
import {
	type Edge,
	frames,
	TRANSITION_KINDS,
	type TransitionKind,
	transitionOperations,
} from "../../commands/builders";
import { useCanEdit } from "../../commands/useActions";
import { useDocumentState } from "../../state/EditorContext";
import type { FieldError } from "../fields/commitField";
import { FieldMessage } from "../fields/FieldFrame";
import { useFieldCommit } from "../useFieldCommit";

const ICONS: Record<TransitionKind, LucideIcon> = {
	fade: Blend,
	slide_left: ArrowLeft,
	slide_right: ArrowRight,
	slide_up: ArrowUp,
	slide_down: ArrowDown,
	zoom: Focus,
	whip: Wind,
	dip: Droplet,
	wipe: SquareSplitHorizontal,
	spin: RotateCw,
	shrink: Minimize2,
	grow: Maximize2,
	whip_pan: Zap,
	zoom_in: ZoomIn,
	zoom_out: ZoomOut,
	slide_push: MoveHorizontal,
	glitch: TvMinimal,
	light_leak: SunMedium,
};

const EDGES: readonly Edge[] = ["in", "out"];

// The gallery of the transitions (SDD-012 section 12.1): every kind as a tile,
// for the edge chosen above it. A tile is the same `item.set_transition` as the
// select of that edge; the tile of the stored kind removes it.
export default function TransitionGallery({
	itemId,
}: {
	itemId: string;
}): ReactNode {
	const t = useT();
	const messageId = useId();
	const canEdit = useCanEdit();
	const send = useFieldCommit();
	const item = useDocumentState((s) => s.document?.items[itemId]);
	const [edge, setEdge] = useState<Edge>("in");
	const [error, setError] = useState<FieldError | null>(null);
	if (item === undefined) return null;
	const current = edge === "in" ? item.transition_in : item.transition_out;

	async function choose(kind: TransitionKind): Promise<void> {
		const sent = await send(
			transitionOperations({
				itemId,
				edge,
				kind: current?.kind === kind ? null : kind,
				duration:
					current === undefined || current.kind === kind
						? undefined
						: frames(current.duration),
			}),
		);
		setError(sent.ok ? null : sent.error);
	}

	return (
		<fieldset
			data-transition-gallery
			className="m-0 flex min-w-0 flex-col gap-2 border-0 p-0"
		>
			<legend className="mb-1 text-xs font-medium">
				{t("ui.editor.transitions.gallery")}
			</legend>
			<div className="flex gap-1">
				{EDGES.map((side) => (
					<button
						key={side}
						type="button"
						aria-pressed={edge === side}
						data-gallery-edge={side}
						className="min-h-8 flex-1 rounded-md border border-border px-2 text-xs aria-pressed:border-accent aria-pressed:bg-accent-soft focus-visible:outline-2 focus-visible:outline-ring"
						onClick={() => setEdge(side)}
					>
						{t(`ui.editor.transitions.${side}`)}
					</button>
				))}
			</div>
			<ul className="grid grid-cols-3 gap-1">
				{TRANSITION_KINDS.map((kind) => {
					const Icon = ICONS[kind];
					return (
						<li key={kind} className="min-w-0">
							<button
								type="button"
								aria-pressed={current?.kind === kind}
								disabled={!canEdit}
								data-transition-kind={kind}
								className={cn(
									"flex min-h-14 w-full flex-col items-center justify-center gap-1 rounded-md border border-border p-1 text-xs",
									"hover:bg-surface-hover aria-pressed:border-accent aria-pressed:bg-accent-soft",
									"focus-visible:outline-2 focus-visible:outline-ring disabled:opacity-50",
								)}
								onClick={() => void choose(kind)}
							>
								<Icon aria-hidden="true" className="size-4 shrink-0" />
								<span className="w-full truncate text-center">
									{t(`ui.editor.transitions.kind.${kind}`)}
								</span>
							</button>
						</li>
					);
				})}
			</ul>
			<FieldMessage id={messageId} state={{ error, remoteActor: null }} />
		</fieldset>
	);
}
