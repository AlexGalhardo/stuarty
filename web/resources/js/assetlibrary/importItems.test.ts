import { describe, expect, test } from "vitest";

import {
	itemName,
	itemSize,
	itemsOfFiles,
	itemsOfPaths,
	itemType,
} from "./importItems";

describe("the items of an import", () => {
	test("a path is labelled by its base name, never by its directory", () => {
		const [unix, windows] = itemsOfPaths([
			"/home/ana/Music/theme.wav",
			String.raw`C:\Users\ana\Music\theme2.wav`,
		]);
		expect(itemName(unix)).toBe("theme.wav");
		expect(itemName(windows)).toBe("theme2.wav");
		expect(itemSize(unix)).toBeNull();
		expect(itemType(unix)).toBe("");
	});

	test("a file keeps the name, the type and the size the browser gave it", () => {
		const file = new File(["abc"], "cover.png", { type: "image/png" });
		const [item] = itemsOfFiles([file]);
		expect(itemName(item)).toBe("cover.png");
		expect(itemType(item)).toBe("image/png");
		expect(itemSize(item)).toBe(3);
	});
});
