import { describe, expect, test } from "vitest";

import {
	formatTime,
	movedStart,
	percentToSpeed,
	pxToSamples,
	samplesToPx,
	secondsToSamples,
	speedToPercent,
	tickSeconds,
} from "./geometry";

describe("the geometry of the time line", () => {
	test("samples and pixels convert both ways at a rate and a zoom", () => {
		expect(samplesToPx(48000, 48000, 80)).toBe(80);
		expect(pxToSamples(80, 48000, 80)).toBe(48000);
		expect(pxToSamples(-5, 48000, 80)).toBe(0);
	});

	test("a clip dragged left never starts before zero", () => {
		expect(movedStart(1000, -999999, 48000, 80)).toBe(0);
		expect(movedStart(0, 80, 48000, 80)).toBe(48000);
	});

	test("the time reads minutes and seconds", () => {
		expect(formatTime(48000 * 75.5, 48000)).toBe("1:15.50");
	});

	test("the ruler ticks get farther apart as the zoom goes out", () => {
		expect(tickSeconds(800)).toBeLessThan(tickSeconds(10));
	});

	test("fields convert seconds and percent to the units of the core", () => {
		expect(secondsToSamples(0.5, 48000)).toBe(24000);
		expect(percentToSpeed(150)).toBe(1500);
		expect(speedToPercent(1500)).toBe(150);
	});
});
