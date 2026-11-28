import { describe, expect, it } from "vitest";

import type { Layer } from "../api/types";
import {
	addStrokeOp,
	brushPixels,
	fitRadius,
	healOp,
	MAX_STROKE_POINTS,
	retouchRegion,
	strokeOf,
	thin,
	toBoxThousandths,
	toSource,
} from "./brush";

const box = { x: 100, y: 50, w: 400, h: 200 };

describe("toBoxThousandths", () => {
	it("maps a point of the canvas into the box in thousandths", () => {
		expect(toBoxThousandths({ x: 300, y: 150 }, box)).toEqual({
			x: 500,
			y: 500,
		});
		expect(toBoxThousandths({ x: 100, y: 50 }, box)).toEqual({ x: 0, y: 0 });
		expect(toBoxThousandths({ x: 500, y: 250 }, box)).toEqual({
			x: 1000,
			y: 1000,
		});
	});

	it("holds a point outside the box to its edge", () => {
		expect(toBoxThousandths({ x: -50, y: 900 }, box)).toEqual({
			x: 0,
			y: 1000,
		});
	});

	it("takes the rotation of the layer back", () => {
		// a layer turned a quarter clockwise: its top edge points right, so the point right of its centre is its top
		const turned = { ...box, rotation: 90 };
		expect(toBoxThousandths({ x: 300 + 100, y: 150 }, turned)).toEqual({
			x: 500,
			y: 0,
		});
	});
});

describe("thin and strokeOf", () => {
	it("drops points that are too close and keeps the end", () => {
		const out = thin([
			{ x: 0, y: 0 },
			{ x: 1, y: 1 },
			{ x: 100, y: 100 },
			{ x: 101, y: 101 },
		]);
		expect(out).toEqual([
			{ x: 0, y: 0 },
			{ x: 101, y: 101 },
		]);
	});

	it("holds a stroke to the points a stroke may have", () => {
		const points = Array.from({ length: 1000 }, (_, i) => ({
			x: Math.min(i, 1000),
			y: 0,
		}));
		const out = thin(points, 0);
		expect(out).toHaveLength(MAX_STROKE_POINTS);
		expect(out[0]).toEqual({ x: 0, y: 0 });
		expect(out[out.length - 1]).toEqual({ x: 999, y: 0 });
	});

	it("marks a hiding stroke and leaves a hard edge out", () => {
		const hide = strokeOf([{ x: 1, y: 1 }], 50, 0, "hide");
		expect(hide.erase).toBe(true);
		expect(hide.feather).toBeUndefined();
		expect(strokeOf([{ x: 1, y: 1 }], 50, 30, "reveal")).toEqual({
			points: [{ x: 1, y: 1 }],
			radius: 50,
			feather: 30,
		});
	});
});

describe("addStrokeOp", () => {
	const layer = (mask?: Layer["mask"]): Layer => ({
		id: "lyr_aaaaaaaaaa",
		kind: "image",
		name: "Photo",
		visible: true,
		opacity: 100,
		x: 0,
		y: 0,
		w: 10,
		h: 10,
		mask,
	});
	const stroke = { points: [{ x: 1, y: 2 }], radius: 40 };

	it("starts a brush from nothing for a reveal and from everything for a hide", () => {
		expect(addStrokeOp(layer(), stroke)?.args).toMatchObject({
			kind: "strokes",
			base: "none",
		});
		expect(
			addStrokeOp(layer(), { ...stroke, erase: true })?.args,
		).toMatchObject({ base: "all" });
	});

	it("sends the strokes the brush has again, with the new one last", () => {
		const first = { points: [{ x: 5, y: 5 }], radius: 10 };
		const op = addStrokeOp(
			layer({ kind: "strokes", base: "all", strokes: [first], invert: true }),
			stroke,
		);
		expect(op?.args).toMatchObject({
			base: "all",
			strokes: [first, stroke],
			invert: true,
		});
	});

	it("says the brush is full", () => {
		const full = Array.from({ length: 64 }, () => stroke);
		expect(
			addStrokeOp(layer({ kind: "strokes", strokes: full }), stroke),
		).toBeNull();
	});
});

describe("the stamp", () => {
	it("maps a point to the pixels of the source through the crop", () => {
		expect(
			toSource({ x: 300, y: 150 }, box, { x: 0, y: 0, w: 1600, h: 900 }),
		).toEqual({ x: 800, y: 450 });
		expect(
			toSource({ x: 100, y: 50 }, box, { x: 200, y: 100, w: 800, h: 400 }),
		).toEqual({ x: 200, y: 100 });
	});

	it("mirrors the point on a flipped layer, whose stamps are drawn before the flip", () => {
		const crop = { x: 0, y: 0, w: 1600, h: 900 };
		// a quarter of the way across the box is three quarters across a picture flipped on x
		expect(toSource({ x: 200, y: 100 }, box, crop, { flip_x: true })).toEqual({
			x: 1200,
			y: 225,
		});
		expect(
			toSource({ x: 200, y: 100 }, box, crop, { flip_x: true, flip_y: true }),
		).toEqual({ x: 1200, y: 675 });
	});

	it("holds the radius so that both discs lie inside the source", () => {
		const source = { w: 100, h: 80 };
		expect(
			fitRadius(
				24,
				[
					{ x: 50, y: 40 },
					{ x: 60, y: 40 },
				],
				source,
			),
		).toBe(24);
		expect(
			fitRadius(
				24,
				[
					{ x: 10, y: 40 },
					{ x: 60, y: 40 },
				],
				source,
			),
		).toBe(10);
		expect(fitRadius(24, [{ x: 0, y: 40 }], source)).toBe(0);
	});

	it("makes the command, or none at an edge", () => {
		const source = { w: 100, h: 80 };
		const id = "lyr_aaaaaaaaaa";
		expect(
			healOp(id, { x: 50, y: 40 }, { x: 20, y: 40 }, 24, 8, source),
		).toEqual({
			op: "layer.spot_heal",
			args: {
				layer_id: id,
				x: 50,
				y: 40,
				from_x: 20,
				from_y: 40,
				radius: 20,
				feather: 8,
			},
		});
		expect(
			healOp(id, { x: 0, y: 0 }, { x: 20, y: 40 }, 24, 8, source),
		).toBeNull();
	});
});

describe("retouchRegion", () => {
	const photo = (extra: Partial<Layer>): Layer => ({
		id: "lyr_aaaaaaaaaa",
		kind: "image",
		name: "Photo",
		visible: true,
		opacity: 100,
		x: 0,
		y: 0,
		w: 10,
		h: 10,
		...extra,
	});
	const mask: Layer["mask"] = {
		kind: "strokes",
		strokes: [
			{ points: [{ x: 100, y: 200 }], radius: 30, erase: true },
			{ points: [{ x: 900, y: 500 }], radius: 40 },
		],
	};

	it("is every stroke of the brush mask, each marking the region", () => {
		expect(retouchRegion(photo({ mask }))).toEqual([
			{ points: [{ x: 100, y: 200 }], radius: 30, erase: false },
			{ points: [{ x: 900, y: 500 }], radius: 40, erase: false },
		]);
	});

	it("mirrors the strokes of a flipped layer onto the picture", () => {
		expect(retouchRegion(photo({ mask, flip_x: true }))[0]?.points).toEqual([
			{ x: 900, y: 200 },
		]);
		expect(retouchRegion(photo({ mask, flip_y: true }))[1]?.points).toEqual([
			{ x: 900, y: 500 },
		]);
	});

	it("is nothing without a brush mask", () => {
		expect(retouchRegion(photo({}))).toEqual([]);
		expect(retouchRegion(undefined)).toEqual([]);
	});
});

describe("brushPixels", () => {
	it("is a fraction of the shorter side", () => {
		expect(brushPixels(100, box)).toBe(20);
	});
});
