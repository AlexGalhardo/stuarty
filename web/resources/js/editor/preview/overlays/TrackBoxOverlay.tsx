import { type ReactNode, useEffect, useState } from "react";

import { useT } from "@/lib/i18n";
import {
	useDocumentState,
	useRuntime,
	useUiState,
} from "../../state/EditorContext";
import { drawnBox, shownBox } from "../sourceBox";
import type { LayerGeometry } from "../types";
import type { Point } from "./hitTest";

// The box of a motion track over the preview (SDD-012 section 12.1): an outline
// where the box of the clip is at this frame and, while the person draws it, a
// layer that takes the next drag. Esc leaves the drawing. The keyboard has the
// four numbers of the Motion tracking section.
export default function TrackBoxOverlay({
	layers,
	scale,
}: {
	layers: readonly LayerGeometry[];
	scale: number;
}): ReactNode {
	const t = useT();
	const runtime = useRuntime();
	const track = useUiState((s) => s.trackBox);
	const asset = useDocumentState((s) => {
		const id =
			track === null ? undefined : s.document?.items[track.item]?.asset;
		return id === undefined ? undefined : s.document?.assets[id];
	});
	const [drag, setDrag] = useState<{ from: Point; to: Point } | null>(null);
	const drawing = track?.drawing === true;

	useEffect(() => {
		if (!drawing) return;
		const onKey = (event: KeyboardEvent): void => {
			const current = runtime.ui.getState().trackBox;
			if (event.key !== "Escape" || current === null) return;
			event.preventDefault();
			event.stopPropagation();
			setDrag(null);
			runtime.uiWriter.setTrackBox({ ...current, drawing: false });
		};
		window.addEventListener("keydown", onKey, true);
		return () => window.removeEventListener("keydown", onKey, true);
	}, [runtime, drawing]);

	const layer = layers.find((shown) => shown.item === track?.item);
	if (
		track === null ||
		layer === undefined ||
		layer.source === undefined ||
		asset?.width === undefined ||
		asset.height === undefined
	) {
		return null;
	}
	const size = { width: asset.width, height: asset.height };
	const seconds = layer.source.seconds;
	const box =
		drag === null
			? shownBox(layer, size, track.box)
			: {
					x: Math.min(drag.from.x, drag.to.x),
					y: Math.min(drag.from.y, drag.to.y),
					width: Math.abs(drag.to.x - drag.from.x),
					height: Math.abs(drag.to.y - drag.from.y),
				};
	const pointOf = (event: React.PointerEvent<HTMLElement>): Point => {
		const rect = event.currentTarget.getBoundingClientRect();
		return {
			x: (event.clientX - rect.left) / scale,
			y: (event.clientY - rect.top) / scale,
		};
	};
	return (
		<>
			{box !== null && (
				<div
					aria-hidden="true"
					data-track-box
					className="pointer-events-none absolute border-2 border-accent"
					style={{
						left: box.x * scale,
						top: box.y * scale,
						width: box.width * scale,
						height: box.height * scale,
					}}
				>
					<span className="absolute bottom-full left-0 mb-0.5 rounded bg-accent px-1.5 py-0.5 text-xs whitespace-nowrap text-text-on-accent">
						{t("ui.editor.clip.track_overlay")}
					</span>
				</div>
			)}
			{drawing && scale > 0 && (
				<div
					aria-hidden="true"
					data-track-box-draw
					className="absolute inset-0 cursor-crosshair touch-none"
					onClick={(event) => event.stopPropagation()}
					onPointerDown={(event) => {
						if (event.button !== 0) return;
						event.currentTarget.setPointerCapture(event.pointerId);
						const from = pointOf(event);
						setDrag({ from, to: from });
					}}
					onPointerMove={(event) => {
						if (drag === null) return;
						setDrag({ from: drag.from, to: pointOf(event) });
					}}
					onPointerCancel={() => setDrag(null)}
					onPointerUp={(event) => {
						if (drag === null) return;
						const drawn = drawnBox(layer, size, drag.from, pointOf(event));
						setDrag(null);
						if (drawn !== null) track.onDraw(drawn, Math.round(seconds * 1000));
					}}
				/>
			)}
		</>
	);
}
