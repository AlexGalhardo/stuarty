import { mkdirSync } from "node:fs";
import { join } from "node:path";
import AxeBuilder from "@axe-core/playwright";
import type { Page, TestInfo } from "@playwright/test";
import { expect, seedProject, test } from "./helpers";

// Every stage is saved in both themes and checked with axe in both. With STUARTY_RECORD_SHOTS set the files go to that
// folder, to be compared with frames 24a to 24f of the design file; otherwise they go to the output folder of the test
// run, so an ordinary run leaves nothing behind.
const TAGS = ["wcag2a", "wcag2aa", "wcag21aa", "wcag22aa"];

// The shell scrolls inside its own frame, so the window is as tall as the longest stage and a screenshot shows it whole.
test.use({ viewport: { width: 1440, height: 1700 } });

function shotsFolder(info: TestInfo): string {
	return process.env.STUARTY_RECORD_SHOTS ?? info.outputPath("shots");
}

async function axeFindings(page: Page): Promise<string[]> {
	await page.evaluate(() =>
		Promise.all(
			document
				.getAnimations()
				.filter((a) => a.effect?.getComputedTiming().iterations !== Infinity)
				.map((a) => a.finished.catch(() => undefined)),
		),
	);
	const { violations } = await new AxeBuilder({ page })
		.withTags(TAGS)
		.analyze();
	return violations.map(
		(v) =>
			`${v.id}: ${v.nodes.map((n) => `${n.target.join(" ")} ${n.failureSummary}`).join(" | ")}`,
	);
}

async function shoot(page: Page, info: TestInfo, stage: string): Promise<void> {
	const folder = shotsFolder(info);
	mkdirSync(folder, { recursive: true });
	for (const theme of ["dark", "light"] as const) {
		const isDark = await page
			.locator("html")
			.evaluate((el) => el.classList.contains("dark"));
		if (isDark !== (theme === "dark")) {
			await page
				.getByRole("button", { name: `Switch to ${theme} theme` })
				.click();
			if (theme === "dark") {
				await expect(page.locator("html")).toHaveClass("dark");
			} else {
				await expect(page.locator("html")).not.toHaveClass("dark");
			}
		}
		expect(await axeFindings(page), `axe, ${stage}, ${theme}`).toEqual([]);
		const body = await page.screenshot({
			path: join(folder, `${stage}-${theme}.png`),
		});
		await info.attach(`${stage}-${theme}`, { body, contentType: "image/png" });
	}
}

// The browser APIs of a capture, with streams made in the page: a canvas for the screen and the camera, an
// oscillator for the microphone. Nothing here reads a real screen, microphone or camera.
async function fakeStreams(page: Page): Promise<void> {
	await page.addInitScript(() => {
		const video = (): MediaStream => {
			const canvas = document.createElement("canvas");
			canvas.width = 320;
			canvas.height = 180;
			const context = canvas.getContext("2d");
			if (context !== null) {
				context.fillStyle = "#3b82f6";
				context.fillRect(0, 0, 320, 180);
			}
			return canvas.captureStream(10);
		};
		const audio = (): MediaStream => {
			const context = new AudioContext();
			const destination = context.createMediaStreamDestination();
			const oscillator = context.createOscillator();
			oscillator.connect(destination);
			oscillator.start();
			return destination.stream;
		};
		Object.defineProperty(navigator, "mediaDevices", {
			value: {
				getDisplayMedia: async () => video(),
				getUserMedia: async (constraints: { video?: unknown }) =>
					constraints.video ? video() : audio(),
			},
		});
		class FakeRecorder extends EventTarget {
			static isTypeSupported() {
				return true;
			}
			state = "inactive";
			start() {
				this.state = "recording";
			}
			pause() {
				this.state = "paused";
			}
			resume() {
				this.state = "recording";
			}
			stop() {
				this.state = "inactive";
				this.dispatchEvent(new Event("stop"));
			}
		}
		Object.defineProperty(window, "MediaRecorder", { value: FakeRecorder });
	});
}

test("the recording studio captures, marks, pauses, polishes and opens a take in the editor", async ({
	page,
	request,
}, info) => {
	const project = await seedProject(request);
	const recordingId = "rec_0000000001";
	const assetId = "ast_0000000001";
	const base = {
		recording_id: recordingId,
		project_id: project.id,
		source: { kind: "browser" },
		fps: 30,
		duration_ms: 1400,
		bytes: 800,
		frames: 42,
		dropped: 0,
	};
	const limits = {
		max_seconds: 14_400,
		max_bytes: 1_000_000_000,
		min_free_bytes: 1_000_000,
		free_bytes: 212 * 1024 ** 3,
	};
	let take: Record<string, unknown> | null = null;
	let placed = false;
	const marks: Record<string, unknown>[] = [];

	await fakeStreams(page);
	await page.route("**/api/v1/recording/sources", (route) =>
		route.fulfill({
			status: 409,
			json: {
				code: "E_CAPTURE_UNAVAILABLE",
				message: "No desktop helper",
				details: { reason: "web" },
			},
		}),
	);
	await page.route("**/api/v1/recordings", (route) =>
		route.fulfill({ json: { recordings: take ? [take] : [] } }),
	);
	await page.route("**/api/v1/recordings/upload", async (route) => {
		expect(route.request().postDataJSON()).not.toHaveProperty("project_id");
		take = { ...base, state: "recording", marks, limits };
		await route.fulfill({ json: take });
	});
	await page.route(`**/api/v1/recordings/${recordingId}`, (route) =>
		route.fulfill({
			json: take ?? { ...base, state: "recording", marks, limits },
		}),
	);
	await page.route(
		`**/api/v1/recordings/${recordingId}/marks`,
		async (route) => {
			const sent = route.request().postDataJSON() as {
				kind: string;
				at_ms: number;
			};
			marks.push({
				n: marks.length + 1,
				kind: sent.kind,
				at_ms: sent.at_ms,
				actor: "local:ui",
				created_at: "2026-11-28T12:00:00Z",
			});
			take = { ...base, state: "recording", marks, limits };
			await route.fulfill({ json: take });
		},
	);
	await page.route(
		`**/api/v1/recordings/${recordingId}/finish`,
		async (route) => {
			take = { ...base, state: "ready", review: "pending", marks };
			await route.fulfill({ json: take });
		},
	);
	await page.route(
		`**/api/v1/recordings/${recordingId}/confirm`,
		async (route) => {
			take = { ...base, state: "ready", review: "added", asset_id: assetId };
			await route.fulfill({ json: take });
		},
	);
	await page.route(
		`**/api/v1/recordings/${recordingId}/place`,
		async (route) => {
			placed = true;
			await route.fulfill({ json: { revision: 1 } });
		},
	);
	await page.route(
		`**/api/v1/standalone/videos/${project.id}/promote`,
		(route) =>
			route.fulfill({
				json: {
					project_id: project.id,
					name: "Screen recording",
					description: "A take",
					goal: {},
					complete: true,
					updated: true,
				},
			}),
	);
	const documentRequest = new RegExp(
		`/api/v1/projects/${project.id}\\?detail=document`,
	);
	await page.route(documentRequest, (route) =>
		route.fulfill({
			json: {
				project_id: project.id,
				name: "Screen recording",
				revision: placed ? 1 : 0,
				document: {
					items: placed
						? { clip: { id: "clip", type: "clip", asset: assetId } }
						: {},
				},
			},
		}),
	);
	await page.route(
		`**/api/v1/projects/${project.id}/media/${assetId}/proxy`,
		(route) => route.fulfill({ status: 204 }),
	);

	await page.goto("/");
	await expect(page.getByRole("link", { name: "Record screen" })).toBeVisible();
	await page
		.getByRole("navigation", { name: "Main navigation" })
		.getByRole("link", { name: "Record", exact: true })
		.click();
	await expect(page).toHaveURL(/\/record$/);
	await expect(
		page.getByRole("heading", { name: "Record screen", level: 1 }),
	).toBeVisible();
	await expect(page.locator("[data-record-step]")).toHaveAttribute(
		"data-record-step",
		"browser",
	);

	// frames 24a and 24f: what the browser offers, and the checks of the microphone and the camera
	await expect(page.locator('[data-record-fact="format"]')).toBeVisible();
	await expect(page.locator('[data-record-fact="clicks"]')).toContainText(
		"Not recorded in a browser",
	);
	await page.getByRole("button", { name: "Test microphone" }).click();
	await expect(
		page.locator('[data-record-meter="microphone-check"]'),
	).toBeVisible();
	await page.getByRole("button", { name: "Preview camera" }).click();
	await expect(page.getByLabel("Camera preview")).toBeVisible();
	await shoot(page, info, "setup");
	await page.getByRole("button", { name: "Stop test" }).click();
	await page.getByRole("button", { name: "Stop preview" }).click();

	await page.locator("[data-record-start]").click();
	await expect(page.locator("[data-record-browser-live]")).toHaveAttribute(
		"data-record-browser-live",
		"recording",
	);
	// frame 24c: the clock, the level of the microphone, the marks, the free space and the limits
	await expect(page.locator("[data-record-clock]")).toBeVisible();
	await expect(page.locator('[data-record-meter="microphone"]')).toBeVisible();
	await page.locator('[data-record-mark="good"]').click();
	await expect(page.locator("[data-record-marks]")).toContainText("Take 1");
	await expect(page.locator("[data-record-limits]")).toContainText(
		"212.0 GB free",
	);
	await expect(page.locator("[data-record-limits]")).toContainText("4 hours");
	await shoot(page, info, "recording");
	await page.getByRole("button", { name: "Pause", exact: true }).click();
	await expect(page.locator("[data-record-browser-live]")).toHaveAttribute(
		"data-record-browser-live",
		"paused",
	);
	await shoot(page, info, "paused");
	await page.getByRole("button", { name: "Resume", exact: true }).click();
	await page.locator("[data-record-stop]").click();
	// frame 24d: where the take goes and what it holds, before it is added
	await expect(page.locator("[data-record-step]")).toHaveAttribute(
		"data-record-step",
		"review",
	);
	await expect(page.locator("[data-record-review-facts]")).toContainText(
		"A standalone session",
	);
	await shoot(page, info, "review");
	await page.locator("[data-record-add]").click();
	await page.getByRole("button", { name: /place.*timeline/i }).click();
	await expect(page.getByRole("button", { name: "Export MP4" })).toBeVisible();
	await expect(
		page.getByRole("button", { name: "Apply auto-zoom" }),
	).toBeDisabled();
	await shoot(page, info, "polish");

	// Save as Project: the take of a standalone session becomes a project
	await page.getByRole("button", { name: "Save as Project" }).click();
	const dialog = page.getByTestId("promote-project-dialog");
	for (const field of [
		"description",
		"specific",
		"measurable",
		"achievable",
		"relevant",
		"time-bound",
	]) {
		await dialog.locator(`#promote-${field}`).fill("A short take");
	}
	await page.getByTestId("promote-project-submit").click();
	await expect(page.getByRole("link", { name: "Open project" })).toBeVisible();

	await page.unroute(documentRequest);
	await page.getByRole("link", { name: "Open in Video Editor" }).click();
	await expect(page).toHaveURL(new RegExp(`/editor/${project.id}$`));
});

const sources = {
	displays: [{ id: "d1", name: "Display 1", width: 2560, height: 1440 }],
	windows: [{ id: "w1", name: "Notes", width: 1280, height: 720 }],
	microphones: [{ id: "m1", name: "Studio microphone", default: true }],
	cameras: [{ id: "c1", name: "Desk camera", default: true }],
	system_audio: true,
};

test("an agent's prepared plan waits for the person, who then starts, marks and stops the capture", async ({
	page,
}, info) => {
	const projectId = "prj_0000000099";
	const recordingId = "rec_0000000042";
	const base = {
		recording_id: recordingId,
		project_id: projectId,
		source: { kind: "display" },
		width: 2560,
		height: 1440,
		fps: 30,
		duration_ms: 0,
		frames: 0,
		dropped: 0,
		bytes: 0,
		actor: "agent:claude",
		created_at: "2026-11-28T12:00:00Z",
		text: "",
	};
	const plan = {
		source_id: "d1",
		fps: 30,
		microphone: "m1",
		notes: "Speak slowly",
	};
	const tracks = [
		{ kind: "screen", start_ms: 0, duration_ms: 0, bytes: 0 },
		{ kind: "microphone", start_ms: 0, duration_ms: 0, bytes: 0 },
	];
	let current: Record<string, unknown> = { ...base, state: "prepared", plan };
	const startBodies: unknown[] = [];

	await page.route("**/api/v1/recording/sources", (route) =>
		route.fulfill({ json: sources }),
	);
	await page.route("**/api/v1/recordings", async (route) => {
		if (route.request().method() === "POST") {
			startBodies.push(route.request().postDataJSON());
			current = {
				...base,
				state: "recording",
				duration_ms: 42_000,
				tracks,
				levels: { microphone: 420, system: 0 },
				limits: {
					max_seconds: 14_400,
					max_bytes: 1_000_000_000,
					min_free_bytes: 1_000_000,
					free_bytes: 212 * 1024 ** 3,
				},
				marks: [],
			};
			await route.fulfill({ json: current });
			return;
		}
		await route.fulfill({ json: { recordings: [current] } });
	});
	await page.route(`**/api/v1/recordings/${recordingId}`, (route) =>
		route.fulfill({ json: current }),
	);
	await page.route(
		`**/api/v1/recordings/${recordingId}/stop`,
		async (route) => {
			current = {
				...base,
				state: "ready",
				review: "pending",
				duration_ms: 134_000,
				tracks,
				marks: [],
			};
			await route.fulfill({ json: current });
		},
	);

	await page.goto("/record");
	await expect(page.locator("[data-record-step]")).toHaveAttribute(
		"data-record-step",
		"pick",
	);
	// frame 24e: what the agent prepared, and what an agent may and may not do
	await expect(page.locator("[data-record-prepared]")).toContainText(
		"Speak slowly",
	);
	await expect(page.locator("[data-record-who]")).toContainText(
		"An agent never starts or resumes a capture",
	);
	await expect(page.locator('[data-record-fact="system_audio"]')).toContainText(
		"Available",
	);
	// ADR-0051: the page started nothing by itself
	expect(startBodies).toEqual([]);
	await shoot(page, info, "prepared");

	await page.locator(`[data-record-prepared-start="${recordingId}"]`).click();
	await expect(page.locator("[data-record-step]")).toHaveAttribute(
		"data-record-step",
		"recording",
	);
	expect(startBodies).toEqual([{ recording_id: recordingId }]);
	await expect(page.locator("[data-record-clock]")).toHaveText("0:42");
	await expect(page.locator('[data-record-meter="microphone"]')).toBeVisible();
	await expect(page.locator("[data-record-limits]")).toContainText(
		"212.0 GB free",
	);
	await shoot(page, info, "native-recording");

	await page.locator("[data-record-stop]").click();
	await expect(page.locator("[data-record-step]")).toHaveAttribute(
		"data-record-step",
		"review",
	);
	await expect(page.locator("[data-record-review-facts]")).toContainText(
		"2:14",
	);
	await expect(page.locator("[data-record-review-facts]")).toContainText(
		"Screen, Microphone",
	);
	await shoot(page, info, "native-review");
});

test("the setup is usable by keyboard and at the width of a phone", async ({
	page,
}) => {
	await fakeStreams(page);
	await page.route("**/api/v1/recording/sources", (route) =>
		route.fulfill({
			status: 409,
			json: {
				code: "E_CAPTURE_UNAVAILABLE",
				message: "No desktop helper",
				details: { reason: "web" },
			},
		}),
	);
	await page.route("**/api/v1/recordings", (route) =>
		route.fulfill({ json: { recordings: [] } }),
	);
	await page.setViewportSize({ width: 390, height: 844 });
	await page.goto("/record");
	await expect(page.locator("[data-record-start]")).toBeVisible();
	const overflow = await page.evaluate(
		() => document.documentElement.scrollWidth - window.innerWidth,
	);
	expect(overflow).toBeLessThanOrEqual(0);

	// the layout tiles are radios: the arrow keys change the choice
	const first = page.getByRole("radio", { name: "Screen only" });
	await first.focus();
	await page.keyboard.press("ArrowRight");
	await expect(
		page.getByRole("radio", { name: "Picture in picture" }),
	).toBeChecked();

	// the Start button answers the keyboard
	await page.locator("[data-record-start]").focus();
	await expect(page.locator("[data-record-start]")).toBeFocused();
});
