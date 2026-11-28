import type { LayerGeometry } from "./types";

export interface Size {
	width: number;
	height: number;
}

interface Point {
	x: number;
	y: number;
}

// A rectangle in percent of the whole source picture: what the box of a motion
// track is given in.
export interface SourceBox {
	x: number;
	y: number;
	width: number;
	height: number;
}

type Source = NonNullable<LayerGeometry["source"]>;

const turned = (p: Point, degrees: number): Point => {
	const angle = (degrees * Math.PI) / 180;
	const cos = Math.cos(angle);
	const sin = Math.sin(angle);
	return { x: p.x * cos - p.y * sin, y: p.x * sin + p.y * cos };
};

const mirrored = (p: Point, source: Source): Point => ({
	x: source.flipX ? -p.x : p.x,
	y: source.flipY ? -p.y : p.y,
});

// Where a point of the canvas (project pixels) is in the source, in source
// pixels, and back: the placement the plan gives the layer, read the other way
// round, like `hitTest`. Screen arithmetic: it decides nothing about the edit.
function pointInSource(g: LayerGeometry, source: Source, p: Point): Point {
	const [cx, cy, cw, ch] = source.crop;
	const local = mirrored(
		turned({ x: p.x - g.cx, y: p.y - g.cy }, -g.rotation),
		source,
	);
	return {
		x: cx + cw * (local.x / g.w + 0.5),
		y: cy + ch * (local.y / g.h + 0.5),
	};
}

function pointOnCanvas(g: LayerGeometry, source: Source, p: Point): Point {
	const [cx, cy, cw, ch] = source.crop;
	const local = turned(
		mirrored(
			{
				x: ((p.x - cx) / cw - 0.5) * g.w,
				y: ((p.y - cy) / ch - 0.5) * g.h,
			},
			source,
		),
		g.rotation,
	);
	return { x: local.x + g.cx, y: local.y + g.cy };
}

const corners = (a: Point, b: Point): Point[] => [
	a,
	{ x: b.x, y: a.y },
	b,
	{ x: a.x, y: b.y },
];

function bounds(points: readonly Point[]): {
	x: number;
	y: number;
	width: number;
	height: number;
} {
	const xs = points.map((p) => p.x);
	const ys = points.map((p) => p.y);
	const x = Math.min(...xs);
	const y = Math.min(...ys);
	return { x, y, width: Math.max(...xs) - x, height: Math.max(...ys) - y };
}

const percent = (value: number, side: number): number =>
	Math.round(Math.min(Math.max(value / side, 0), 1) * 1000) / 10;

// The box a person drew between two points of the canvas, over a media layer,
// in percent of its source and inside it; null when it is off the picture or
// too small to follow.
export function drawnBox(
	g: LayerGeometry,
	size: Size,
	from: Point,
	to: Point,
): SourceBox | null {
	const { source } = g;
	if (source === undefined || g.w === 0 || g.h === 0) return null;
	const drawn = bounds(
		corners(from, to).map((p) => pointInSource(g, source, p)),
	);
	const x = percent(drawn.x, size.width);
	const y = percent(drawn.y, size.height);
	const right = percent(drawn.x + drawn.width, size.width);
	const bottom = percent(drawn.y + drawn.height, size.height);
	const box = {
		x,
		y,
		width: Math.round((right - x) * 10) / 10,
		height: Math.round((bottom - y) * 10) / 10,
	};
	return box.width < 1 || box.height < 1 ? null : box;
}

// The rectangle of the canvas, in project pixels, that shows a box of the source.
export function shownBox(
	g: LayerGeometry,
	size: Size,
	box: SourceBox,
): { x: number; y: number; width: number; height: number } | null {
	const { source } = g;
	if (source === undefined || source.crop[2] === 0 || source.crop[3] === 0) {
		return null;
	}
	const at = (x: number, y: number): Point => ({
		x: (x * size.width) / 100,
		y: (y * size.height) / 100,
	});
	return bounds(
		corners(at(box.x, box.y), at(box.x + box.width, box.y + box.height)).map(
			(p) => pointOnCanvas(g, source, p),
		),
	);
}
