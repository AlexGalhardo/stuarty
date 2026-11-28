import type { ReactNode } from "react";

import { cn } from "@/lib/cn";
import { useT } from "@/lib/i18n";
import { soundSpan } from "../../commands/units";
import { useActions, useCanEdit } from "../../commands/useActions";
import {
	useDocumentState,
	useRuntime,
	useUiState,
} from "../../state/EditorContext";
import { selectAsset, selectItem } from "../../state/selectors";
import { beginAudioOffset } from "../gestures/audioOffset";

const EDGES = ["lead", "tail"] as const;

// The sound of a clip with a J or an L cut (SDD-012 section 8.2): a line under
// the item, as long as its sound, beside the cell because it passes its edges.
// A selected clip whose sound can be moved has a handle at each end of the line.
// They are for the pointer; the Audio tab has the same two times as fields.
export default function AudioOffsetBar({ id }: { id: string }): ReactNode {
	const t = useT();
	const runtime = useRuntime();
	const actions = useActions();
	const canEdit = useCanEdit();
	const item = useDocumentState((s) => selectItem(s, id));
	const hasAudio = useDocumentState(
		(s) =>
			item?.asset !== undefined &&
			selectAsset(s, item.asset)?.has_audio === true,
	);
	const selected = useUiState((s) => s.selection.items.includes(id));
	if (item === undefined || item.type !== "clip" || !hasAudio) return null;
	const span = soundSpan(item);
	const split = item.audio_lead !== undefined || item.audio_tail !== undefined;
	const movable =
		selected &&
		canEdit &&
		item.freeze !== true &&
		item.reverse !== true &&
		item.speed_curve === undefined;
	if (!split && !movable) return null;
	return (
		<span
			aria-hidden="true"
			data-audio-offset={id}
			className="pointer-events-none absolute bottom-1 z-20 h-3"
			style={{
				["--f" as string]: span.start,
				["--d" as string]: span.length,
				left: "calc(var(--f) * var(--ppf) * 1px)",
				width: "calc(var(--d) * var(--ppf) * 1px)",
			}}
		>
			{split && (
				<span className="absolute inset-x-0 bottom-0 h-1 rounded-full bg-ed-selection" />
			)}
			{movable &&
				EDGES.map((edge) => (
					// biome-ignore lint/a11y/noStaticElementInteractions lint/a11y/useKeyWithClickEvents: a pointer handle that only keeps its click from the grid; the Audio tab has the same two times as fields.
					<span
						key={edge}
						data-audio-offset-handle={edge}
						title={t(`ui.editor.timeline.sound_handle.${edge}`)}
						className={cn(
							"pointer-events-auto absolute bottom-0 flex h-3 w-6 max-w-1/4 cursor-col-resize items-end",
							edge === "lead" ? "left-0" : "right-0 justify-end",
						)}
						// The grid takes a click as one on its empty space, which clears the selection.
						onClick={(event) => event.stopPropagation()}
						onPointerDown={(event) => {
							if (event.button !== 0) return;
							event.stopPropagation();
							beginAudioOffset({
								runtime,
								actions,
								event,
								itemId: id,
								edge,
							});
						}}
					>
						<span className="size-2.5 rounded-full border border-ed-handle bg-ed-selection" />
					</span>
				))}
		</span>
	);
}
