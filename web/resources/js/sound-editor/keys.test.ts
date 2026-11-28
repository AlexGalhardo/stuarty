import { describe, expect, test } from "vitest";

import { nudgeSamples, shortcutOf } from "./keys";

const key = (
	k: string,
	extra: Partial<Parameters<typeof shortcutOf>[0]> = {},
) =>
	shortcutOf({
		key: k,
		ctrlKey: false,
		metaKey: false,
		shiftKey: false,
		altKey: false,
		...extra,
	});

describe("the keys of the Sound Editor", () => {
	test("each key of SDD-012 section 26.2 stands for its command", () => {
		expect(key(" ")).toBe("play");
		expect(key("s")).toBe("split");
		expect(key("S")).toBe("split");
		expect(key("m")).toBe("marker");
		expect(key("z", { ctrlKey: true })).toBe("undo");
		expect(key("z", { metaKey: true })).toBe("undo");
		expect(key("Z", { ctrlKey: true, shiftKey: true })).toBe("redo");
		expect(key("ArrowLeft")).toBe("back");
		expect(key("ArrowRight", { shiftKey: true })).toBe("forward_far");
	});

	test("other keys and other modifiers are left to the browser", () => {
		expect(key("x")).toBeNull();
		expect(key("s", { ctrlKey: true })).toBeNull();
		expect(key("s", { altKey: true })).toBeNull();
		expect(key("Delete")).toBeNull();
	});

	test("an arrow moves the playhead by one pixel of the zoom, ten with Shift", () => {
		expect(nudgeSamples(48000, 80, false)).toBe(600);
		expect(nudgeSamples(48000, 80, true)).toBe(6000);
		expect(nudgeSamples(48000, 100000, false)).toBe(1);
	});
});
