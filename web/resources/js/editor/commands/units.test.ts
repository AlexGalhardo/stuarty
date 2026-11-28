import { describe, expect, test } from "vitest";

import {
	displayDuration,
	displayEnd,
	displayInPoint,
	displayStart,
	firstPictureMs,
	formatSeconds,
	formatTime,
	localizeDecimalInput,
	normalizeTimeInput,
	rampLevel,
	rampSpeed,
	soundSpan,
	sourceRangeMs,
	speedText,
	timeToFrame,
	wheelChannels,
	wheelPoint,
} from "./units";

const ok = (value: string) => ({ ok: true, value });
const no = { ok: false };

describe("normalizeTimeInput", () => {
	test("rejects empty, words, four parts, negatives and spaces", () => {
		for (const raw of [
			"",
			"  ",
			"abc",
			"1:2:3:4",
			"-1",
			"-1s",
			"1 2",
			"12.5.1",
		])
			expect(normalizeTimeInput(raw, "s")).toEqual(no);
	});

	test("a bare number gets the default unit (T8)", () => {
		expect(normalizeTimeInput("12.5", "s")).toEqual(ok("12.5s"));
		expect(normalizeTimeInput("12", "f")).toEqual(ok("12f"));
		expect(normalizeTimeInput(" 3 ", "s")).toEqual(ok("3s"));
	});

	test("a decimal with the unit f is rejected, as SDD-012 12.2 says", () => {
		expect(normalizeTimeInput("12.5", "f")).toEqual(no);
		expect(normalizeTimeInput("12.5f", "s")).toEqual(no);
	});

	test("the three forms of SDD-002 A.4 pass through unchanged", () => {
		for (const raw of [
			"12.5s",
			"0.04s",
			"375f",
			"00:12.500",
			"01:02.5",
			"00:00:12.500",
		])
			expect(normalizeTimeInput(raw, "s")).toEqual(ok(raw));
	});

	test("timecode parts are bounded and the unit must be s or f", () => {
		expect(normalizeTimeInput("00:75.000", "s")).toEqual(no);
		expect(normalizeTimeInput("01:75:00", "s")).toEqual(no);
		expect(normalizeTimeInput("500ms", "s")).toEqual(no);
		expect(normalizeTimeInput("12.5S", "s")).toEqual(no);
	});
});

describe("localizeDecimalInput", () => {
	test("only pt-BR turns the first comma into a point", () => {
		expect(localizeDecimalInput("12,5", "pt-BR")).toBe("12.5");
		expect(localizeDecimalInput("00:12,500", "pt-BR")).toBe("00:12.500");
		expect(localizeDecimalInput("12,5", "en")).toBe("12,5");
		expect(normalizeTimeInput(localizeDecimalInput("12,5s", "pt-BR"))).toEqual(
			ok("12.5s"),
		);
		expect(normalizeTimeInput(localizeDecimalInput("12,5", "en"))).toEqual(no);
	});
});

describe("display", () => {
	const fps = { num: 30, den: 1 };
	test("formatTime in the three modes", () => {
		expect(formatTime(375, fps, "frames")).toBe("375f");
		expect(formatTime(375, fps, "seconds")).toBe("12.500s");
		expect(formatTime(375, fps, "timecode")).toBe("00:12.500");
		expect(formatTime(30 * 3725, fps, "timecode")).toBe("01:02:05.000");
		expect(formatTime(1, { num: 30000, den: 1001 }, "seconds")).toBe("0.033s");
	});

	test("formatSeconds never goes through frames", () => {
		expect(formatSeconds(12.5, "seconds")).toBe("12.500s");
		expect(formatSeconds(62.5, "timecode")).toBe("01:02.500");
		expect(formatSeconds(12.5, "frames")).toBe("12.500s");
	});
});

describe("item times", () => {
	const fps = { num: 30, den: 1 };
	const item = { start: 30, duration: 180, source_in: 36 };
	test("start, end, duration and in point", () => {
		expect(displayStart(item, fps, "timecode")).toBe("00:01.000");
		expect(displayEnd(item, fps, "timecode")).toBe("00:07.000");
		expect(displayDuration(item, fps, "seconds")).toBe("6.000s");
		expect(displayInPoint(item, fps, "frames")).toBe("36f");
		expect(displayInPoint({ start: 0, duration: 1 }, fps, "frames")).toBe("0f");
	});
});

describe("speedText", () => {
	test("shows the number of the field, one at normal speed", () => {
		expect(speedText(undefined)).toBe("1");
		expect(speedText({ num: 3, den: 2 })).toBe("1.5");
		expect(speedText({ num: 1, den: 3 })).toBe("0.333");
		expect(speedText({ num: 4, den: 1 })).toBe("4");
	});
});

describe("sourceRangeMs and firstPictureMs", () => {
	const clip = { source_in: 60, duration: 30, speed: { num: 2, den: 1 } };

	test("the range has a margin and no instant of a box in it", () => {
		expect(sourceRangeMs(clip, { num: 30, den: 1 })).toEqual({
			start_ms: 1500,
			end_ms: 4500,
		});
		expect(firstPictureMs(clip, { num: 30, den: 1 })).toBe(2000);
	});
});

describe("the colour wheel", () => {
	const none = { r: 0, g: 0, b: 0 };

	test("red is at the right and the middle is no tint", () => {
		expect(wheelPoint(none)).toEqual({ x: 0, y: 0 });
		expect(wheelChannels({ x: 1, y: 0 }, none)).toEqual({
			r: 100,
			g: -50,
			b: -50,
		});
		expect(wheelChannels({ x: 0, y: 0 }, { r: 30, g: 0, b: 0 })).toEqual({
			r: 10,
			g: 10,
			b: 10,
		});
	});

	test("a point comes back from its channels, whatever their mean", () => {
		for (const point of [
			{ x: 0.5, y: 0.2 },
			{ x: -0.3, y: -0.4 },
		]) {
			const back = wheelPoint(wheelChannels(point, { r: 20, g: 20, b: 20 }));
			expect(back.x).toBeCloseTo(point.x, 1);
			expect(back.y).toBeCloseTo(point.y, 1);
		}
	});

	test("a point outside the wheel is its edge and the channels keep their limits", () => {
		expect(wheelChannels({ x: 5, y: 0 }, none)).toEqual(
			wheelChannels({ x: 1, y: 0 }, none),
		);
		expect(wheelChannels({ x: 1, y: 0 }, { r: 90, g: 90, b: 90 }).r).toBe(100);
	});
});

describe("the chart and the sound of a clip", () => {
	test("half and double are as far from normal speed", () => {
		expect(rampLevel(1, 0.25, 16)).toBeCloseTo(1 / 3);
		expect(rampLevel(2, 0.25, 16) - rampLevel(1, 0.25, 16)).toBeCloseTo(
			rampLevel(1, 0.25, 16) - rampLevel(0.5, 0.25, 16),
		);
		expect(rampSpeed({ speed: 1, easing: "ease_in" }, { speed: 9 }, 0.5)).toBe(
			2,
		);
	});

	test("the sound passes the picture by its J and its L cut", () => {
		expect(
			soundSpan({ start: 100, duration: 60, audio_lead: 15, audio_tail: 30 }),
		).toEqual({ start: 85, length: 105 });
		expect(soundSpan({ start: 100, duration: 60 })).toEqual({
			start: 100,
			length: 60,
		});
	});
});

describe("timeToFrame (VV-127)", () => {
	const fps = { num: 30, den: 1 };

	test("reads seconds, frames and timecodes", () => {
		expect(timeToFrame("67s", fps)).toBe(2010);
		expect(timeToFrame("67", fps)).toBe(2010);
		expect(timeToFrame("12.5s", fps)).toBe(375);
		expect(timeToFrame("90f", fps)).toBe(90);
		expect(timeToFrame("01:07.000", fps)).toBe(2010);
		expect(timeToFrame("1:00:00", fps)).toBe(108000);
	});

	test("rounds on a fractional rate and refuses what is not a time", () => {
		expect(timeToFrame("1s", { num: 30000, den: 1001 })).toBe(30);
		expect(timeToFrame("abc", fps)).toBeNull();
		expect(timeToFrame("", fps)).toBeNull();
	});
});
