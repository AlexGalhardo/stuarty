import { describe, expect, test } from "vitest";

import { drawnBox, shownBox } from "./sourceBox";
import type { LayerGeometry } from "./types";

const size = { width: 1920, height: 1080 };

// The middle half of the source (960 by 1080) over a frame of 540 by 960 at
// (300, 500), so a source pixel is 0.5625 by 0.888 pixels of the canvas.
const layer = (
	change: Partial<LayerGeometry> = {},
	flip: { flipX?: boolean; flipY?: boolean } = {},
): LayerGeometry => ({
	item: "itm_a",
	cx: 300,
	cy: 500,
	w: 540,
	h: 960,
	rotation: 0,
	scale: 1,
	opacity: 1,
	source: {
		crop: [480, 0, 960, 1080],
		flipX: flip.flipX ?? false,
		flipY: flip.flipY ?? false,
		seconds: 2,
	},
	...change,
});

describe("the box of a motion track", () => {
	test("is in percent of the whole source, whatever the crop", () => {
		// The left half of the layer, its top half.
		expect(
			drawnBox(layer(), size, { x: 30, y: 20 }, { x: 300, y: 500 }),
		).toEqual({ x: 25, y: 0, width: 25, height: 50 });
	});

	test("does not depend on the corner the drag starts from", () => {
		expect(
			drawnBox(layer(), size, { x: 300, y: 500 }, { x: 30, y: 20 }),
		).toEqual({ x: 25, y: 0, width: 25, height: 50 });
	});

	test("follows a mirrored picture", () => {
		expect(
			drawnBox(
				layer({}, { flipX: true }),
				size,
				{ x: 30, y: 20 },
				{ x: 300, y: 500 },
			),
		).toEqual({ x: 50, y: 0, width: 25, height: 50 });
	});

	test("is null for a click and off the picture", () => {
		expect(
			drawnBox(layer(), size, { x: 100, y: 100 }, { x: 101, y: 101 }),
		).toBeNull();
		expect(
			drawnBox(layer({ cx: 5000 }), size, { x: 10, y: 10 }, { x: 200, y: 200 }),
		).toBeNull();
		const { source: _, ...text } = layer();
		expect(drawnBox(text, size, { x: 0, y: 0 }, { x: 99, y: 99 })).toBeNull();
	});

	test("is drawn back where it was drawn, also mirrored and turned", () => {
		for (const g of [
			layer(),
			layer({}, { flipX: true, flipY: true }),
			layer({ rotation: 90, cx: 500 }),
		]) {
			const box = { x: 40, y: 30, width: 10, height: 20 };
			const shown = shownBox(g, size, box);
			expect(shown).not.toBeNull();
			if (shown === null) continue;
			const back = drawnBox(
				g,
				size,
				{ x: shown.x, y: shown.y },
				{ x: shown.x + shown.width, y: shown.y + shown.height },
			);
			expect(back).toEqual(box);
		}
	});
});
