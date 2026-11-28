import {
	type PointerEvent as ReactPointerEvent,
	useCallback,
	useRef,
	useState,
} from "react";

import type { BrushPoint } from "../api/types";
import { findLayer, useImageStore } from "../state/context";
import { useLibrary } from "../state/library";
import { toolStore } from "../state/tool";
import { layerBoxes } from "./boxes";
import {
	addStrokeOp,
	healOp,
	strokeOf,
	toBoxThousandths,
	toSource,
} from "./brush";
import { effectiveZoom, type Point, toDocument } from "./viewport";

// What the brush tool is showing while the pointer is down, in canvas pixels: the stroke on its way and the
// ring of the brush. The stamp tool shows the disc to copy. Nothing of it is sent until the pointer is released.
export interface Paint {
	stroke: readonly Point[];
	cursor: Point | null;
	// The radius of the ring, in canvas pixels.
	ring: number;
	source: Point | null;
}

const IDLE: Paint = { stroke: [], cursor: null, ring: 0, source: null };

// The pointer of the canvas with the brush and the spot heal (epic 114). It turns the pointer into the numbers of
// layer.mask_set and layer.spot_heal and sends them; the picture that comes back is the server's.
export function usePaint(stage: React.RefObject<HTMLDivElement | null>): {
	paint: Paint;
	onPointerDown(event: ReactPointerEvent<HTMLElement>): boolean;
	onPointerMove(event: ReactPointerEvent<HTMLElement>): void;
	onPointerUp(event: ReactPointerEvent<HTMLElement>): boolean;
} {
	const store = useImageStore();
	const library = useLibrary();
	const drawing = useRef<{
		layerId: string;
		points: BrushPoint[];
		path: Point[];
	} | null>(null);
	const [paint, setPaint] = useState<Paint>(IDLE);

	const docPoint = useCallback(
		(event: { clientX: number; clientY: number }): Point => {
			const el = stage.current;
			const { doc, view, stage: size } = store.getState();
			if (el === null || doc === null) return { x: 0, y: 0 };
			const rect = el.getBoundingClientRect();
			const dims = { w: doc.width, h: doc.height };
			return toDocument(
				{ x: event.clientX - rect.left, y: event.clientY - rect.top },
				view,
				size,
				dims,
				effectiveZoom(view, size, dims),
			);
		},
		[store, stage],
	);

	// The layer the tool works on: the one image layer selected, unlocked, with the box the canvas draws.
	const target = useCallback(() => {
		const { doc, selection } = store.getState();
		if (doc === null || selection.length !== 1) return null;
		const layer = findLayer(doc.layers, selection[0] ?? "");
		const box = layerBoxes(doc.layers).find((b) => b.id === layer?.id);
		if (layer === undefined || box === undefined || layer.locked === true)
			return null;
		if (layer.kind === "group" || box.w < 1 || box.h < 1) return null;
		return { layer, box, doc };
	}, [store]);

	const ring = useCallback((box: { w: number; h: number }): number => {
		const radius = toolStore.getState().brushRadius;
		return (Math.min(box.w, box.h) * radius) / 1000;
	}, []);

	const onPointerDown = useCallback(
		(event: ReactPointerEvent<HTMLElement>): boolean => {
			const { tool } = toolStore.getState();
			if (tool === "select" || event.button !== 0) return false;
			const t = target();
			if (t === null || store.getState().busy) return true;
			const point = docPoint(event);
			if (tool === "brush") {
				const p = toBoxThousandths(point, t.box);
				drawing.current = { layerId: t.layer.id, points: [p], path: [point] };
				setPaint({
					stroke: [point],
					cursor: point,
					ring: ring(t.box),
					source: null,
				});
				(event.currentTarget as HTMLElement).setPointerCapture(event.pointerId);
				return true;
			}
			// The stamp: Alt and a click choose the disc to copy, a click then covers a part with it.
			const src = library.images.find((a) => a.hash === t.layer.asset);
			if (
				t.layer.kind !== "image" ||
				src?.width === undefined ||
				src.height === undefined
			) {
				return true;
			}
			const crop = t.layer.crop ?? { x: 0, y: 0, w: src.width, h: src.height };
			const at = toSource(point, t.box, crop, t.layer);
			const state = toolStore.getState();
			if (event.altKey || state.healSource?.layerId !== t.layer.id) {
				state.setHealSource({ layerId: t.layer.id, ...at });
				setPaint({ ...IDLE, source: point });
				return true;
			}
			const op = healOp(
				t.layer.id,
				at,
				state.healSource,
				state.healRadius,
				state.healFeather,
				{ w: src.width, h: src.height },
			);
			if (op !== null) void store.getState().send([op]);
			return true;
		},
		[store, target, docPoint, ring, library.images],
	);

	const onPointerMove = useCallback(
		(event: ReactPointerEvent<HTMLElement>): void => {
			const { tool } = toolStore.getState();
			if (tool === "select") return;
			const t = target();
			const point = docPoint(event);
			const d = drawing.current;
			if (d === null || t === null) {
				setPaint((p) => ({
					...p,
					cursor: point,
					ring: t === null ? 0 : tool === "brush" ? ring(t.box) : 0,
				}));
				return;
			}
			d.points.push(toBoxThousandths(point, t.box));
			d.path.push(point);
			setPaint({
				stroke: [...d.path],
				cursor: point,
				ring: ring(t.box),
				source: null,
			});
		},
		[target, docPoint, ring],
	);

	const onPointerUp = useCallback(
		(event: ReactPointerEvent<HTMLElement>): boolean => {
			const d = drawing.current;
			drawing.current = null;
			if (d === null) return false;
			setPaint((p) => ({ ...p, stroke: [] }));
			(event.currentTarget as HTMLElement).releasePointerCapture?.(
				event.pointerId,
			);
			const { doc } = store.getState();
			const layer = doc === null ? undefined : findLayer(doc.layers, d.layerId);
			if (layer === undefined) return true;
			const s = toolStore.getState();
			const op = addStrokeOp(
				layer,
				strokeOf(d.points, s.brushRadius, s.brushFeather, s.brushMode),
			);
			if (op !== null) void store.getState().send([op]);
			return true;
		},
		[store],
	);

	return { paint, onPointerDown, onPointerMove, onPointerUp };
}
