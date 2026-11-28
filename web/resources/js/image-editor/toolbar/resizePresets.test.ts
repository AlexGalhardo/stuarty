import { describe, expect, it } from "vitest";

import {
	clampSide,
	MAX_CANVAS,
	presetFor,
	RESIZE_PRESETS,
	resizeArgs,
} from "./resizePresets";

describe("the formats of Magic Resize", () => {
	it("holds the social formats of the creators, as the presets of the product", () => {
		const sizes = RESIZE_PRESETS.map((p) => `${p.width}x${p.height}`);
		expect(sizes).toEqual([
			"1280x720",
			"1080x1080",
			"1080x1350",
			"1080x1920",
			"1584x396",
		]);
	});

	it("names the preset of a size, or custom", () => {
		expect(presetFor(1080, 1920)).toBe("story");
		expect(presetFor(1000, 1000)).toBe("custom");
	});

	it("holds a typed side to a whole number from 1 to the largest canvas", () => {
		expect(clampSide("1080")).toBe(1080);
		expect(clampSide("1080.6")).toBe(1081);
		expect(clampSide("99999")).toBe(MAX_CANVAS);
		expect(clampSide("")).toBe(0);
		expect(clampSide("abc")).toBe(0);
		expect(clampSide("-5")).toBe(0);
	});

	it("makes the command, and none for a size that is not one or is the one it has", () => {
		const current = { width: 1280, height: 720 };
		expect(resizeArgs(1080, 1920, null, current)).toEqual({
			width: 1080,
			height: 1920,
		});
		expect(resizeArgs(1080, 1080, 20, current)).toEqual({
			width: 1080,
			height: 1080,
			margin: 20,
		});
		expect(resizeArgs(1280, 720, null, current)).toBeNull();
		expect(resizeArgs(0, 720, null, current)).toBeNull();
	});
});
