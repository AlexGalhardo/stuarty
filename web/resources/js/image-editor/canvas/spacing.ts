import type { Box } from "./gestures";

// Equal spacing while a layer is dragged (epic 114, smart guides): when the layer sits between two others on a
// row, or a column, and the gaps on both sides are within the tolerance of each other, it snaps to the position
// where they are equal, and the gaps are drawn. What it decides is a position; the screen sends it with
// layer.transform like any other drag (ADR-0007).

export interface Gap {
	// The axis the gap is measured on and its two ends in canvas pixels, along that axis; `at` is where it is
	// drawn on the other one.
	axis: "x" | "y";
	from: number;
	to: number;
	at: number;
}

export interface SpacingSnap {
	dx: number;
	dy: number;
	gaps: Gap[];
}

function overlap(a0: number, a1: number, b0: number, b1: number): boolean {
	return a0 < b1 && b0 < a1;
}

// The gaps on one axis. Only the boxes that share a row (or a column) with the moving one count.
function onAxis(
	moving: Box,
	others: readonly Box[],
	axis: "x" | "y",
	tolerance: number,
): { shift: number; gaps: Gap[] } | null {
	const lo = (b: Box): number => (axis === "x" ? b.x : b.y);
	const hi = (b: Box): number => (axis === "x" ? b.x + b.w : b.y + b.h);
	const lo2 = (b: Box): number => (axis === "x" ? b.y : b.x);
	const hi2 = (b: Box): number => (axis === "x" ? b.y + b.h : b.x + b.w);

	const row = others.filter((b) =>
		overlap(lo2(b), hi2(b), lo2(moving), hi2(moving)),
	);
	const before = row.filter((b) => hi(b) <= lo(moving) + tolerance);
	const after = row.filter((b) => lo(b) >= hi(moving) - tolerance);
	if (before.length === 0 || after.length === 0) return null;
	const left = before.reduce((a, b) => (hi(b) > hi(a) ? b : a));
	const right = after.reduce((a, b) => (lo(b) < lo(a) ? b : a));
	const gapBefore = lo(moving) - hi(left);
	const gapAfter = lo(right) - hi(moving);
	if (gapBefore < 0 || gapAfter < 0) return null;
	const shift = (gapAfter - gapBefore) / 2;
	if (Math.abs(shift) > tolerance) return null;
	const at = (lo2(moving) + hi2(moving)) / 2;
	const size = hi(moving) - lo(moving);
	const start = lo(moving) + shift;
	const gap = (gapBefore + gapAfter) / 2;
	return {
		shift,
		gaps: [
			{ axis, from: start - gap, to: start, at },
			{ axis, from: start + size, to: start + size + gap, at },
		],
	};
}

// `moving` is the box being dragged and `others` the boxes of the other visible layers; `tolerance` is in canvas
// pixels (the 6 screen pixels of the snap, over the zoom). An axis already snapped to an edge is left alone.
export function spacingSnap(
	moving: Box,
	others: readonly Box[],
	tolerance: number,
	skip: { x: boolean; y: boolean } = { x: false, y: false },
): SpacingSnap {
	const x = skip.x ? null : onAxis(moving, others, "x", tolerance);
	const y = skip.y ? null : onAxis(moving, others, "y", tolerance);
	return {
		dx: x?.shift ?? 0,
		dy: y?.shift ?? 0,
		gaps: [...(x?.gaps ?? []), ...(y?.gaps ?? [])],
	};
}
