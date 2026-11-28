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
	});
});
