import { describe, expect, it } from "vitest";

import { MAX_STOPS, nextStop, sameStops, withoutStop } from "./gradient";
import { cssStops } from "./ParityFields";

const two = [
	{ offset: 0, color: "#FF0000" },
	{ offset: 1000, color: "#0000FF" },
];

describe("the stops of a gradient", () => {
	it("adds a stop in the widest gap with the colour before it", () => {
		const three = nextStop(two);
		expect(three).toEqual([
			{ offset: 0, color: "#FF0000" },
			{ offset: 500, color: "#FF0000" },
			{ offset: 1000, color: "#0000FF" },
		]);
		expect(nextStop(three).map((s) => s.offset)).toEqual([0, 250, 500, 1000]);
	});

	it("holds the list to 8 and never below 2", () => {
		let list = two;
		for (let i = 0; i < 12; i++) list = nextStop(list);
		expect(list).toHaveLength(MAX_STOPS);
		expect(withoutStop(two, 0)).toEqual(two);
		expect(withoutStop(nextStop(two), 1)).toEqual(two);
	});

	it("tells a list that did not change", () => {
		expect(sameStops(two, [...two])).toBe(true);
		expect(
			sameStops(two, [
				{ offset: 0, color: "#FF0000" },
				{ offset: 900, color: "#0000FF" },
			]),
		).toBe(false);
	});

	it("writes the stops as CSS for the strip", () => {
		expect(cssStops(two)).toBe("#FF0000 0%, #0000FF 100%");
	});
});
