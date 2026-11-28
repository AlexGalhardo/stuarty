import { type ReactNode, useState } from "react";

import { Button } from "@/components/ui/button";
import { useT } from "@/lib/i18n";
import { attachTrackOperations } from "../../commands/builders";
import { sourceRangeMs } from "../../commands/units";
import { useCanEdit } from "../../commands/useActions";
import { useDocumentState } from "../../state/EditorContext";
import NumberField from "../fields/NumberField";
import SelectField from "../fields/SelectField";
import Section from "../Section";
import { useFieldCommit } from "../useFieldCommit";
import { useVideoAnalysis } from "./useVideoAnalysis";

// The box the person draws on the first picture of the clip, in percent of the frame; the job takes it in
// ten-thousandths, so a percent is 100 of them.
interface Box {
	x: number;
	y: number;
	width: number;
	height: number;
}

const START_BOX: Box = { x: 40, y: 40, width: 20, height: 20 };
const PERCENT = 100;

// The Motion tracking section of a clip of a video: the target box on its first picture and the Track button, which
// runs the job video_analysis with analysis track. The path is stored with the asset; an item is pinned to it from
// its own panel (PinToTrackSection).
export function MotionTrackSection({ itemId }: { itemId: string }): ReactNode {
	const t = useT();
	const canEdit = useCanEdit();
	const item = useDocumentState((s) => s.document?.items[itemId]);
	const rate = useDocumentState((s) => s.document?.settings.fps);
	const { state, run } = useVideoAnalysis();
	const [box, setBox] = useState<Box>(START_BOX);
	if (item === undefined || item.asset === undefined) return null;
	const assetId = item.asset;
	const busy = state.phase === "running";
	const field = (key: keyof Box, label: string, max: number): ReactNode => (
		<NumberField
			label={label}
			stored={String(box[key])}
			min={0}
			max={max}
			step={1}
			suffix="%"
			placeholder="0"
			disabled={!canEdit || busy}
			commit={async (value) => {
				setBox({ ...box, [key]: value });
				return { ok: true };
			}}
		/>
	);

	async function track(): Promise<void> {
		if (item === undefined) return;
		const range = sourceRangeMs(item, rate);
		await run({
			asset_id: assetId,
			analysis: "track",
			start_ms: range.start_ms,
			end_ms: range.end_ms,
			at_ms: range.at_ms,
			box: {
				x: box.x * PERCENT,
				y: box.y * PERCENT,
				width: box.width * PERCENT,
				height: box.height * PERCENT,
			},
		});
	}

	return (
		<Section
			name="motion-track"
			title={t("ui.editor.clip.track_title")}
			defaultOpen={false}
		>
			{field("x", t("ui.editor.clip.track_x"), 100)}
			{field("y", t("ui.editor.clip.track_y"), 100)}
			{field("width", t("ui.editor.clip.track_width"), 100)}
			{field("height", t("ui.editor.clip.track_height"), 100)}
			<Button
				type="button"
				size="sm"
				variant="outline"
				disabled={!canEdit || busy}
				data-track-start
				onClick={() => void track()}
			>
				{t("ui.editor.clip.track_start")}
			</Button>
			{busy && (
				<p role="status" className="text-xs text-muted-foreground">
					{t("ui.editor.clip.analysing", {
						percent: Math.round(state.progress * PERCENT),
					})}
				</p>
			)}
			{state.phase === "done" && (
				<p role="status" className="text-xs" data-track-done>
					{t("ui.editor.clip.track_done")}
				</p>
			)}
			{state.phase === "failed" && (
				<p role="alert" className="text-xs text-destructive">
					{state.error}
				</p>
			)}
		</Section>
	);
}

// The Pin to a tracked object section of a visual item: the clip that holds the object, the offset from the object
// and the Attach and Detach buttons (`item.attach_track`).
export function PinToTrackSection({ itemId }: { itemId: string }): ReactNode {
	const t = useT();
	const canEdit = useCanEdit();
	const send = useFieldCommit();
	const item = useDocumentState((s) => s.document?.items[itemId]);
	const items = useDocumentState((s) => s.document?.items);
	const [source, setSource] = useState("");
	const [offset, setOffset] = useState({ x: 0, y: 0 });
	const [error, setError] = useState("");
	if (item === undefined) return null;
	const clips = Object.values(items ?? {}).filter(
		(other) => other.type === "clip" && other.id !== itemId,
	);
	const attached = item.track_attach?.source;
	const chosen = attached ?? source;

	async function attach(): Promise<void> {
		setError("");
		const sent = await send(
			attachTrackOperations({
				itemId,
				sourceItemId: chosen,
				offsetX: offset.x,
				offsetY: offset.y,
			}),
		);
		if (!sent.ok) setError(sent.error.message);
	}

	return (
		<Section
			name="pin-track"
			title={t("ui.editor.clip.pin_title")}
			defaultOpen={false}
		>
			<SelectField
				label={t("ui.editor.clip.pin_source")}
				stored={chosen}
				disabled={!canEdit}
				options={[
					{ value: "", label: t("ui.editor.clip.pin_none") },
					...clips.map((clip) => ({
						value: clip.id,
						label: clip.name ?? clip.id,
					})),
				]}
				commit={async (value) => {
					setSource(value);
					return { ok: true };
				}}
			/>
			<NumberField
				label={t("ui.editor.clip.pin_offset_x")}
				stored={String(offset.x)}
				step={10}
				min={-4096}
				max={4096}
				placeholder="0"
				disabled={!canEdit}
				commit={async (x) => {
					setOffset({ ...offset, x });
					return { ok: true };
				}}
			/>
			<NumberField
				label={t("ui.editor.clip.pin_offset_y")}
				stored={String(offset.y)}
				step={10}
				min={-4096}
				max={4096}
				placeholder="0"
				disabled={!canEdit}
				commit={async (y) => {
					setOffset({ ...offset, y });
					return { ok: true };
				}}
			/>
			<div className="flex gap-1">
				<Button
					type="button"
					size="sm"
					variant="outline"
					disabled={!canEdit || chosen === ""}
					data-pin-attach
					onClick={() => void attach()}
				>
					{t("ui.editor.clip.pin_attach")}
				</Button>
				<Button
					type="button"
					size="sm"
					variant="ghost"
					disabled={!canEdit || attached === undefined}
					data-pin-detach
					onClick={() =>
						void send(attachTrackOperations({ itemId, enabled: false }))
					}
				>
					{t("ui.editor.clip.pin_detach")}
				</Button>
			</div>
			{error !== "" && (
				<p role="alert" className="text-xs text-destructive">
					{error}
				</p>
			)}
		</Section>
	);
}
