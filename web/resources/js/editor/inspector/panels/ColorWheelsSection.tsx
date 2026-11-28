import { type ReactNode, useId, useState } from "react";

import { Button } from "@/components/ui/button";
import { useT } from "@/lib/i18n";
import {
	autoColorOperations,
	COLOR_CHANNELS,
	COLOR_WHEEL_GROUPS,
	colorWheelsOperations,
} from "../../commands/builders";
import { sourceRangeMs } from "../../commands/units";
import { useCanEdit } from "../../commands/useActions";
import { useDocumentState } from "../../state/EditorContext";
import type { FieldError } from "../fields/commitField";
import { FieldMessage } from "../fields/FieldFrame";
import SliderField from "../fields/SliderField";
import Section from "../Section";
import { useFieldCommit } from "../useFieldCommit";
import LggWheel from "./LggWheel";
import { useVideoAnalysis } from "./useVideoAnalysis";

// The 3-way colour wheels of a clip (lift for the blacks, gamma for the middle, gain for the whites), each a wheel
// to drag and its red, green and blue, and the Auto-Color button: it runs the colour analysis of the range the clip
// plays (job video_analysis, analysis color) and sends `clip.auto_color`, which sets the wheels. A wheel and every
// slider send the whole group in one `clip.set_color_wheels`.
export default function ColorWheelsSection({
	itemId,
}: {
	itemId: string;
}): ReactNode {
	const t = useT();
	const messageId = useId();
	const canEdit = useCanEdit();
	const send = useFieldCommit();
	const item = useDocumentState((s) => s.document?.items[itemId]);
	const rate = useDocumentState((s) => s.document?.settings.fps);
	const { state, run } = useVideoAnalysis();
	const [error, setError] = useState<FieldError | null>(null);
	if (item === undefined || item.asset === undefined) return null;
	const assetId = item.asset;
	const busy = state.phase === "running";

	async function autoColor(): Promise<void> {
		setError(null);
		if (item === undefined) return;
		const analysed = await run({
			asset_id: assetId,
			analysis: "color",
			...sourceRangeMs(item, rate),
		});
		if (analysed.phase !== "done") return;
		const sent = await send(autoColorOperations(itemId));
		if (!sent.ok) setError(sent.error);
	}

	return (
		<Section name="color-wheels" title={t("ui.editor.clip.lgg_title")}>
			{COLOR_WHEEL_GROUPS.map((group) => {
				const values = {
					r: item.lgg?.[group]?.r ?? 0,
					g: item.lgg?.[group]?.g ?? 0,
					b: item.lgg?.[group]?.b ?? 0,
				};
				return (
					<fieldset
						key={group}
						data-lgg-group={group}
						className="m-0 border-0 p-0"
					>
						<legend className="text-xs font-medium">
							{t(`ui.editor.clip.lgg_${group}`)}
						</legend>
						<LggWheel
							group={group}
							stored={values}
							disabled={!canEdit}
							commit={(next) =>
								void send(colorWheelsOperations(itemId, group, next)).then(
									(sent) => setError(sent.ok ? null : sent.error),
								)
							}
						/>
						{COLOR_CHANNELS.map((channel) => (
							<SliderField
								key={channel}
								label={t(`ui.editor.clip.lgg_${group}_${channel}`)}
								stored={String(values[channel])}
								min={-100}
								max={100}
								step={1}
								disabled={!canEdit}
								commit={(value) =>
									send(
										colorWheelsOperations(itemId, group, {
											...values,
											[channel]: value,
										}),
									)
								}
							/>
						))}
					</fieldset>
				);
			})}
			<Button
				type="button"
				size="sm"
				variant="outline"
				disabled={!canEdit || busy}
				data-auto-color
				onClick={() => void autoColor()}
			>
				{t("ui.editor.clip.auto_color")}
			</Button>
			{busy && (
				<p role="status" className="text-xs text-muted-foreground">
					{t("ui.editor.clip.analysing", {
						percent: Math.round(state.progress * 100),
					})}
				</p>
			)}
			<FieldMessage
				id={messageId}
				state={{ error: error ?? state.error, remoteActor: null }}
			/>
		</Section>
	);
}
