import { afterEach, describe, expect, test, vi } from "vitest";

import { fetchPeaks, LIBRARY_SOURCE } from "./peaks";

describe("the peaks of a file", () => {
	afterEach(() => {
		vi.unstubAllGlobals();
	});

	test("come from the project route, or by hash for a file only the library keeps", async () => {
		const asked: string[] = [];
		vi.stubGlobal("fetch", async (url: string) => {
			asked.push(url);
			return new Response(new ArrayBuffer(8), { status: 200 });
		});
		const hash = `sha256:${"c".repeat(64)}`;
		await fetchPeaks("prj_1234567890", "ast_1");
		await fetchPeaks(LIBRARY_SOURCE, hash);
		expect(asked).toEqual([
			"/api/v1/projects/prj_1234567890/media/ast_1/peaks",
			`/api/v1/assets/sha256%3A${"c".repeat(64)}/peaks`,
		]);
	});
});
