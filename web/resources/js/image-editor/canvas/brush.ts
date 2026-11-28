import type {
	BrushPoint,
	ImageOperation,
	Layer,
	Stamp,
	Stroke,
} from "../api/types";
import type { BrushMode } from "../state/tool";
import type { Point } from "./viewport";

// The geometry of the brush and the stamp (epic 114, SDD-021 section 3.3). The screen only turns the pointer into
// the numbers the commands take: points in thousandths of the box of the layer, and pixels of its source. What
// they draw is the work of the server.

export const MAX_STROKES = 64;
export const MAX_STROKE_POINTS = 256;
export const MAX_BRUSH_POINTS = 4096;

interface Box {
	x: number;
	y: number;
	w: number;
	h: number;
	rotation?: number;
}

// The point of the canvas in the box of a layer, in thousandths of its width and height, with the rotation of the
// layer taken back (a layer turns around its centre). The result is held to 0 to 1000.
export function toBoxThousandths(point: Point, box: Box): BrushPoint {
	const cx = box.x + box.w / 2;
	const cy = box.y + box.h / 2;
	const angle = (-(box.rotation ?? 0) * Math.PI) / 180;
	const dx = point.x - cx;
	const dy = point.y - cy;
	const lx = dx * Math.cos(angle) - dy * Math.sin(angle) + box.w / 2;
	const ly = dx * Math.sin(angle) + dy * Math.cos(angle) + box.h / 2;
	const clamp = (v: number): number =>
		Math.min(Math.max(Math.round(v), 0), 1000);
	return { x: clamp((lx / box.w) * 1000), y: clamp((ly / box.h) * 1000) };
}

// The radius of the brush on screen, in canvas pixels, for a radius in thousandths of the shorter side.
export function brushPixels(radius: number, box: Box): number {
	return (Math.min(box.w, box.h) * radius) / 1000;
}

// Drops the points closer than `min` thousandths to the last one kept (the ends are kept), then holds the stroke to
// the points a stroke may have.
export function thin(points: readonly BrushPoint[], min = 4): BrushPoint[] {
	const out: BrushPoint[] = [];
	for (const p of points) {
		const last = out[out.length - 1];
		if (last === undefined || Math.hypot(p.x - last.x, p.y - last.y) >= min) {
			out.push(p);
		}
	}
	const end = points[points.length - 1];
	const kept = out[out.length - 1];
	if (
		end !== undefined &&
		kept !== undefined &&
		kept !== end &&
		out.length > 1
	) {
		out[out.length - 1] = end;
	}
	if (out.length <= MAX_STROKE_POINTS) return out;
	const step = (out.length - 1) / (MAX_STROKE_POINTS - 1);
	return Array.from(
		{ length: MAX_STROKE_POINTS },
		(_, i) => out[Math.round(i * step)] as BrushPoint,
	);
}

// The stroke a drag makes with the brush mode: reveal paints where the layer shows, hide cuts it away.
export function strokeOf(
	points: readonly BrushPoint[],
	radius: number,
	feather: number,
	mode: BrushMode,
): Stroke {
	const stroke: Stroke = { points: thin(points), radius };
	if (feather > 0) stroke.feather = Math.min(feather, 500);
	if (mode === "hide") stroke.erase = true;
	return stroke;
}

// How many points the strokes hold in all.
export function pointCount(strokes: readonly Stroke[]): number {
	return strokes.reduce((n, s) => n + s.points.length, 0);
}

// The command that adds a stroke to the brush mask of a layer. layer.mask_set replaces the whole mask, so the
// strokes it has are sent again with the new one. A layer with no brush starts one: a reveal starts from nothing
// shown, a hide from the whole layer. `null` says the brush is full (the limits of SDD-021 section 12), and the
// screen tells the person.
export function addStrokeOp(
	layer: Layer,
	stroke: Stroke,
): ImageOperation | null {
	const brush = layer.mask?.kind === "strokes" ? layer.mask : undefined;
	const strokes = [...(brush?.strokes ?? []), stroke];
	if (strokes.length > MAX_STROKES || pointCount(strokes) > MAX_BRUSH_POINTS)
		return null;
	const args: { [key: string]: unknown } = {
		layer_id: layer.id,
		kind: "strokes",
		base: brush?.base ?? (stroke.erase === true ? "all" : "none"),
		strokes,
	};
	if (brush?.invert === true) args.invert = true;
	return { op: "layer.mask_set", args };
}

interface Flip {
	flip_x?: boolean;
	flip_y?: boolean;
}

// A point of the box in thousandths of the picture the layer draws: a flip mirrors the drawn picture inside the box
// (SDD-021 section 3.3), so the same place of the box is the mirrored place of the picture.
function unflip(p: BrushPoint, flip: Flip): BrushPoint {
	return {
		x: flip.flip_x === true ? 1000 - p.x : p.x,
		y: flip.flip_y === true ? 1000 - p.y : p.y,
	};
}

// The point of the canvas in the pixels of the source of the layer. `crop` is the part of the source the layer
// shows (the whole source when it has none), `box` where the layer is drawn and `flip` its flips: the stamps are
// drawn on the source before the flip.
export function toSource(
	point: Point,
	box: Box,
	crop: { x: number; y: number; w: number; h: number },
	flip: Flip = {},
): { x: number; y: number } {
	const p = unflip(toBoxThousandths(point, box), flip);
	return {
		x: Math.round(crop.x + (p.x / 1000) * crop.w),
		y: Math.round(crop.y + (p.y / 1000) * crop.h),
	};
}

// The region of a retouch (SDD-016 section 6.5): every stroke of the brush mask of the layer marks it, in
// thousandths of the picture. The mask lies on the box and is not flipped with the layer, so a flipped layer
// mirrors the points back onto the picture the provider is sent.
export function retouchRegion(layer: Layer | undefined): Stroke[] {
	if (layer?.mask?.kind !== "strokes") return [];
	return (layer.mask.strokes ?? []).map((s) => ({
		...s,
		points: s.points.map((p) => unflip(p, layer)),
		erase: false,
	}));
}

// The radius of a stamp held so that both discs lie inside the source: the largest radius, at most the one asked,
// for which every centre is at least that far from every edge.
export function fitRadius(
	radius: number,
	centres: readonly { x: number; y: number }[],
	source: { w: number; h: number },
): number {
	let r = radius;
	for (const c of centres) {
		r = Math.min(r, c.x, c.y, source.w - c.x, source.h - c.y);
	}
	return Math.max(Math.floor(r), 0);
}

// The command of a stamp, or null when the discs cannot lie inside the source (a click at an edge).
export function healOp(
	layerId: string,
	at: { x: number; y: number },
	from: { x: number; y: number },
	radius: number,
	feather: number,
	source: { w: number; h: number },
): ImageOperation | null {
	const r = fitRadius(radius, [at, from], source);
	if (r < 1) return null;
	const stamp: Stamp = {
		x: at.x,
		y: at.y,
		from_x: from.x,
		from_y: from.y,
		radius: r,
	};
	if (feather > 0) stamp.feather = Math.min(feather, r);
	return { op: "layer.spot_heal", args: { layer_id: layerId, ...stamp } };
}
