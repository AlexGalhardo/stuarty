import { execFileSync } from "node:child_process";
import { existsSync, mkdirSync, renameSync } from "node:fs";
import { tmpdir } from "node:os";
import { join } from "node:path";
import type { Page } from "@playwright/test";
import { compareFrame, openCase, stepThrough } from "../support/golden";
import { caller, expect, ffmpegExe, seedProject, test } from "./helpers";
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

// A 6 s portrait clip of soft, uneven texture filmed by a hand that shakes: a crop that moves by up to 14 pixels at
// several speeds, with sound.
function shakyClip(): string {
	const dir = join(tmpdir(), "stuarty-e2e-media");
	mkdirSync(dir, { recursive: true });
	const out = join(dir, "shaky1.mp4");
	if (existsSync(out)) return out;
	const part = join(dir, `shaky1-${process.pid}.mp4`);
	execFileSync(
		ffmpegExe(),
		[
			"-y",
			"-f",
			"lavfi",
			"-i",
			"testsrc2=size=480x760:rate=30:duration=6,gblur=sigma=3,hue=s=0.6",
			"-f",
			"lavfi",
			"-i",
			"sine=frequency=440:duration=6",
			"-vf",
			"crop=360:640:60+8*sin(n*1.7)+6*sin(n*0.9):60+9*sin(n*1.3+1)+5*sin(n*2.3)",
			"-c:v",
			"libopenh264",
			"-b:v",
			"6M",
			"-pix_fmt",
			"yuv420p",
			"-c:a",
			"aac",
			"-shortest",
			part,
		],
		{ stdio: "ignore" },
	);
	renameSync(part, out);
	return out;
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

		// A tile of the gallery is the same command for the edge chosen above it, and takes it away again.
		const gallery = page.locator("[data-transition-gallery]");
		await gallery.locator('[data-gallery-edge="out"]').click();
		await expect(gallery.locator("[data-transition-kind]")).toHaveCount(18);
		const spin = gallery.locator('[data-transition-kind="spin"]');
		await spin.click();
		await expect
			.poll(async () => (await stored(page, itemId)).transition_out)
			.toMatchObject({ kind: "spin" });
		await expect(spin).toHaveAttribute("aria-pressed", "true");
		await spin.click();
		await expect
			.poll(async () => (await stored(page, itemId)).transition_out)
			.toBeUndefined();
	});

	test("a point of the curve editor has an easing and goes to 16x", async ({
		page,
		request,
	}) => {
		const seeded = await seedProject(request, { tracks: 1, perTrack: 1 });
		const itemId = seeded.itemIds[0] as string;
		await page.goto(`/editor/${seeded.id}?debug=1`);
		await page.locator(`[data-item-id="${itemId}"]`).click();
		await openInspectorTab(page, "Speed");
		await page.locator("[data-speed-curve-start]").click();
		const speed = page.getByLabel("Point 2 speed", { exact: true });
		await speed.fill("16");
		await speed.press("Enter");
		await page
			.getByLabel("From point 1 to the next", { exact: true })
			.selectOption({ label: "Ease in" });
		await page.getByRole("button", { name: "Apply curve" }).click();
		await expect
			.poll(async () => (await stored(page, itemId)).speed_curve)
			.toMatchObject([
				{ t: 0, easing: "ease_in" },
				{ t: 1, speed: { num: 16, den: 1 } },
			]);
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

		// A drag of the wheel to its right edge is red, in one command.
		const wheel = page.locator('[data-lgg-wheel="gain"]');
		await wheel.scrollIntoViewIfNeeded();
		const box = await wheel.boundingBox();
		if (box === null) throw new Error("the wheel is not on the screen");
		const before = posted.length;
		await page.mouse.move(box.x + box.width / 2, box.y + box.height / 2);
		await page.mouse.down();
		await page.mouse.move(box.x + box.width - 2, box.y + box.height / 2, {
			steps: 5,
		});
		await page.mouse.up();
		await expect
			.poll(
				async () =>
					(await stored(page, itemId)).lgg as {
						gain?: { r: number; g: number; b: number };
					},
			)
			.toMatchObject({ gain: { g: -48, b: -48 } });
		expect(posted).toHaveLength(before + 1);
	});

	test("the sound of a clip has a split handle on the timeline for the L and the J cut", async ({
		page,
		request,
	}) => {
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
		// Away from the start of the timeline and of the source, so the sound has room on both sides.
		await call("POST", `/projects/${seeded.id}/edit`, {
			base_revision: head.revision,
			operations: [
				{ op: "item.move", args: { item_id: itemId, start: "2s" } },
				{ op: "item.slip", args: { item_id: itemId, source_in: "2s" } },
			],
		});
		await page.goto(`/editor/${seeded.id}?debug=1`);
		await page.locator(`[data-item-id="${itemId}"]`).click();
		const bar = page.locator(`[data-audio-offset="${itemId}"]`);

		for (const [edge, by, field] of [
			["tail", 30, "audio_tail"],
			["lead", -30, "audio_lead"],
		] as const) {
			const handle = bar.locator(`[data-audio-offset-handle="${edge}"]`);
			const box = await handle.boundingBox();
			if (box === null) throw new Error(`no ${edge} handle`);
			const x = box.x + box.width / 2;
			const y = box.y + box.height / 2;
			await page.mouse.move(x, y);
			await page.mouse.down();
			await page.mouse.move(x + by, y, { steps: 6 });
			await page.mouse.up();
			await expect
				.poll(async () => (await stored(page, itemId))[field])
				.toBeGreaterThan(0);
		}
		const item = await stored(page, itemId);
		expect(item.start).toBe(60);
		expect(item.duration).toBe(60);
		const line = await bar.boundingBox();
		const cell = await page.locator(`[data-item-id="${itemId}"]`).boundingBox();
		expect(line?.x).toBeLessThan(cell?.x ?? 0);
		expect(line?.width).toBeGreaterThan(cell?.width ?? 0);
	});

	test("the toolbar cuts the selected clips to the beats and leaves the others", async ({
		page,
		request,
	}) => {
		const seeded = await seedProject(request, {
			tracks: 2,
			perTrack: 2,
			audioTracks: 1,
		});
		const call = await caller(request);
		const head = (await call("GET", `/projects/${seeded.id}`)) as {
			revision: number;
		};
		const added = (await call("POST", `/projects/${seeded.id}/edit`, {
			base_revision: head.revision,
			operations: [
				{
					op: "audio.add",
					args: {
						track_id: seeded.audioTrackIds[0],
						asset_id: seeded.assetIds[0],
						start: "0s",
					},
				},
			],
		})) as { revision: number; effective: { created?: string[] }[] };
		const music = added.effective[0]?.created?.[0] as string;
		await page.goto(`/editor/${seeded.id}?debug=1`);
		await expect(page.locator(`[data-item-id="${music}"]`)).toBeVisible();
		await expect(page.locator("[data-sync-beats]")).toHaveCount(0);
		await call("POST", `/projects/${seeded.id}/edit`, {
			base_revision: added.revision,
			operations: ["0s", "0.5s", "1s", "1.5s"].map((at) => ({
				op: "marker.add",
				args: { item_id: music, at },
			})),
		});

		const [first, second, third, fourth] = seeded.itemIds as string[];
		const others = [await stored(page, third), await stored(page, fourth)];
		await page.locator(`[data-item-id="${first}"]`).click();
		await page
			.locator(`[data-item-id="${second}"]`)
			.click({ modifiers: ["Control"] });
		const posted = recordEdits(page);
		await page.locator("[data-sync-beats]").click();
		await expect.poll(() => posted.length).toBe(1);
		expect(posted[0]?.operations).toEqual([
			{
				op: "timeline.snap_to_beats",
				args: { reference_id: music, item_ids: [first, second], every: 1 },
			},
		]);
		await expect.poll(async () => (await stored(page, second)).start).toBe(15);
		expect(await stored(page, first)).toMatchObject({ start: 0, duration: 15 });
		expect([await stored(page, third), await stored(page, fourth)]).toEqual(
			others,
		);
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
		// The scope floats over the stage: the picture it measures keeps its size.
		const stage = page
			.getByRole("main", { name: "Preview" })
			.locator("canvas[data-drawn]");
		await expect
			.poll(async () => (await stage.boundingBox())?.height ?? 0)
			.toBeGreaterThan(150);
		for (const kind of ["waveform", "vectorscope", "parade"]) {
			await page.locator(`[data-scope-kind="${kind}"]`).click();
			await expect(page.locator(`[data-scope-kind="${kind}"]`)).toHaveAttribute(
				"aria-pressed",
				"true",
			);
		}
		// The frame of the preview reaches the scope, whatever draws it.
		for (const query of ["renderer=webgl", "executor=rust"]) {
			await page.goto(`/editor/${seeded.id}?debug=1&${query}`);
			await page.locator("[data-scopes-toggle]").click();
			await expect
				.poll(
					() =>
						canvas.evaluate((element) => {
							const scope = element as HTMLCanvasElement;
							const data = scope
								.getContext("2d")
								?.getImageData(0, 0, scope.width, scope.height).data;
							// A picture of one level, black, is one line at the bottom: the rows above it stay dark.
							const top = (data ?? []).slice(0, scope.width * 4 * 110);
							return top.filter((v, i) => i % 4 === 0 && v > 30).length;
						}),
					{ timeout: 20_000, message: query },
				)
				.toBeGreaterThan(50);
		}
	});

	test("stabilize, auto color, a tracked callout and the export run on the real analysis", async ({
		page,
		request,
	}) => {
		test.setTimeout(300_000);
		const seeded = await seedProject(request, {
			tracks: 1,
			perTrack: 1,
			clipDuration: "2s",
			files: [shakyClip()],
		});
		const itemId = seeded.itemIds[0] as string;
		const call = await caller(request);
		const head = (await call("GET", `/projects/${seeded.id}`)) as {
			revision: number;
		};
		// The clip starts two seconds into its video: the analyses take that range.
		const added = (await call("POST", `/projects/${seeded.id}/edit`, {
			base_revision: head.revision,
			operations: [
				{ op: "item.slip", args: { item_id: itemId, source_in: "2s" } },
				{
					op: "text.add",
					args: { start: "0f", duration: "2s", text: "Callout" },
				},
			],
		})) as { effective: { created?: string[] }[] };
		const textId = added.effective[1]?.created?.[0] as string;
		await page.goto(`/editor/${seeded.id}?debug=1`);
		await page.locator(`[data-item-id="${itemId}"]`).click();

		// Stabilization: the analysis, then one correction for each picture.
		await page.locator("[data-stabilize-start]").click();
		await expect
			.poll(async () => (await stored(page, itemId)).stabilization, {
				timeout: 90_000,
			})
			.toMatchObject({
				smoothness: 50,
				max_crop_pct: 8,
				rate: { num: 30, den: 1 },
			});
		const steadied = (await stored(page, itemId)).stabilization as {
			motion: string;
			zoom: number;
		};
		expect(steadied.zoom).toBeGreaterThan(1);
		expect(steadied.motion.length).toBeGreaterThan(60 * 3);
		await expect(page.getByRole("alert")).toHaveCount(0);

		// A slider keeps the value of the other one.
		const zoomSlider = page.getByRole("slider", { name: "Most zoom (%)" });
		await zoomSlider.focus();
		for (let i = 0; i < 4; i++) await zoomSlider.press("ArrowRight");
		await expect
			.poll(async () => (await stored(page, itemId)).stabilization)
			.toMatchObject({ smoothness: 50, max_crop_pct: 12 });
		const smooth = page.getByRole("slider", { name: "Smoothness" });
		await smooth.focus();
		await smooth.press("ArrowRight");
		await expect
			.poll(async () => (await stored(page, itemId)).stabilization)
			.toMatchObject({ smoothness: 51, max_crop_pct: 12 });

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
		await page.locator("[data-track-draw]").click();
		const surface = page.locator("[data-track-box-draw]");
		const area = await surface.boundingBox();
		if (area === null) throw new Error("nothing to draw the box on");
		const at = (x: number, y: number): [number, number] => [
			area.x + area.width * x,
			area.y + area.height * y,
		];
		await page.mouse.move(...at(0.35, 0.4));
		await page.mouse.down();
		await page.mouse.move(...at(0.65, 0.6), { steps: 6 });
		await page.mouse.up();
		await expect(surface).toHaveCount(0);
		await expect(page.locator("[data-track-box]")).toBeVisible();
		await expect(
			page.getByLabel("Box width (%)", { exact: true }),
		).not.toHaveValue("20");
		const started = page.waitForRequest(
			(r) => r.method() === "POST" && r.url().endsWith("/jobs"),
		);
		await page.locator("[data-track-start]").click();
		// The instant of the picture the box was drawn on: the first of the clip, at 2 s.
		expect((await started).postDataJSON()).toMatchObject({
			kind: "video_analysis",
			args: { analysis: "track", at_ms: 2000 },
		});
		await expect(page.locator("[data-track-done]")).toBeVisible({
			timeout: 90_000,
		});
		await page.locator(`[data-item-id="${textId}"]`).click();
		await page.getByRole("button", { name: "Pin to a tracked object" }).click();
		await page
			.getByLabel("Follow the object in", { exact: true })
			.selectOption(itemId);
		await page.getByLabel("Follow the size too", { exact: true }).click();
		await page.locator("[data-pin-attach]").click();
		await expect
			.poll(async () => (await stored(page, textId)).track_attach, {
				timeout: 30_000,
			})
			.toMatchObject({ source: itemId, follow_scale: true });
		const pinned = (await stored(page, textId)).keyframes as Record<
			string,
			unknown[]
		>;
		expect(pinned.x?.length).toBeGreaterThan(1);
		expect(pinned.scale?.length).toBeGreaterThan(1);

		// The preview draws the steadied, graded clip and the pinned text where the export does.
		await openCase(page, seeded.id);
		await stepThrough(page, [3, 8, 13], async (frame) => {
			await compareFrame(
				page,
				"grade-video-editor-parity",
				seeded.id,
				frame,
				"video-editor-parity",
			);
		});

		// With a ramp over all of it, the whole project exports and the file has the frames of the timeline.
		const now = (await call("GET", `/projects/${seeded.id}`)) as {
			revision: number;
		};
		await call("POST", `/projects/${seeded.id}/edit`, {
			base_revision: now.revision,
			operations: [
				{
					op: "clip.set_speed_ramp",
					args: { item_id: itemId, preset: "montage" },
				},
			],
		});
		let job = (await call("POST", `/projects/${seeded.id}/jobs`, {
			kind: "export",
			wait_ms: 20000,
		})) as {
			job_id: string;
			state: string;
			result?: { export?: { duration: { frame: number } } };
		};
		await expect
			.poll(
				async () => {
					job = (await call("GET", `/jobs/${job.job_id}`)) as typeof job;
					return job.state;
				},
				{ timeout: 120_000 },
			)
			.toBe("succeeded");
		expect(job.result?.export?.duration.frame).toBe(60);
	});
});
