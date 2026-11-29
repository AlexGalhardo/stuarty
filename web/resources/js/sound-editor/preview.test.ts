import { describe, expect, test } from "vitest";

import type { SoundDocument } from "./api/types";
import { hasMix, mixStart } from "./preview";

function sound(clips: number): SoundDocument {
	return {
		duration_ms: clips * 6000,
		document: {
			tracks: [{ clips: [] }, { clips: Array.from({ length: clips }) }],
		},
	} as unknown as SoundDocument;
}

describe("what the page asks the preview for", () => {
	test("a sound that is not read yet, or has no clip, has no mix", () => {
		expect(hasMix(null)).toBe(false);
		expect(hasMix(sound(0))).toBe(false);
		expect(hasMix(sound(1))).toBe(true);
	});

	test("a take has the mix under it only where there is one", () => {
		expect(mixStart(null, 0)).toBeNull();
		expect(mixStart(sound(0), 0)).toBeNull();
		expect(mixStart(sound(1), 0)).toBe(0);
		expect(mixStart(sound(1), 5.99)).toBe(5.99);
		expect(mixStart(sound(1), 6)).toBeNull();
		expect(mixStart(sound(1), 9)).toBeNull();
	});
});
