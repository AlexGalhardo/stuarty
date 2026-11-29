import { expect, test } from "@playwright/test";

import { audioClip, caller } from "./helpers";
import { openTone, seconds, tone } from "./sound-support";

// Epic 118 (SDD-026, SDD-012 section 26): a person drops a sound file on /edit-sound with no project at all, trims
// it, applies the Studio voice preset, normalizes it to -16 LUFS and exports a verified WAV and MP3. The sound is a
// real file read by the real ingest, and the numbers on the screen are the ones the engine measured.

test.describe("sound editor", () => {
	test.describe.configure({ timeout: 180_000 });

	test("a file dropped with no project is trimmed, treated, normalized and exported", async ({
		page,
	}) => {
		await page.goto("/edit-sound");
		await expect(page.getByTestId("edit-sound-dropzone")).toBeVisible();

		await page.getByTestId("edit-sound-file-input").setInputFiles({
			name: "voice.wav",
			mimeType: "audio/wav",
			buffer: tone(6),
		});
		await page.waitForURL(/\/edit-sound\/aud_/, { timeout: 60_000 });

		// the clip is on the time line with its waveform, and the spectrogram and the meters are drawn
		const clip = page.getByTestId("sound-clip").first();
		await expect(clip).toBeVisible();
		await expect(clip.getByTestId("sound-waveform")).toHaveAttribute(
			"data-state",
			"ready",
		);
		await expect(page.getByTestId("sound-spectrogram")).toHaveAttribute(
			"data-state",
			"ready",
		);
		await expect(page.getByTestId("sound-lufs-integrated")).not.toHaveText(
			"--",
		);

		// trim: drag the end edge of the clip left
		const before = await clip.boundingBox();
		if (before === null) throw new Error("the clip has no box");
		const handle = clip.getByTestId("sound-trim-end");
		const box = await handle.boundingBox();
		if (box === null) throw new Error("the handle has no box");
		await page.mouse.move(box.x + box.width / 2, box.y + box.height / 2);
		await page.mouse.down();
		await page.mouse.move(box.x - 120, box.y + box.height / 2, { steps: 8 });
		await page.mouse.up();
		await expect
			.poll(async () => (await clip.boundingBox())?.width ?? 0)
			.toBeLessThan(before.width - 60);

		// the Studio voice preset on the master chain
		await page.getByTestId("sound-fx-preset").selectOption("studio");
		await page.getByTestId("sound-fx-apply-preset").click();
		await expect(page.getByTestId("sound-fx").first()).toBeVisible();

		// the equaliser curve is the engine response
		await page.getByTestId("sound-fx-kind").selectOption("eq");
		await page.getByTestId("sound-fx-add").click();
		await page
			.locator('[data-testid="sound-fx"][data-fx-kind="eq"]')
			.first()
			.getByRole("button", { name: "Equaliser" })
			.click();
		await expect(page.getByTestId("sound-eq-curve")).toBeVisible();

		// normalize to -16 LUFS: the integrated loudness on the meter is the target
		await page.getByTestId("sound-normalize-podcast_stereo").click();
		await expect
			.poll(
				async () =>
					Number(
						(
							(await page.getByTestId("sound-lufs-integrated").textContent()) ??
							""
						).split(" ")[0],
					),
				{ timeout: 60_000 },
			)
			.toBeGreaterThan(-16.6);
		const integrated = Number(
			(
				(await page.getByTestId("sound-lufs-integrated").textContent()) ?? ""
			).split(" ")[0],
		);
		expect(integrated).toBeLessThan(-15.4);

		// export a WAV: the file is verified and measured
		await page.getByTestId("sound-export-open").click();
		const dialog = page.getByTestId("sound-export-dialog");
		await dialog.getByTestId("sound-export-run").click();
		await expect(dialog.getByTestId("sound-export-result")).toBeVisible({
			timeout: 120_000,
		});
		await expect(dialog.getByTestId("sound-export-loudness")).toContainText(
			"LUFS",
		);
		await expect(dialog.getByTestId("sound-export-download")).toHaveAttribute(
			"href",
			/\/exports\/.*\.wav$/,
		);

		// and an MP3
		await dialog.getByTestId("sound-export-format-mp3").check();
		await dialog.getByTestId("sound-export-run").click();
		await expect(dialog.getByTestId("sound-export-download")).toHaveAttribute(
			"href",
			/\/exports\/.*\.mp3$/,
			{ timeout: 120_000 },
		);
	});

	test("the launcher makes an empty sound, and the list opens it", async ({
		page,
	}) => {
		const previews: string[] = [];
		page.on("request", (request) => {
			if (request.url().includes("/preview")) previews.push(request.url());
		});
		await page.goto("/edit-sound");
		await page.getByRole("button", { name: "Create empty sound" }).click();
		await page.waitForURL(/\/edit-sound\/aud_/);
		await expect(page.getByTestId("sound-editor")).toBeVisible();
		await expect(page.getByTestId("sound-name")).toBeVisible();

		// A sound with no clip has no mix: nothing is asked for, nothing fails and there is nothing to play.
		await expect(page.getByTestId("sound-play")).toBeDisabled();
		await page.keyboard.press("m");
		await expect(page.getByTestId("sound-marker")).toHaveCount(1);
		await expect(page.getByTestId("sound-preview-updating")).toHaveCount(0);
		await expect(page.getByTestId("sound-preview-failed")).toHaveCount(0);
		expect(previews).toEqual([]);

		await page.goto("/edit-sound");
		await expect(page.getByTestId("sound-list")).toBeVisible();
	});

	test("a double click on a Sound Asset opens it in the Sound Editor", async ({
		page,
		request,
	}) => {
		const call = await caller(request);
		const project = (
			(await call("POST", "/projects", {
				name: `Sound to edit ${Date.now()}`,
			})) as { project_id: string }
		).project_id;
		await call("POST", `/projects/${project}/media`, {
			files: [{ path: audioClip(118) }],
		});

		await page.goto("/sound-assets");
		const row = page
			.getByTestId("sound-row")
			.filter({ hasText: "tone4-118.wav" })
			.first();
		await expect(async () => {
			await page.reload();
			await expect(row).toBeVisible({ timeout: 1500 });
		}).toPass({ timeout: 30_000 });

		await row.getByText("tone4-118.wav").first().dblclick();
		await page.waitForURL(/\/edit-sound\/aud_/, { timeout: 60_000 });
		await expect(page.getByTestId("sound-clip").first()).toBeVisible();

		// The keyboard: M adds a marker at the playhead and Ctrl+Z takes it back, each as one command.
		await page.locator("body").click({ position: { x: 1, y: 1 } });
		await page.keyboard.press("m");
		await expect(page.getByTestId("sound-marker-row")).toHaveCount(1);
		await page.keyboard.press("Control+z");
		await expect(page.getByTestId("sound-marker-row")).toHaveCount(0);

		// Send to Video Editor: the export, kept in the library, joins the media of the project.
		await page.getByTestId("sound-export-open").click();
		const dialog = page.getByTestId("sound-export-dialog");
		await dialog.getByTestId("sound-export-run").click();
		await expect(dialog.getByTestId("sound-export-result")).toBeVisible({
			timeout: 120_000,
		});
		await dialog
			.getByRole("combobox", { name: "Project" })
			.selectOption(project);
		await dialog.getByTestId("sound-export-send").click();
		await expect(dialog.getByRole("status")).toBeVisible({ timeout: 60_000 });
		await expect(dialog.getByTestId("sound-error")).toHaveCount(0);
		const media = (await call("GET", `/projects/${project}/media`)) as {
			assets: unknown[];
		};
		expect(media.assets.length).toBe(2);
	});
});

test.describe("the live preview (SDD-026 section 5.1)", () => {
	test.describe.configure({ timeout: 180_000 });

	test("the render plays at once, keeps playing through an edit and is moved by the ruler", async ({
		page,
	}) => {
		await openTone(page);
		const play = page.getByTestId("sound-play");
		await play.click();
		await expect(play).toHaveAttribute("aria-pressed", "true");
		await expect(page.getByTestId("sound-preview-level")).toContainText(
			"Preview level",
		);
		await expect.poll(() => seconds(page)).toBeGreaterThan(0.4);

		// an edit while it plays: the new render takes over at the playhead, it does not start again from zero
		const before = await seconds(page);
		await page.keyboard.press("m");
		await expect(page.getByTestId("sound-marker")).toHaveCount(1);
		await expect(page.getByTestId("sound-preview-updating")).toHaveCount(0, {
			timeout: 30_000,
		});
		await expect(play).toHaveAttribute("aria-pressed", "true");
		await expect.poll(() => seconds(page)).toBeGreaterThan(before);

		// a click on the ruler moves the audio too
		const ruler = await page.getByTestId("sound-ruler").boundingBox();
		if (ruler === null) throw new Error("the ruler has no box");
		await page.mouse.click(ruler.x + 40, ruler.y + ruler.height / 2);
		await expect.poll(() => seconds(page)).toBeLessThan(2);
		await play.click();
		await expect(play).toHaveAttribute("aria-pressed", "false");

		// a drag on the ruler, stopped, moves the playhead
		await page.mouse.move(ruler.x + 20, ruler.y + ruler.height / 2);
		await page.mouse.down();
		await page.mouse.move(ruler.x + 300, ruler.y + ruler.height / 2, {
			steps: 6,
		});
		await page.mouse.up();
		expect(await seconds(page)).toBeGreaterThan(2);
		await expect(play).toHaveAttribute("aria-pressed", "false");
	});

	test("the burst of a drag is not playing, and the playhead stays where it was put", async ({
		page,
	}) => {
		await openTone(page);
		// Every time the play button said that it was pressed, as the page drew it.
		await page.evaluate(() => {
			const seen: string[] = [];
			(window as unknown as { pressed: string[] }).pressed = seen;
			const play = document.querySelector('[data-testid="sound-play"]');
			if (play === null) throw new Error("no play button");
			new MutationObserver(() => {
				seen.push(play.getAttribute("aria-pressed") ?? "");
			}).observe(play, { attributes: true, attributeFilter: ["aria-pressed"] });
		});
		const level = page.getByTestId("sound-preview-level").locator("span span");
		const ruler = await page.getByTestId("sound-ruler").boundingBox();
		if (ruler === null) throw new Error("the ruler has no box");
		await page.mouse.move(ruler.x + 80, ruler.y + ruler.height / 2);
		await page.mouse.down();
		await page.mouse.move(ruler.x + 240, ruler.y + ruler.height / 2);
		// The bar moves, so the burst was heard, and it falls again when the burst is over.
		const bar = (): Promise<number> =>
			level.evaluate((el) => new DOMMatrix(getComputedStyle(el).transform).a);
		await expect.poll(bar, { intervals: [10] }).toBeGreaterThan(0.01);
		await expect.poll(bar).toBeLessThan(0.001);
		await page.mouse.up();
		await expect(page.getByTestId("sound-time")).toHaveText("0:03.00");
		expect(
			await page.evaluate(
				() => (window as unknown as { pressed: string[] }).pressed,
			),
		).toEqual([]);
	});

	test("a click on a clip selects it, and one beside it moves the playhead", async ({
		page,
	}) => {
		await openTone(page);
		const clip = page.getByTestId("sound-clip").first();
		const box = await clip.boundingBox();
		if (box === null) throw new Error("the clip has no box");
		await page.mouse.click(box.x + 200, box.y + box.height / 2);
		await expect(clip).toHaveAttribute("aria-current", "true");
		await expect(page.getByTestId("sound-time")).toHaveText("0:00.00");

		// So the tools of the clip work with a pointer alone.
		const ruler = await page.getByTestId("sound-ruler").boundingBox();
		if (ruler === null) throw new Error("the ruler has no box");
		await page.mouse.click(ruler.x + 240, ruler.y + ruler.height / 2);
		await page
			.getByTestId("sound-transport")
			.getByRole("button", { name: "Split at playhead" })
			.click();
		await expect(page.getByTestId("sound-clip")).toHaveCount(2);
		await page
			.getByTestId("sound-transport")
			.getByRole("button", { name: "Undo" })
			.click();
		await expect(page.getByTestId("sound-clip")).toHaveCount(1);

		await page.mouse.click(box.x + box.width + 80, box.y + box.height / 2);
		await expect(clip).toHaveAttribute("aria-current", "false");
		await expect(page.getByTestId("sound-time")).toHaveText("0:07.00");
	});
});
