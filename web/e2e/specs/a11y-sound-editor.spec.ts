import AxeBuilder from "@axe-core/playwright";
import { expect, type Page, test } from "@playwright/test";

import { openTone } from "./sound-support";

// Epic 118 task 6 and RF-310: axe, with the WCAG 2.2 AA rules, over the launcher (at 1440 and at 390 pixels) and
// the studio (with a sound open, an effect and a loudness target set) in both themes. A violation of any impact
// fails the test; nothing is allowed by a list.
const TAGS = ["wcag2a", "wcag2aa", "wcag21aa", "wcag22aa"];

// A transition that is still running leaves a colour halfway to its final one, which axe reads as low contrast.
async function settle(page: Page): Promise<void> {
	await page.evaluate(() =>
		Promise.race([
			Promise.all(
				document
					.getAnimations()
					.filter((a) => a.effect?.getComputedTiming().iterations !== Infinity)
					.map((a) => a.finished.catch(() => undefined)),
			),
			new Promise((resolve) => setTimeout(resolve, 3000)),
		]),
	);
}

async function violations(page: Page): Promise<string[]> {
	await settle(page);
	const { violations } = await new AxeBuilder({ page })
		.withTags(TAGS)
		.analyze();
	return violations.map(
		(v) =>
			`${v.id} (${v.impact}): ${v.nodes.map((n) => n.target.join(" ")).join(", ")}`,
	);
}

test.describe("a11y-sound-editor", () => {
	test.describe.configure({ timeout: 180_000 });

	for (const theme of ["dark", "light"] as const) {
		test.describe(theme, () => {
			// The dark theme is checked with the system in light mode: the default ignores prefers-color-scheme.
			test.use({
				colorScheme: theme === "dark" ? "light" : "dark",
				viewport: { width: 1440, height: 900 },
			});

			test.beforeEach(async ({ page }) => {
				await page.addInitScript((value) => {
					localStorage.setItem("theme", value);
				}, theme);
			});

			test(`the launcher has no violation in ${theme}`, async ({ page }) => {
				await page.goto("/edit-sound");
				await expect(page.getByTestId("edit-sound-dropzone")).toBeVisible();
				expect(await violations(page)).toEqual([]);
			});

			test(`the launcher at 390 pixels has no violation in ${theme}`, async ({
				page,
			}) => {
				await page.setViewportSize({ width: 390, height: 844 });
				await page.goto("/edit-sound");
				await expect(page.getByTestId("edit-sound-dropzone")).toBeVisible();
				expect(await violations(page)).toEqual([]);
			});

			test(`the studio at 390 pixels has its time line and panels, and no violation in ${theme}`, async ({
				page,
			}) => {
				await page.setViewportSize({ width: 390, height: 844 });
				await openTone(page);
				const clip = page.getByTestId("sound-clip").first();
				await clip.click({ position: { x: 60, y: 40 } });
				await expect(clip).toHaveAttribute("aria-current", "true");
				await page
					.getByTestId("sound-normalize-podcast_stereo")
					.scrollIntoViewIfNeeded();
				await expect(
					page.getByTestId("sound-normalize-podcast_stereo"),
				).toBeInViewport();
				expect(
					await page.evaluate(
						() =>
							document.documentElement.scrollWidth <=
							document.documentElement.clientWidth,
					),
				).toBe(true);
				expect(await violations(page)).toEqual([]);
			});

			test(`the studio has no violation in ${theme}`, async ({ page }) => {
				await openTone(page);
				await page.getByTestId("sound-fx-preset").selectOption("studio");
				await page.getByTestId("sound-fx-apply-preset").click();
				await expect(page.getByTestId("sound-fx").first()).toBeVisible();
				await page.getByTestId("sound-normalize-podcast_stereo").click();
				await expect(page.getByTestId("sound-lufs-integrated")).not.toHaveText(
					"--",
				);
				expect(await violations(page)).toEqual([]);

				// the export dialog and the record switches are part of the studio
				await page.getByTestId("sound-export-open").click();
				await expect(page.getByTestId("sound-export-dialog")).toBeVisible();
				expect(await violations(page)).toEqual([]);
			});
		});
	}
});
