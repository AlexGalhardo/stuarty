import { expect, test } from "@playwright/test";

import { openTone, seconds } from "./sound-support";

// Playwright has no microphone: Chromium's fake capture device (a beeping stream) stands in for it, and its
// permission prompt is accepted by the flag, so the take is a real MediaRecorder recording of that stream.
test.describe.configure({ timeout: 180_000 });
test.use({
	launchOptions: {
		args: [
			"--use-fake-device-for-media-stream",
			"--use-fake-ui-for-media-stream",
		],
	},
	permissions: ["microphone"],
});

test.describe("a take with the mix (punch-in)", () => {
	test("the mix plays after the count-in, the input level shows, the microphone is not heard by default", async ({
		page,
	}) => {
		await openTone(page);
		const play = page.getByTestId("sound-play");
		await expect(page.getByTestId("sound-hear-mix")).toHaveAttribute(
			"aria-checked",
			"true",
		);
		// off by default: the speakers into the microphone make a feedback
		await expect(page.getByTestId("sound-hear-mic")).toHaveAttribute(
			"aria-checked",
			"false",
		);

		await page.getByTestId("sound-record").click();
		await expect(page.getByTestId("sound-record-count")).toBeVisible();
		await expect(page.getByTestId("sound-input-level")).toContainText(
			"Input level",
		);
		await expect(play).toHaveAttribute("aria-pressed", "false");

		// the count-in ends, the take starts and the mix plays under it
		await expect(play).toHaveAttribute("aria-pressed", "true", {
			timeout: 15_000,
		});
		await expect.poll(() => seconds(page)).toBeGreaterThan(0.3);

		await page.getByTestId("sound-record").click();
		await expect(play).toHaveAttribute("aria-pressed", "false");
		await expect(page.getByTestId("sound-input-level")).toHaveCount(0);

		// the take is one more clip, put on the track by the server
		await expect(page.getByTestId("sound-clip")).toHaveCount(2, {
			timeout: 60_000,
		});
	});

	test("with the mix switched off nothing plays under the take", async ({
		page,
	}) => {
		await openTone(page);
		await page.getByTestId("sound-hear-mix").click();
		await expect(page.getByTestId("sound-hear-mix")).toHaveAttribute(
			"aria-checked",
			"false",
		);
		await page.getByTestId("sound-record").click();
		await expect(page.getByTestId("sound-record-count")).toBeVisible();
		await expect(page.getByTestId("sound-record-count")).toBeHidden({
			timeout: 15_000,
		});
		await expect(page.getByTestId("sound-record")).toHaveAttribute(
			"aria-pressed",
			"true",
		);
		await expect(page.getByTestId("sound-play")).toHaveAttribute(
			"aria-pressed",
			"false",
		);
		await page.getByTestId("sound-record").click();
		await expect(page.getByTestId("sound-clip")).toHaveCount(2, {
			timeout: 60_000,
		});
	});

	test("a take after the end of the mix records with nothing under it", async ({
		page,
	}) => {
		await openTone(page);
		const ruler = await page.getByTestId("sound-ruler").boundingBox();
		if (ruler === null) throw new Error("the ruler has no box");
		// 80 pixels a second: 7 s, one second after the end of the tone.
		await page.mouse.click(ruler.x + 560, ruler.y + ruler.height / 2);
		await expect(page.getByTestId("sound-time")).toHaveText("0:07.00");
		await page.getByTestId("sound-record").click();
		await expect(page.getByTestId("sound-record-count")).toBeVisible();
		await expect(page.getByTestId("sound-record-count")).toBeHidden({
			timeout: 15_000,
		});
		await expect(page.getByTestId("sound-play")).toHaveAttribute(
			"aria-pressed",
			"false",
		);
		await expect(page.getByTestId("sound-time")).toHaveText("0:07.00");
		await page.getByTestId("sound-record").click();
		await expect(page.getByTestId("sound-clip")).toHaveCount(2, {
			timeout: 60_000,
		});
	});

	test("the page that closes lets the microphone go", async ({ page }) => {
		// Every track that the page was given, kept to read its state after the page changes.
		await page.addInitScript(() => {
			const tracks: MediaStreamTrack[] = [];
			(window as unknown as { tracks: MediaStreamTrack[] }).tracks = tracks;
			const open = navigator.mediaDevices.getUserMedia.bind(
				navigator.mediaDevices,
			);
			navigator.mediaDevices.getUserMedia = async (constraints) => {
				const stream = await open(constraints);
				tracks.push(...stream.getTracks());
				return stream;
			};
		});
		const states = (): Promise<string[]> =>
			page.evaluate(() =>
				(window as unknown as { tracks: MediaStreamTrack[] }).tracks.map(
					(track) => track.readyState,
				),
			);

		await page.goto("/edit-sound");
		const record = page.getByTestId("edit-sound-record");
		await record.click();
		await expect(record).toHaveAttribute("aria-pressed", "true");
		await expect.poll(states).toEqual(["live"]);
		// A link of the sidebar changes the page without a new document.
		await page.locator('a[href="/edit-image"]').first().click();
		await page.waitForURL(/\/edit-image$/);
		await expect.poll(states).toEqual(["ended"]);
		await expect(page).toHaveURL(/\/edit-image$/);
	});
});
