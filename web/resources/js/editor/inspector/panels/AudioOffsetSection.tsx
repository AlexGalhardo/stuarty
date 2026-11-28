import type { ReactNode } from "react";

import { useT } from "@/lib/i18n";
import { audioOffsetOperations } from "../../commands/builders";
import { formatTime, fpsOf } from "../../commands/units";
import { useCanEdit } from "../../commands/useActions";
import { useDocumentState } from "../../state/EditorContext";
import { readTimeDisplay } from "../../state/prefs";
import TimeCommitField from "../fields/TimeCommitField";
import Section from "../Section";
import { useFieldCommit } from "../useFieldCommit";

// The J and L cuts of a clip with sound (`item.set_audio_offset`): how long before the picture its audio starts and
// how long after it ends. The picture does not move; the core judges how much source there is.
export default function AudioOffsetSection({
	itemId,
}: {
	itemId: string;
}): ReactNode {
	const t = useT();
	const canEdit = useCanEdit();
	const send = useFieldCommit();
	const item = useDocumentState((s) => s.document?.items[itemId]);
	const rate = useDocumentState((s) => s.document?.settings.fps);
	if (item === undefined) return null;
	const fps = fpsOf(rate);
	const shown = (frames: number | undefined): string =>
		formatTime(frames ?? 0, fps, readTimeDisplay());
	return (
		<Section name="audio-offset" title={t("ui.editor.audio.offset_title")}>
			<TimeCommitField
				label={t("ui.editor.audio.offset_lead")}
				stored={shown(item.audio_lead)}
				disabled={!canEdit}
				commit={(lead) => send(audioOffsetOperations(itemId, { lead }))}
			/>
			<TimeCommitField
				label={t("ui.editor.audio.offset_tail")}
				stored={shown(item.audio_tail)}
				disabled={!canEdit}
				commit={(tail) => send(audioOffsetOperations(itemId, { tail }))}
			/>
		</Section>
	);
}
