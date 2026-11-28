import { type ReactNode, useState } from "react";

import { Button } from "@/components/ui/button";
import { useT } from "@/lib/i18n";
import { stabilizationOperations } from "../../commands/builders";
import { sourceRangeMs } from "../../commands/units";
import { useCanEdit } from "../../commands/useActions";
import { useDocumentState } from "../../state/EditorContext";
import SliderField from "../fields/SliderField";
import ToggleField from "../fields/ToggleField";
import Section from "../Section";
import { useFieldCommit } from "../useFieldCommit";
import { useVideoAnalysis } from "./useVideoAnalysis";

const DEFAULT_SMOOTHNESS = 50;
const DEFAULT_CROP = 8;

// The Stabilization section of a clip of a video: the toggle runs the camera analysis of the range the clip plays
// (job video_analysis, analysis stabilize) and then sends `clip.set_stabilization`, which writes the keyframes; the
// sliders send it again with the new smoothness or crop, and turning it off removes them. The analysis is stored,
// so changing a slider needs none.
export default function StabilizationSection({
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
	const marked = item.stabilization;
	const busy = state.phase === "running";

	async function turnOn(): Promise<void> {
		setError("");
		const analysed = await run({
			asset_id: assetId,
			analysis: "stabilize",
			...(item === undefined ? {} : sourceRangeMs(item, rate)),
		});
		if (analysed.phase !== "done") {
			setError(analysed.error);
			return;
		}
		const sent = await send(stabilizationOperations(itemId, {}));
		if (!sent.ok) setError(sent.error.message);
	}

	return (
		<Section
			name="stabilization"
			title={t("ui.editor.clip.stabilization_title")}
		>
			<ToggleField
				label={t("ui.editor.clip.stabilization_on")}
				stored={marked !== undefined}
				disabled={!canEdit || busy}
				commit={async (next) => {
					if (!next)
						return send(stabilizationOperations(itemId, { enabled: false }));
					await turnOn();
					return { ok: true };
				}}
			/>
			{busy && (
				<p role="status" className="text-xs text-muted-foreground">
					{t("ui.editor.clip.analysing", {
						percent: Math.round(state.progress * 100),
					})}
				</p>
			)}
			{marked !== undefined && (
				<>
					<SliderField
						label={t("ui.editor.clip.stabilization_smoothness")}
						stored={String(marked.smoothness)}
						min={0}
						max={100}
						step={1}
						disabled={!canEdit}
						commit={(smoothness) =>
							send(stabilizationOperations(itemId, { smoothness }))
						}
					/>
					<SliderField
						label={t("ui.editor.clip.stabilization_crop")}
						stored={String(marked.max_crop_pct)}
						min={0}
						max={25}
						step={1}
						disabled={!canEdit}
						commit={(maxCropPct) =>
							send(stabilizationOperations(itemId, { maxCropPct }))
						}
					/>
					<p className="text-xs text-muted-foreground" data-stabilization-zoom>
						{t("ui.editor.clip.stabilization_zoom", {
							zoom: marked.zoom.toFixed(3),
						})}
					</p>
				</>
			)}
			{marked === undefined && (
				<Button
					type="button"
					size="sm"
					variant="outline"
					disabled={!canEdit || busy}
					data-stabilize-start
					onClick={() => void turnOn()}
				>
					{t("ui.editor.clip.stabilization_start", {
						smooth: DEFAULT_SMOOTHNESS,
						crop: DEFAULT_CROP,
					})}
				</Button>
			)}
			{error !== "" && (
				<p role="alert" className="text-xs text-destructive">
					{error}
				</p>
			)}
		</Section>
	);
}
