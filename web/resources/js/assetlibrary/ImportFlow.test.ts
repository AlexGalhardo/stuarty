import { afterEach, describe, expect, test, vi } from "vitest";

import { firstFailure, sendItems } from "./ImportFlow";
import { itemsOfFiles, itemsOfPaths } from "./importItems";

afterEach(() => vi.unstubAllGlobals());

function answer(body: unknown, status = 200): Response {
	return new Response(JSON.stringify(body), {
		status,
		headers: { "Content-Type": "application/json" },
	});
}

const ok = {
	assets: [{ hash: "sha256:aa", name: "a.png", state: "ready" }],
	imported: 1,
	failed: 0,
	save_to_library: true,
	text: "",
};

describe("sending an import", () => {
	test("a file goes to the upload route with the answer of the modal, a path to the import route", async () => {
		const calls: { url: string; method: string; body: unknown }[] = [];
		vi.stubGlobal("fetch", (url: string, init: RequestInit) => {
			calls.push({ url, method: init.method ?? "GET", body: init.body });
			return Promise.resolve(answer(ok));
		});
		const file = new File(["abc"], "cover.png", { type: "image/png" });
		const failure = await sendItems(
			[...itemsOfFiles([file]), ...itemsOfPaths(["/srv/media/b.mp4"])],
			false,
			{ projectId: "prj_a" },
		);
		expect(failure).toBeNull();
		expect(calls).toHaveLength(2);
		expect(calls[0].url).toContain("/assets/upload?");
		expect(calls[0].url).toContain("file_name=cover.png");
		expect(calls[0].url).toContain("save_to_library=false");
		expect(calls[0].url).toContain("project_id=prj_a");
		expect(calls[0].body).toBe(file);
		expect(calls[1].url).toContain("/assets/import");
		expect(JSON.parse(String(calls[1].body))).toEqual({
			paths: ["/srv/media/b.mp4"],
			save_to_library: false,
			project_id: "prj_a",
		});
	});

	test("with no project a file goes to the library, and a refusal is returned as the service said it", async () => {
		vi.stubGlobal("fetch", (url: string) =>
			Promise.resolve(
				url.includes("big")
					? answer(
							{
								code: "E_LIMIT_EXCEEDED",
								message: "too large",
								status: 422,
							},
							422,
						)
					: answer(ok),
			),
		);
		const files = [
			new File(["a"], "big.mp4", { type: "video/mp4" }),
			new File(["b"], "small.png", { type: "image/png" }),
		];
		const failure = await sendItems(itemsOfFiles(files), true);
		expect(failure?.code).toBe("E_LIMIT_EXCEEDED");
	});

	test("the first refusal of an answer is the one that is shown", () => {
		expect(firstFailure({ ...ok })).toBeNull();
		expect(
			firstFailure({
				...ok,
				assets: [
					...ok.assets,
					{
						name: "x",
						state: "failed",
						error: { code: "E_UNSUPPORTED_MEDIA", message: "no" },
					},
				],
			})?.code,
		).toBe("E_UNSUPPORTED_MEDIA");
	});
});
