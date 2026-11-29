import type { Page } from "@playwright/test";

import { ensureAccount, signInWithPassword } from "../support/account";
import { caller, expect, home, seedProject, test } from "./helpers";

// VV-452 (SDD-025 section 21.8): a machine with no capture helper is a normal place, so the Record page and the
// record dialog of the editor offer the browser recorder there with no failed request and no console error. The
// server is the real one, with no helper (STUARTY_CAPTURE_HELPER unset) and no route is mocked: the page learns
// whether native capture is here from the list of recordings, and asks the sources only when it is.

interface Watch {
	sources: string[];
	problems: string[];
}

function watch(page: Page): Watch {
	const seen: Watch = { sources: [], problems: [] };
	page.on("request", (request) => {
		if (new URL(request.url()).pathname === "/api/v1/recording/sources") {
			seen.sources.push(request.method());
		}
	});
	page.on("response", (response) => {
		if (response.status() >= 400) {
			seen.problems.push(`${response.status()} ${response.url()}`);
		}
	});
	page.on("console", (message) => {
		if (message.type() === "error") seen.problems.push(message.text());
	});
	page.on("pageerror", (error) => seen.problems.push(error.message));
	return seen;
}

async function signInAsPerson(page: Page): Promise<void> {
	await ensureAccount(page.request, home);
	await signInWithPassword(page);
}

// What the service says about native capture on this server, read from the same answer the pages read.
async function nativeCapture(
	page: Page,
): Promise<{ available: boolean; reason?: string }> {
	const call = await caller(page.request);
	const list = await call("GET", "/recordings");
	return list.capture as { available: boolean; reason?: string };
}

async function expectTheRightCalls(page: Page, seen: Watch): Promise<void> {
	const capture = await nativeCapture(page);
	const step = page.locator("[data-record-step]");
	if (capture.available) {
		// capture is here: one call for the sources, the native picker and no browser recorder
		await expect(step).toHaveAttribute("data-record-step", "pick");
		expect(seen.sources).toEqual(["GET"]);
	} else {
		// no capture here: the browser records, and the sources were never asked for
		await expect(step).toHaveAttribute("data-record-step", "browser");
		await expect(page.locator("[data-record-browser]")).toBeVisible();
		expect(seen.sources).toEqual([]);
	}
	expect(seen.problems).toEqual([]);
}

test.describe("native capture is not here", () => {
	test("the Record page offers the browser with no request that fails", async ({
		page,
	}) => {
		const seen = watch(page);
		await signInAsPerson(page);
		await page.goto("/record");
		await expect(page.locator("[data-record-step]")).toBeVisible();
		await expectTheRightCalls(page, seen);
	});

	test("the record dialog of the editor offers the browser with no request that fails", async ({
		page,
		request,
	}) => {
		const seeded = await seedProject(request, { tracks: 0, assets: 1 });
		const seen = watch(page);
		await signInAsPerson(page);
		await page.goto(`/editor/${seeded.id}`);
		await page.locator("[data-import-open]").click();
		await page.locator("[data-record-open]").click();
		await expect(page.locator("[data-record-step]")).toBeVisible();
		await expectTheRightCalls(page, seen);
	});
});

// What no server of these specs can be: one whose helper is there (and is slow, or fails), and one older than
// `capture`. The answers of the service are mocked; nothing here starts a capture.
test.describe("the sources are asked", () => {
	const sourcesOf = (display: string) => ({
		displays: [{ id: "d1", name: display, width: 1920, height: 1080 }],
		windows: [],
		microphones: [],
		cameras: [],
		system_audio: false,
	});
	const kept = {
		recording_id: "rec_0000000001",
		project_id: "prj_0000000077",
		project: { name: "Kept take", standalone: false },
		state: "ready",
		review: "dismissed",
		source: { kind: "display", name: "Display 1" },
		fps: 30,
		duration_ms: 1400,
		bytes: 800,
		frames: 42,
		dropped: 0,
		tracks: [],
		pauses: [],
		marks: [],
		proposals: [],
	};

	test("a helper that fails keeps the recent takes on the page, and the person can try again", async ({
		page,
	}) => {
		let failing = true;
		let answer = (): void => undefined;
		const held = new Promise<void>((resolve) => {
			answer = resolve;
		});
		await page.route("**/api/v1/recordings", (route) =>
			route.fulfill({
				json: { recordings: [kept], capture: { available: true } },
			}),
		);
		await page.route("**/api/v1/recording/sources", async (route) => {
			await held;
			await route.fulfill(
				failing
					? {
							status: 500,
							json: {
								code: "E_CAPTURE_FAILED",
								message: "The helper stopped",
								details: { reason: "helper_lost" },
							},
						}
					: { json: sourcesOf("Display 1") },
			);
		});
		await page.goto("/record");
		const step = page.locator("[data-record-step]");
		const take = page.locator(`[data-record-take="${kept.recording_id}"]`);
		// the helper has not answered yet, and the takes do not wait for it
		await expect(take).toBeVisible();
		await expect(step).toHaveAttribute("data-record-step", "loading");

		answer();
		await expect(page.getByRole("alert")).toBeVisible();
		await expect(take).toBeVisible();
		await expect(page.locator("[data-record-browser]")).toHaveCount(0);

		failing = false;
		await page.getByRole("button", { name: "Try again" }).click();
		await expect(step).toHaveAttribute("data-record-step", "pick");
	});

	test("a take opened while the helper is asked stays on the page when it answers", async ({
		page,
	}) => {
		let answer = (): void => undefined;
		const held = new Promise<void>((resolve) => {
			answer = resolve;
		});
		await page.route("**/api/v1/recordings", (route) =>
			route.fulfill({
				json: { recordings: [kept], capture: { available: true } },
			}),
		);
		await page.route(`**/api/v1/recordings/${kept.recording_id}`, (route) =>
			route.fulfill({ json: kept }),
		);
		await page.route("**/api/v1/recording/sources", async (route) => {
			await held;
			await route.fulfill({ json: sourcesOf("Display 1") });
		});
		await page.goto("/record");
		await page
			.locator(`[data-record-take="${kept.recording_id}"]`)
			.getByRole("button", { name: "Open take" })
			.click();
		const step = page.locator("[data-record-step]");
		await expect(step).toHaveAttribute("data-record-step", "review");

		const answered = page.waitForResponse("**/api/v1/recording/sources");
		answer();
		await (await answered).finished();
		// the page has read the answer once it has drawn another frame
		await page.evaluate(
			() =>
				new Promise((resolve) =>
					requestAnimationFrame(() => requestAnimationFrame(resolve)),
				),
		);
		await expect(step).toHaveAttribute("data-record-step", "review");
	});

	test("a server older than the answer about capture is asked for its sources", async ({
		page,
	}) => {
		let older = { json: sourcesOf("Display 1") } as Parameters<
			import("@playwright/test").Route["fulfill"]
		>[0];
		let asked = 0;
		await page.route("**/api/v1/recordings", (route) =>
			route.fulfill({ json: { recordings: [] } }),
		);
		await page.route("**/api/v1/recording/sources", (route) => {
			asked += 1;
			return route.fulfill(older);
		});
		await page.goto("/record");
		const step = page.locator("[data-record-step]");
		await expect(step).toHaveAttribute("data-record-step", "pick");
		expect(asked).toBe(1);

		older = {
			status: 503,
			json: {
				code: "E_CAPTURE_UNAVAILABLE",
				message: "No helper",
				details: { reason: "helper_missing" },
			},
		};
		await page.reload();
		await expect(step).toHaveAttribute("data-record-step", "browser");
		expect(asked).toBe(2);
	});

	test("the dialog opened again never shows the sources of the opening before", async ({
		page,
		request,
	}) => {
		const seeded = await seedProject(request, { tracks: 0, assets: 1 });
		let answerFirst = (): void => undefined;
		const first = new Promise<void>((resolve) => {
			answerFirst = resolve;
		});
		let asked = 0;
		// the editor adds its timeline to every request of the project
		await page.route(/\/api\/v1\/projects\/[^/]+\/recordings(\?|$)/, (route) =>
			route.fulfill({ json: { recordings: [], capture: { available: true } } }),
		);
		await page.route("**/api/v1/recording/sources", async (route) => {
			asked += 1;
			if (asked > 1) {
				await route.fulfill({ json: sourcesOf("Display now") });
				return;
			}
			await first;
			await route.fulfill({ json: sourcesOf("Display before") });
		});
		await page.goto(`/editor/${seeded.id}`);
		await page.locator("[data-import-open]").click();
		await page.locator("[data-record-open]").click();
		await expect.poll(() => asked).toBe(1);
		await page.keyboard.press("Escape");
		await expect(page.locator("[data-record-step]")).toHaveCount(0);
		await page.locator("[data-record-open]").click();
		const step = page.locator("[data-record-step]");
		await expect(step).toHaveAttribute("data-record-step", "pick");
		await expect(step).toContainText("Display now");

		const late = page.waitForResponse("**/api/v1/recording/sources");
		answerFirst();
		await (await late).finished();
		await page.evaluate(
			() =>
				new Promise((resolve) =>
					requestAnimationFrame(() => requestAnimationFrame(resolve)),
				),
		);
		await expect(step).toContainText("Display now");
		await expect(step).not.toContainText("Display before");
	});
});
