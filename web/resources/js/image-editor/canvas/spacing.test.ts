import { describe, expect, it } from "vitest";

import { spacingSnap } from "./spacing";

const box = (x: number, y: number, w = 100, h = 50) => ({
	x,
	y,
	w,
	h,
	rotation: 0,
});

describe("spacingSnap", () => {
	it("snaps to equal gaps between two neighbours on a row and draws both", () => {
		// 0..100 and 400..500 with a 100 wide layer between: the equal gap is 100, so the layer goes to x = 200
		const out = spacingSnap(box(203, 0), [box(0, 0), box(400, 0)], 6);
		expect(out.dx).toBe(-3);
		expect(out.dy).toBe(0);
		expect(out.gaps).toEqual([
			{ axis: "x", from: 100, to: 200, at: 25 },
			{ axis: "x", from: 300, to: 400, at: 25 },
		]);
	});

	it("does nothing outside the tolerance", () => {
		expect(spacingSnap(box(215, 0), [box(0, 0), box(400, 0)], 6)).toEqual({
			dx: 0,
			dy: 0,
			gaps: [],
		});
	});

	it("ignores layers that are not on the same row", () => {
		expect(
			spacingSnap(box(203, 300), [box(0, 0), box(400, 0)], 6).gaps,
		).toEqual([]);
	});

	it("needs a neighbour on each side", () => {
		expect(spacingSnap(box(203, 0), [box(0, 0)], 6).gaps).toEqual([]);
	});

	it("works on a column and can leave an axis alone", () => {
		const column = spacingSnap(
			box(0, 123, 50, 100),
			[box(0, 0, 50, 50), box(0, 300, 50, 50)],
			6,
		);
		expect(column.dy).toBe(2);
		expect(column.dx).toBe(0);
		expect(column.gaps.every((g) => g.axis === "y")).toBe(true);
		const skipped = spacingSnap(box(203, 0), [box(0, 0), box(400, 0)], 6, {
			x: true,
			y: false,
		});
		expect(skipped.gaps).toEqual([]);
	});
});
