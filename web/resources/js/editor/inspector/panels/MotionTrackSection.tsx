import { type ReactNode, useEffect, useId, useState } from "react";

import { Button } from "@/components/ui/button";
import { useT } from "@/lib/i18n";
import { attachTrackOperations } from "../../commands/builders";
import { firstPictureMs, sourceRangeMs } from "../../commands/units";
import { useCanEdit } from "../../commands/useActions";
import {
	useDocumentState,
	useRuntime,
	useUiState,
} from "../../state/EditorContext";
import type { FieldError } from "../fields/commitField";
import { FieldMessage } from "../fields/FieldFrame";
import NumberField from "../fields/NumberField";
import SelectField from "../fields/SelectField";
import ToggleField from "../fields/ToggleField";
import Section from "../Section";
import { useFieldCommit } from "../useFieldCommit";
import { useVideoAnalysis } from "./useVideoAnalysis";

// The box around the object, in percent of the source picture; the job takes it in ten-thousandths, so a percent
// is 100 of them.
interface Box {
	x: number;
	y: number;
	width: number;
	height: number;
}

const START_BOX: Box = { x: 40, y: 40, width: 20, height: 20 };
const PERCENT = 100;

// The Motion tracking section of a clip of a video: the target box, drawn on the preview at the picture it shows or
// typed, and the Track button, which runs the job video_analysis with analysis track. The preview outlines the box.
// The path is stored with the asset; an item is pinned to it from its own panel (PinToTrackSection).
export function MotionTrackSection({ itemId }: { itemId: string }): ReactNode {
	const t = useT();
	const messageId = useId();
	const runtime = useRuntime();
	const canEdit = useCanEdit();
	const item = useDocumentState((s) => s.document?.items[itemId]);
	const rate = useDocumentState((s) => s.document?.settings.fps);
	const drawing = useUiState(
		(s) => s.trackBox?.item === itemId && s.trackBox.drawing,
	);
	const { state, run } = useVideoAnalysis();
	const [box, setBox] = useState<Box>(START_BOX);
	// The instant of the source at which the box was drawn; none until then.
	const [atMs, setAtMs] = useState<number | null>(null);

	// The preview outlines the box from the first time it is drawn or typed.
	const setTrackBox = runtime.uiWriter.setTrackBox;
	const outline = (shown: Box, on: boolean): void =>
		setTrackBox({
			item: itemId,
			box: shown,
			drawing: on,
			onDraw(drawn, at) {
				setAtMs(at);
				setBox(drawn);
				outline(drawn, false);
			},
		});
	useEffect(() => () => setTrackBox(null), [setTrackBox]);

	if (item === undefined || item.asset === undefined) return null;
	const assetId = item.asset;
	const busy = state.phase === "running";
	const field = (key: keyof Box, label: string): ReactNode => (
		<NumberField
			label={label}
			stored={String(box[key])}
			min={0}
			max={100}
			step={1}
			suffix="%"
			placeholder="0"
			disabled={!canEdit || busy}
			commit={async (value) => {
				const next = { ...box, [key]: value };
				setBox(next);
				outline(next, false);
				return { ok: true };
			}}
		/>
	);

	async function track(): Promise<void> {
		if (item === undefined) return;
		const unit = (value: number): number => Math.round(value * PERCENT);
		await run({
			asset_id: assetId,
			analysis: "track",
			...sourceRangeMs(item, rate),
			at_ms: atMs ?? firstPictureMs(item, rate),
			box: {
				x: unit(box.x),
				y: unit(box.y),
				width: unit(box.width),
				height: unit(box.height),
			},
		});
	}

	return (
		<Section
			name="motion-track"
			title={t("ui.editor.clip.track_title")}
			defaultOpen={false}
		>
			<Button
				type="button"
				size="sm"
				variant={drawing ? "secondary" : "outline"}
				aria-pressed={drawing}
				disabled={!canEdit || busy}
				data-track-draw
				onClick={() => outline(box, !drawing)}
			>
				{t("ui.editor.clip.track_draw")}
			</Button>
			<p className="text-xs text-muted-foreground">
				{t("ui.editor.clip.track_draw_hint")}
			</p>
			{field("x", t("ui.editor.clip.track_x"))}
			{field("y", t("ui.editor.clip.track_y"))}
			{field("width", t("ui.editor.clip.track_width"))}
			{field("height", t("ui.editor.clip.track_height"))}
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
			<FieldMessage
				id={messageId}
				state={{ error: state.error, remoteActor: null }}
			/>
		</Section>
	);
}

// The Pin to a tracked object section of a visual item: the clip that holds the object, the offset from the object,
// whether its size is followed too, and the Attach and Detach buttons (`item.attach_track`).
export function PinToTrackSection({ itemId }: { itemId: string }): ReactNode {
	const t = useT();
	const messageId = useId();
	const canEdit = useCanEdit();
	const send = useFieldCommit();
	const item = useDocumentState((s) => s.document?.items[itemId]);
	const items = useDocumentState((s) => s.document?.items);
	const [source, setSource] = useState("");
	const [offset, setOffset] = useState({ x: 0, y: 0 });
	const [followScale, setFollowScale] = useState(
		item?.track_attach?.follow_scale === true,
	);
	const [error, setError] = useState<FieldError | null>(null);
	if (item === undefined) return null;
	const clips = Object.values(items ?? {}).filter(
		(other) => other.type === "clip" && other.id !== itemId,
	);
	const attached = item.track_attach?.source;
	const chosen = source === "" ? (attached ?? "") : source;

	async function attach(): Promise<void> {
		setError(null);
		const sent = await send(
			attachTrackOperations({
				itemId,
				sourceItemId: chosen,
				offsetX: offset.x,
				offsetY: offset.y,
				followScale,
			}),
		);
		if (!sent.ok) setError(sent.error);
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
			<ToggleField
				label={t("ui.editor.clip.pin_follow_scale")}
				stored={followScale}
				disabled={!canEdit}
				commit={async (next) => {
					setFollowScale(next);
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
			<FieldMessage id={messageId} state={{ error, remoteActor: null }} />
		</Section>
	);
}
