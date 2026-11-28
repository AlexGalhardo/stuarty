import { describe, expect, it } from "vitest";

import { luma, SCOPE_HEIGHT, SCOPE_WIDTH, scopePicture } from "./scopes";

function solid(width: number, height: number, r: number, g: number, b: number) {
	const pixels = new Uint8ClampedArray(width * height * 4);
	for (let i = 0; i < pixels.length; i += 4) {
		pixels[i] = r;
		pixels[i + 1] = g;
		pixels[i + 2] = b;
		pixels[i + 3] = 255;
	}
	return pixels;
}

// The brightest row of a column of an RGBA scope picture.
function brightestRow(
	picture: Uint8ClampedArray,
	column: number,
	channel: number,
): number {
	let best = -1;
	let bestValue = 0;
	for (let y = 0; y < SCOPE_HEIGHT; y++) {
		const value = picture[(y * SCOPE_WIDTH + column) * 4 + channel] ?? 0;
		if (value > bestValue) {
			best = y;
			bestValue = value;
		}
	}
	return best;
}

describe("scopes", () => {
	it("the luma of grey is the grey", () => {
		expect(luma(128, 128, 128)).toBe(128);
		expect(luma(0, 0, 0)).toBe(0);
		expect(luma(255, 255, 255)).toBe(255);
	});

	it("a waveform puts a grey frame on one line, higher for a lighter grey", () => {
		const dark = scopePicture("waveform", solid(64, 64, 40, 40, 40), 64, 64);
		const light = scopePicture(
			"waveform",
			solid(64, 64, 200, 200, 200),
			64,
			64,
		);
		expect(dark.length).toBe(SCOPE_WIDTH * SCOPE_HEIGHT * 4);
		const darkRow = brightestRow(dark, 100, 0);
		const lightRow = brightestRow(light, 100, 0);
		expect(darkRow).toBeGreaterThan(lightRow);
		expect(lightRow).toBeGreaterThan(0);
	});

	it("a parade separates the channels: a red frame lights only the red third", () => {
		const picture = scopePicture("parade", solid(48, 48, 255, 0, 0), 48, 48);
		const third = Math.floor(SCOPE_WIDTH / 3);
		const redPanel = brightestRow(picture, 10, 0);
		expect(redPanel).toBeGreaterThanOrEqual(0);
		// In the green panel red is at the bottom (value 0) and the green channel stays dark at the top.
		expect(brightestRow(picture, third + 10, 1)).toBeGreaterThan(
			SCOPE_HEIGHT - 4,
		);
		expect(picture[(redPanel * SCOPE_WIDTH + 10) * 4 + 1]).toBeLessThan(
			picture[(redPanel * SCOPE_WIDTH + 10) * 4] ?? 0,
		);
	});

	it("a vectorscope puts grey in the middle and red above it", () => {
		const grey = scopePicture(
			"vectorscope",
			solid(32, 32, 128, 128, 128),
			32,
			32,
		);
		const red = scopePicture("vectorscope", solid(32, 32, 255, 0, 0), 32, 32);
		const middle = (SCOPE_WIDTH >> 1) + 0;
		expect(brightestRow(grey, middle, 0)).toBeGreaterThan(55);
		expect(brightestRow(grey, middle, 0)).toBeLessThan(72);
		expect(brightestRow(red, middle, 0)).toBe(-1);
		const redRow = brightestRow(red, middle - 19, 0);
		expect(redRow).toBeGreaterThanOrEqual(0);
		expect(redRow).toBeLessThan(20);
	});
});
