import { type ReactNode, useState } from "react";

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
import SliderField from "../fields/SliderField";
import Section from "../Section";
import { useFieldCommit } from "../useFieldCommit";
import { useVideoAnalysis } from "./useVideoAnalysis";

// The 3-way colour wheels of a clip (lift for the blacks, gamma for the middle, gain for the whites, each with its
// red, green and blue) and the Auto-Color button: it runs the colour analysis of the range the clip plays (job
// video_analysis, analysis color) and sends `clip.auto_color`, which sets the wheels. Every slider sends its whole
// group in one `clip.set_color_wheels`.
export default function ColorWheelsSection({
	itemId,
}: {
	itemId: string;
}): ReactNode {
	const t = useT();
	const canEdit = useCanEdit();
	const send = useFieldCommit();
	const item = useDocumentState((s) => s.document?.items[itemId]);
	const rate = useDocumentState((s) => s.document?.settings.fps);
	const { state, run } = useVideoAnalysis();
	const [error, setError] = useState("");
	if (item === undefined || item.asset === undefined) return null;
	const assetId = item.asset;
	const busy = state.phase === "running";

	async function autoColor(): Promise<void> {
		setError("");
		if (item === undefined) return;
		const analysed = await run({
			asset_id: assetId,
			analysis: "color",
			...sourceRangeMs(item, rate),
		});
		if (analysed.phase !== "done") {
			setError(analysed.error);
			return;
		}
		const sent = await send(autoColorOperations(itemId));
		if (!sent.ok) setError(sent.error.message);
	}

	return (
		<Section name="color-wheels" title={t("ui.editor.clip.lgg_title")}>
			{COLOR_WHEEL_GROUPS.map((group) => {
				const stored = item.lgg?.[group];
				return (
					<fieldset
						key={group}
						data-lgg-group={group}
						className="m-0 border-0 p-0"
					>
						<p className="text-xs font-medium">
							{t(`ui.editor.clip.lgg_${group}`)}
						</p>
						{COLOR_CHANNELS.map((channel) => (
							<SliderField
								key={channel}
								label={t(`ui.editor.clip.lgg_${group}_${channel}`)}
								stored={String(stored?.[channel] ?? 0)}
								min={-100}
								max={100}
								step={1}
								disabled={!canEdit}
								commit={(value) =>
									send(
										colorWheelsOperations(itemId, group, {
											r: stored?.r ?? 0,
											g: stored?.g ?? 0,
											b: stored?.b ?? 0,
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
			{error !== "" && (
				<p role="alert" className="text-xs text-destructive">
					{error}
				</p>
			)}
		</Section>
	);
}
