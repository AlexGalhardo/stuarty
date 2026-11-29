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
