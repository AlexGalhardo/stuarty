import { describe, expect, test } from "vitest";

import { beatMontage } from "./builders";

const clip = (id: string, track: string, start: number) => ({
	id,
	type: "clip",
	track,
	start,
});
const music = (id: string, start: number, beats: number) => ({
	id,
	type: "audio",
	track: "a",
	start,
	markers: Array.from({ length: beats }, () => ({})),
});

describe("Sync clips to beats", () => {
	const items = [
		clip("b", "main", 60),
		clip("a", "main", 0),
		clip("over", "top", 10),
		music("plain", 0, 1),
		music("song", 5, 8),
		music("other", 40, 8),
	];

	test("takes the selected clips in the order they play, and no other", () => {
		expect(beatMontage(items, ["b", "over"])).toEqual({
			music: "song",
			clips: ["over", "b"],
		});
	});

	test("with no clip selected takes the fullest track, not the clips over it", () => {
		expect(beatMontage(items, [])).toEqual({
			music: "song",
			clips: ["a", "b"],
		});
	});

	test("takes the music asked for, else the selected one, and only with beats", () => {
		expect(beatMontage(items, ["other"]).music).toBe("other");
		expect(beatMontage(items, ["other"], "song").music).toBe("song");
		expect(beatMontage(items, [], "plain").music).toBeUndefined();
	});
});
