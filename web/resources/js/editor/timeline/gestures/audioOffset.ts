import type { Actions } from "../../commands/actions";
import { audioOffsetOperations, frames } from "../../commands/builders";
import type { EditorRuntime } from "../../state/runtime";
import { deltaPxToFrames } from "../geometry";
import { runGesture, watchRemoteEdit } from "./lifecycle";

// Dragging the split handle of the sound of a clip (SDD-012 section 8.2): the
// J cut at its start, the L cut at its end. The ghost shows the sound where the
// pointer asks for it, one `item.set_audio_offset` is sent on release, and the
// core judges it against the source and the start of the timeline.
export function beginAudioOffset(options: {
	runtime: EditorRuntime;
	actions: Actions;
	event: React.PointerEvent<HTMLElement>;
	itemId: string;
	edge: "lead" | "tail";
}): void {
	const { runtime, actions, event, itemId, edge } = options;
	const { documents, ui, ghostWriter } = runtime;
	const baseRevision = documents.getState().revision;
	const item = documents.getState().document?.items[itemId];
	if (
		item === undefined ||
		baseRevision === null ||
		documents.getState().state === "trashed"
	) {
		return;
	}
	const { start, duration, track } = item;
	const stored = { lead: item.audio_lead ?? 0, tail: item.audio_tail ?? 0 };
	let to = stored[edge];

	let stopWatching: () => void = () => {};
	const running = runGesture({
		event,
		target: event.currentTarget,
		scroller: event.currentTarget.closest<HTMLElement>(
			"[data-timeline-scroller]",
		),
		gesture: {
			start() {},
			move(sample) {
				const delta = deltaPxToFrames(
					sample.dx,
					ui.getState().timeline.pxPerFrame,
				);
				to = Math.max(stored[edge] + (edge === "lead" ? -delta : delta), 0);
				const shown = { ...stored, [edge]: to };
				ghostWriter.setGhosts({
					[itemId]: {
						start: start - shown.lead,
						track,
						duration: duration + shown.lead + shown.tail,
						pending: false,
					},
				});
			},
			async end() {
				if (to === stored[edge]) {
					ghostWriter.clear();
					return;
				}
				ghostWriter.markPending();
				await actions.commitGesture(
					audioOffsetOperations(itemId, { [edge]: frames(to) }),
					baseRevision,
				);
				ghostWriter.clear();
			},
			cancel() {
				ghostWriter.clear();
			},
		},
		onFinish: () => stopWatching(),
	});
	stopWatching = watchRemoteEdit(runtime, [itemId], (actor) => {
		if (!running.dragging()) return;
		running.cancel();
		runtime.noticeWriter.push({
			kind: "info",
			message: "",
			messageKey: "ui.editor.notice.gesture_cancelled",
			actor,
		});
	});
}
