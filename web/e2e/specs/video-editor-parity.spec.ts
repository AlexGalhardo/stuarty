import type { Page } from "@playwright/test";
import { caller, expect, seedProject, test } from "./helpers";
import { openInspectorTab } from "./sections";

// Epic 115: the controls that bring the video editor close to CapCut, Premiere and Resolve. Each one sends
// the command of its name and shows what the core stored; the analysis ones run a real video_analysis job on a
// generated clip, with the pinned FFmpeg of the run.

interface Posted {
	operations: { op: string; args: Record<string, unknown> }[];
}

function recordEdits(page: Page): Posted[] {
	const posted: Posted[] = [];
	page.on("request", (r) => {
		if (r.method() === "POST" && r.url().endsWith("/edit")) {
			posted.push(r.postDataJSON() as Posted);
		}
	});
	return posted;
}

async function stored(
	page: Page,
	itemId: string,
): Promise<Record<string, unknown>> {
	return page.evaluate((id) => {
		const doc = window.__vv?.document as {
			items: Record<string, Record<string, unknown>>;
		};
		return doc.items[id] ?? {};
	}, itemId);
}

test.describe("video-editor-parity", () => {
	test("a speed ramp preset sends clip.set_speed_ramp and the clip gets the curve", async ({
		page,
		request,
	}) => {
		const seeded = await seedProject(request, { tracks: 1, perTrack: 1 });
		const itemId = seeded.itemIds[0] as string;
		await page.goto(`/editor/${seeded.id}?debug=1`);
		await page.locator(`[data-item-id="${itemId}"]`).click();
		await openInspectorTab(page, "Speed");
		const posted = recordEdits(page);

		await page.locator('[data-speed-ramp-preset="montage"]').click();
		await expect.poll(() => posted.length).toBe(1);
		expect(posted[0]?.operations).toEqual([
			{
				op: "clip.set_speed_ramp",
				args: { item_id: itemId, preset: "montage" },
			},
		]);
		await expect
			.poll(async () => (await stored(page, itemId)).speed_curve)
			.toHaveLength(5);
	});

	test("the creator transitions are in the gallery and each is stored", async ({
		page,
		request,
	}) => {
		const seeded = await seedProject(request, { tracks: 1, perTrack: 1 });
		const itemId = seeded.itemIds[0] as string;
		await page.goto(`/editor/${seeded.id}?debug=1`);
		await page.locator(`[data-item-id="${itemId}"]`).click();
		const posted = recordEdits(page);

		for (const [label, kind] of [
			["Glitch", "glitch"],
			["Light leak", "light_leak"],
			["Whip pan", "whip_pan"],
			["Zoom in", "zoom_in"],
			["Zoom out", "zoom_out"],
			["Slide push", "slide_push"],
		] as const) {
			await page
				.getByLabel("In transition", { exact: true })
				.selectOption({ label });
			await expect
				.poll(
					async () =>
						(await stored(page, itemId)).transition_in as
							| { kind: string }
							| undefined,
				)
				.toMatchObject({ kind });
		}
		expect(posted).toHaveLength(6);
	});

	test("the color wheels send clip.set_color_wheels", async ({
		page,
		request,
	}) => {
		const seeded = await seedProject(request, { tracks: 1, perTrack: 1 });
		const itemId = seeded.itemIds[0] as string;
		await page.goto(`/editor/${seeded.id}?debug=1`);
		await page.locator(`[data-item-id="${itemId}"]`).click();
		await openInspectorTab(page, "Adjust");
		const posted = recordEdits(page);

		const slider = page.getByRole("slider", { name: "Lift blue" });
		await slider.focus();
		for (let i = 0; i < 8; i++) await slider.press("ArrowRight");
		await expect.poll(() => posted.length).toBeGreaterThan(0);
		const last = posted.at(-1)?.operations[0];
		expect(last?.op).toBe("clip.set_color_wheels");
		expect(last?.args).toMatchObject({
			item_id: itemId,
			lift: { r: 0, g: 0, b: 8 },
		});
		await expect
			.poll(async () => (await stored(page, itemId)).lgg)
			.toMatchObject({ lift: { b: 8 } });
	});

	test("the J and L cut field sends item.set_audio_offset", async ({
		page,
		request,
	}) => {
		const seeded = await seedProject(request, { tracks: 1, perTrack: 1 });
		const itemId = seeded.itemIds[0] as string;
		await page.goto(`/editor/${seeded.id}?debug=1`);
		await page.locator(`[data-item-id="${itemId}"]`).click();
		await openInspectorTab(page, "Audio");
		const posted = recordEdits(page);

		const field = page.getByLabel("Audio ends after the picture", {
			exact: true,
		});
		await field.fill("0.5s");
		await field.press("Enter");
		await expect.poll(() => posted.length).toBe(1);
		expect(posted[0]?.operations).toEqual([
			{
				op: "item.set_audio_offset",
				args: { item_id: itemId, tail: "0.5s" },
			},
		]);
		await expect
			.poll(async () => (await stored(page, itemId)).audio_tail)
			.toBe(15);
	});

	test("the scopes draw the preview and the three kinds switch", async ({
		page,
		request,
	}) => {
		const seeded = await seedProject(request, { tracks: 1, perTrack: 1 });
		await page.goto(`/editor/${seeded.id}?debug=1`);
		await page.locator("[data-scopes-toggle]").click();
		const canvas = page.locator("[data-scope-canvas]");
		await expect(canvas).toBeVisible();
		for (const kind of ["waveform", "vectorscope", "parade"]) {
			await page.locator(`[data-scope-kind="${kind}"]`).click();
			await expect(page.locator(`[data-scope-kind="${kind}"]`)).toHaveAttribute(
				"aria-pressed",
				"true",
			);
		}
		// The picture of a scope is its own canvas; reading the pixels of the preview is covered by scopes.test.ts.
		await expect(canvas).toHaveAttribute("width", "256");
	});

	test("stabilize, auto color and a tracked callout run on the real analysis", async ({
		page,
		request,
	}) => {
		test.setTimeout(180_000);
		const seeded = await seedProject(request, {
			tracks: 1,
			perTrack: 1,
			clipDuration: "2s",
		});
		const itemId = seeded.itemIds[0] as string;
		const call = await caller(request);
		const head = (await call("GET", `/projects/${seeded.id}`)) as {
			revision: number;
		};
		const added = (await call("POST", `/projects/${seeded.id}/edit`, {
			base_revision: head.revision,
			operations: [
				{
					op: "text.add",
					args: { start: "0f", duration: "2s", text: "Callout" },
				},
			],
		})) as { effective: { created?: string[] }[] };
		const textId = added.effective[0]?.created?.[0] as string;
		await page.goto(`/editor/${seeded.id}?debug=1`);
		await page.locator(`[data-item-id="${itemId}"]`).click();

		// Stabilization: the analysis, then the keyframes and the mark.
		await page.locator("[data-stabilize-start]").click();
		await expect
			.poll(async () => (await stored(page, itemId)).stabilization, {
				timeout: 90_000,
			})
			.toMatchObject({ smoothness: 50, max_crop_pct: 8 });
		const keys = (await stored(page, itemId)).keyframes as Record<
			string,
			unknown[]
		>;
		expect(keys.x?.length).toBeGreaterThan(1);

		// Auto colour: the analysis and the command, with no error shown.
		await openInspectorTab(page, "Adjust");
		const posted = recordEdits(page);
		await page.locator("[data-auto-color]").click();
		await expect
			.poll(
				() => posted.some((p) => p.operations[0]?.op === "clip.auto_color"),
				{
					timeout: 90_000,
				},
			)
			.toBe(true);
		await expect(page.getByRole("alert")).toHaveCount(0);

		// Motion tracking, then the text pinned to the path.
		await openInspectorTab(page, "Video");
		await page.getByRole("button", { name: "Motion tracking" }).click();
		await page.locator("[data-track-start]").click();
		await expect(page.locator("[data-track-done]")).toBeVisible({
			timeout: 90_000,
		});
		await page.locator(`[data-item-id="${textId}"]`).click();
		await page.getByRole("button", { name: "Pin to a tracked object" }).click();
		await page
			.getByLabel("Follow the object in", { exact: true })
			.selectOption(itemId);
		await page.locator("[data-pin-attach]").click();
		await expect
			.poll(async () => (await stored(page, textId)).track_attach, {
				timeout: 30_000,
			})
			.toMatchObject({ source: itemId });
		const pinned = (await stored(page, textId)).keyframes as Record<
			string,
			unknown[]
		>;
		expect(pinned.x?.length).toBeGreaterThan(1);
	});
});
