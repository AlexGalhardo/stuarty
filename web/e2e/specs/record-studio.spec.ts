import { mkdirSync } from "node:fs";
import { join } from "node:path";
import AxeBuilder from "@axe-core/playwright";
import type { Page, TestInfo } from "@playwright/test";
import { expect, seedProject, test } from "./helpers";

// Every stage is saved in both themes, at the size of a desktop and of a phone, and checked with axe in both themes.
// With STUARTY_RECORD_SHOTS set the files go to that folder, to be compared with frames 24a to 24f of the design
// file; otherwise they go to the output folder of the test run, so an ordinary run leaves nothing behind.
const TAGS = ["wcag2a", "wcag2aa", "wcag21aa", "wcag22aa"];

// The shell scrolls inside its own frame, so the window is as tall as the longest stage and a screenshot shows it whole.
const DESKTOP = { width: 1440, height: 1900 };
const PHONE = { width: 390, height: 3400 };
test.use({ viewport: DESKTOP });

// A test here checks several stages with axe in two themes, which takes longer than one page does.
test.describe.configure({ timeout: 240_000 });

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

async function overflow(page: Page): Promise<number> {
	return page.evaluate(
		() => document.documentElement.scrollWidth - window.innerWidth,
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
		await page.screenshot({ path: join(folder, `${stage}-${theme}.png`) });
		await page.setViewportSize(PHONE);
		expect(await overflow(page), `${stage}, phone`).toBeLessThanOrEqual(0);
		await page.screenshot({
			path: join(folder, `${stage}-phone-${theme}.png`),
		});
		await page.setViewportSize(DESKTOP);
	}
}

// The browser APIs of a capture, with streams made in the page: a canvas for the screen and the camera, an
// oscillator for the microphone. Nothing here reads a real screen, microphone or camera. Every track is kept, so a
// test can tell that the page stopped them all.
async function fakeStreams(page: Page): Promise<void> {
	await page.addInitScript(() => {
		const tracks: MediaStreamTrack[] = [];
		const asked: unknown[] = [];
		Object.assign(window, { fakeTracks: tracks, fakeAsked: asked });
		const keep = (stream: MediaStream): MediaStream => {
			tracks.push(...stream.getTracks());
			return stream;
		};
		const video = (): MediaStream => {
			const canvas = document.createElement("canvas");
			canvas.width = 320;
			canvas.height = 180;
			const context = canvas.getContext("2d");
			if (context !== null) {
				context.fillStyle = "#3b82f6";
				context.fillRect(0, 0, 320, 180);
			}
			return keep(canvas.captureStream(10));
		};
		const audio = (): MediaStream => {
			const context = new AudioContext();
			const destination = context.createMediaStreamDestination();
			const oscillator = context.createOscillator();
			oscillator.connect(destination);
			oscillator.start();
			return keep(destination.stream);
		};
		const named = (kind: string, id: string, label: string) => ({
			kind,
			deviceId: id,
			label,
			groupId: "",
		});
		Object.defineProperty(navigator, "mediaDevices", {
			value: {
				getDisplayMedia: async (constraints: unknown) => {
					asked.push(constraints);
					return video();
				},
				getUserMedia: async (constraints: { video?: unknown }) => {
					asked.push(constraints);
					return constraints.video ? video() : audio();
				},
				enumerateDevices: async () => [
					named("audioinput", "mic-1", "Studio microphone"),
					named("audioinput", "mic-2", "Headset"),
					named("videoinput", "cam-1", "Desk camera"),
				],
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

function liveTracks(page: Page): Promise<number> {
	return page.evaluate(
		() =>
			(
				window as unknown as { fakeTracks: MediaStreamTrack[] }
			).fakeTracks.filter((track) => track.readyState === "live").length,
	);
}

// What the list of recordings says about native capture (SDD-025 section 21.8): the page asks the sources only
// where it is available, so a test that mocks the list says which of the two it plays.
const NO_NATIVE = { available: false, reason: "web" };
const NATIVE = { available: true };

async function noDesktopHelper(page: Page): Promise<void> {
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
}

const limits = {
	max_seconds: 14_400,
	max_bytes: 2 * 1024 ** 3,
	min_free_bytes: 1_000_000,
	free_bytes: 212 * 1024 ** 3,
};

const recordingId = "rec_0000000001";
const sessionId = "prj_0000000077";
const assetId = "ast_0000000001";
const browserTake = {
	recording_id: recordingId,
	project_id: sessionId,
	project: { name: "Screen recording", standalone: true },
	timeline_id: sessionId,
	source: { kind: "browser", name: "Browser" },
	fps: 30,
	duration_ms: 1400,
	bytes: 800,
	frames: 42,
	dropped: 0,
};

const documentOf = (id: string) =>
	new RegExp(`/api/v1/projects/${id}\\?detail=document`);

test("the recording studio captures, marks, pauses and polishes a take, and attaches it to a project", async ({
	page,
	request,
}, info) => {
	const project = await seedProject(request, { name: "Launch video" });
	let take: Record<string, unknown> | null = null;
	const placedIn: string[] = [];
	const edits: { op: string }[] = [];
	const marks: Record<string, unknown>[] = [];
	const uploads: unknown[] = [];
	const confirms: unknown[] = [];

	await fakeStreams(page);
	await noDesktopHelper(page);
	await page.route("**/api/v1/recordings", (route) =>
		route.fulfill({
			json: { recordings: take ? [take] : [], capture: NO_NATIVE },
		}),
	);
	await page.route("**/api/v1/recordings/upload", async (route) => {
		uploads.push(route.request().postDataJSON());
		take = { ...browserTake, state: "recording", marks, limits };
		await route.fulfill({ json: take });
	});
	await page.route(`**/api/v1/recordings/${recordingId}`, (route) =>
		route.fulfill({
			json: take ?? { ...browserTake, state: "recording", marks, limits },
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
			take = { ...browserTake, state: "recording", marks, limits };
			await route.fulfill({ json: take });
		},
	);
	await page.route(
		`**/api/v1/recordings/${recordingId}/finish`,
		async (route) => {
			take = { ...browserTake, state: "ready", review: "pending", marks };
			await route.fulfill({ json: take });
		},
	);
	await page.route(
		`**/api/v1/recordings/${recordingId}/confirm`,
		async (route) => {
			const body = route.request().postDataJSON() as { project_id?: string };
			confirms.push(body);
			const id = body.project_id ?? sessionId;
			take = {
				...browserTake,
				project_id: id,
				project:
					id === sessionId
						? browserTake.project
						: { name: "Launch video", standalone: false },
				timeline_id: id,
				state: "ready",
				review: "added",
				asset_id: assetId,
			};
			await route.fulfill({ json: take });
		},
	);
	// the first answer is the one of files that are still being prepared: the page asks again
	let notReady = true;
	await page.route(
		`**/api/v1/recordings/${recordingId}/place`,
		async (route) => {
			if (notReady) {
				notReady = false;
				await route.fulfill({
					status: 409,
					json: { code: "E_ASSET_NOT_READY", message: "Not yet" },
				});
				return;
			}
			placedIn.push(String(take?.project_id));
			await route.fulfill({ json: { revision: 1 } });
		},
	);
	for (const id of [sessionId, project.id]) {
		await page.route(documentOf(id), (route) =>
			route.fulfill({
				json: {
					project_id: id,
					name: "Screen recording",
					standalone: id === sessionId,
					revision: placedIn.includes(id) ? 1 : 0,
					document: {
						items: placedIn.includes(id)
							? { clip: { id: "clip", type: "clip", asset: assetId } }
							: {},
					},
				},
			}),
		);
		await page.route(
			`**/api/v1/projects/${id}/media/${assetId}/proxy`,
			(route) => route.fulfill({ status: 204 }),
		);
		await page.route(`**/api/v1/projects/${id}/edit`, async (route) => {
			const sent = route.request().postDataJSON() as {
				operations: { op: string }[];
			};
			edits.push(...sent.operations);
			await route.fulfill({ json: { revision: 2 } });
		});
	}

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

	// frames 24a and 24f: what the browser offers, what to record, and the checks of the microphone and the camera
	await expect(page.locator('[data-record-fact="format"]')).toBeVisible();
	await expect(page.locator('[data-record-fact="clicks"]')).toContainText(
		"Not recorded in a browser",
	);
	await page.getByRole("button", { name: "Window", exact: true }).click();
	expect(await liveTracks(page)).toBe(0);
	await page.getByRole("button", { name: "Test microphone" }).click();
	await expect(
		page.locator('[data-record-meter="microphone-check"]'),
	).toBeVisible();
	await page.getByRole("combobox", { name: "Microphone to record" }).click();
	await page.getByRole("option", { name: "Headset" }).click();
	await page.getByRole("switch", { name: "Webcam" }).click();
	await page.getByRole("button", { name: "Preview camera" }).click();
	await expect(page.getByLabel("Camera preview")).toBeVisible();
	await page.getByText("Picture in picture").click();
	await expect(page.locator('[data-record-preview="pip"]')).toBeVisible();
	await shoot(page, info, "setup");
	// the new microphone took the place of the first one: one microphone and one camera are open
	await expect.poll(() => liveTracks(page)).toBe(2);
	await page.getByText("Screen only").click();
	await page
		.getByRole("combobox", { name: "Background" })
		.selectOption("#233459");
	// turning the camera off releases it
	await page.getByRole("switch", { name: "Webcam" }).click();
	await expect.poll(() => liveTracks(page)).toBe(1);

	// the countdown: a cancel records nothing and releases every stream, the ones of the checks included
	await page.locator("[data-record-start]").click();
	await expect(page.locator("[data-record-countdown]")).toBeVisible();
	await expect(page.getByRole("button", { name: "Cancel" })).toBeFocused();
	await page.keyboard.press("Enter");
	await expect(page.locator("[data-record-countdown]")).toHaveCount(0);
	await expect.poll(() => liveTracks(page)).toBe(0);
	expect(uploads).toEqual([]);

	await page.locator("[data-record-start]").click();
	await expect(page.locator("[data-record-browser-live]")).toHaveAttribute(
		"data-record-browser-live",
		"recording",
	);
	// a standalone session: no project was named, and the browser was asked for what the person picked
	expect(uploads).toHaveLength(1);
	expect(uploads[0]).not.toHaveProperty("project_id");
	const asked = await page.evaluate(
		() => (window as unknown as { fakeAsked: unknown[] }).fakeAsked,
	);
	expect(asked.slice(-2)).toEqual([
		{ video: { displaySurface: "window" }, audio: false },
		{ audio: { deviceId: "mic-2" } },
	]);
	// frame 24c: the clock, the level of the microphone, the marks, the free space and the limits
	await expect(page.locator("[data-record-clock]")).toBeVisible();
	await expect(page.locator('[data-record-band="recording"]')).toBeVisible();
	await expect(page.locator('[data-record-meter="microphone"]')).toBeVisible();
	await expect(page.getByLabel("Screen preview")).toBeVisible();
	await page.locator('[data-record-mark="good"]').click();
	await expect(page.locator("[data-record-marks]")).toContainText("Take 1");
	await expect(page.locator("[data-record-limits]")).toContainText("212.0 GB");
	await expect(page.locator("[data-record-limits]")).toContainText("4 h");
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
	expect(await liveTracks(page)).toBe(0);
	await expect(page.locator("[data-record-review-facts]")).toContainText(
		"A standalone session",
	);
	await expect(page.locator("[data-record-notice]")).toContainText(
		"Agents with access to this project",
	);
	await shoot(page, info, "review");

	// the confirmed take goes on the timeline by itself, with the background of the setup
	await page.locator("[data-record-add]").click();
	await expect(page.getByRole("button", { name: "Export MP4" })).toBeEnabled();
	expect(confirms).toEqual([{ project_id: sessionId }]);
	expect(placedIn).toEqual([sessionId]);
	await expect
		.poll(() => edits.map((edit) => edit.op))
		.toEqual(["recording.apply_layout", "recording.set_background"]);
	await expect(
		page.getByRole("button", { name: "Apply auto-zoom" }),
	).toBeDisabled();
	await expect(page.locator("[data-record-no-pointer]")).toBeVisible();
	await expect(
		page
			.locator(`[data-record-take="${recordingId}"]`)
			.getByRole("link", { name: "Open in Video Editor" }),
	).toHaveAttribute("href", `/editor/${sessionId}`);
	await shoot(page, info, "polish");

	// Attach to project: the same notice, what stays behind, and the take goes to the timeline of the project
	await page.locator("[data-record-attach-open]").click();
	const attach = page.getByTestId("record-attach-dialog");
	await expect(attach).toContainText("Agents with access to this project");
	await expect(attach.locator("[data-record-attach]")).toBeDisabled();
	await attach.getByRole("combobox", { name: "Project to attach to" }).click();
	await page.getByRole("option", { name: "Launch video" }).first().click();
	expect(await axeFindings(page), "axe, attach").toEqual([]);
	await page.screenshot({ path: join(shotsFolder(info), "attach-light.png") });
	await attach.locator("[data-record-attach]").click();
	await expect(attach).toHaveCount(0);
	const openProject = page.getByRole("link", { name: "Open project" });
	await expect(openProject).toBeVisible();
	const target = (await openProject.getAttribute("href"))?.split("/").at(-1);
	expect(confirms.at(-1)).toEqual({ project_id: target });
	await expect(page.locator("[data-record-attach-open]")).toHaveCount(0);
});

test("a kept take opens again, becomes a project and opens in the video editor, and deleting another leaves it", async ({
	page,
	request,
}, info) => {
	const project = await seedProject(request);
	const take = {
		...browserTake,
		project_id: project.id,
		timeline_id: project.id,
		state: "ready",
		review: "added",
		asset_id: assetId,
		events_count: 3,
	};
	const other = {
		...browserTake,
		recording_id: "rec_0000000002",
		source: { kind: "window", name: "Old take" },
		state: "ready",
		review: "dismissed",
	};
	let recordings: Record<string, unknown>[] = [take, other];
	const edits: { op: string }[] = [];
	const timelines: (string | null | undefined)[] = [];
	await fakeStreams(page);
	await noDesktopHelper(page);
	await page.route("**/api/v1/recordings", (route) =>
		route.fulfill({ json: { recordings, capture: NO_NATIVE } }),
	);
	await page.route(`**/api/v1/recordings/${recordingId}`, (route) =>
		route.fulfill({ json: take }),
	);
	await page.route(
		"**/api/v1/recordings/rec_0000000002/cancel",
		async (route) => {
			recordings = [take, { ...other, state: "cancelled", review: "" }];
			await route.fulfill({ json: recordings[1] });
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
	await page.route(documentOf(project.id), (route) => {
		timelines.push(
			new URL(route.request().url()).searchParams.get("timeline_id"),
		);
		return route.fulfill({
			json: {
				project_id: project.id,
				name: "Screen recording",
				standalone: true,
				revision: 1,
				document: {
					items: { clip: { id: "clip", type: "clip", asset: assetId } },
				},
			},
		});
	});
	await page.route(
		`**/api/v1/projects/${project.id}/media/${assetId}/proxy`,
		(route) => route.fulfill({ status: 204 }),
	);
	await page.route(`**/api/v1/projects/${project.id}/edit`, async (route) => {
		const sent = route.request().postDataJSON() as {
			operations: { op: string }[];
			timeline_id?: string;
		};
		edits.push(...sent.operations);
		timelines.push(sent.timeline_id);
		await route.fulfill({ json: { revision: 2 } });
	});

	await page.goto("/record");
	const row = page.locator(`[data-record-take="${recordingId}"]`);
	// an added take is an asset of its project: it is not deleted here
	await expect(row.getByRole("button", { name: "Delete" })).toHaveCount(0);
	await row.getByRole("button", { name: "Open take" }).click();

	// auto-zoom, smooth cursor and click highlights are one click each
	await page.getByRole("button", { name: "Apply auto-zoom" }).click();
	await page.getByRole("button", { name: "Show smooth cursor" }).click();
	await page.getByRole("button", { name: "Highlight clicks" }).click();
	await expect
		.poll(() => edits.map((edit) => edit.op))
		.toEqual([
			"recording.auto_zoom",
			"recording.set_cursor",
			"recording.set_click_highlight",
		]);
	// the id of a project does not say which of its timelines is meant, so every call names the one of the take
	expect(timelines.length).toBeGreaterThan(3);
	expect(new Set(timelines)).toEqual(new Set([project.id]));

	// deleting another take of the list keeps the one on screen
	await page
		.locator('[data-record-take="rec_0000000002"]')
		.getByRole("button", { name: "Delete" })
		.click();
	await expect(page.locator('[data-record-take="rec_0000000002"]')).toHaveCount(
		0,
	);
	await expect(page.getByTestId("record-polish")).toBeVisible();
	await shoot(page, info, "polish-pointer");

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

	await page.unroute(documentOf(project.id));
	await page
		.getByTestId("record-polish")
		.getByRole("link", { name: "Open in Video Editor" })
		.click();
	await expect(page).toHaveURL(new RegExp(`/editor/${project.id}$`));
});

const sources = {
	displays: [{ id: "d1", name: "Display 1", width: 2560, height: 1440 }],
	windows: [{ id: "w1", name: "Notes", width: 1280, height: 720 }],
	microphones: [
		{ id: "m0", name: "Built-in microphone", default: true },
		{ id: "m1", name: "Studio microphone", default: false },
	],
	cameras: [{ id: "c1", name: "Desk camera", default: true }],
	system_audio: true,
};

test("an agent's prepared plan waits for the person, who can adjust it, and then starts, marks and stops the capture", async ({
	page,
}, info) => {
	const id = "rec_0000000042";
	const base = {
		recording_id: id,
		project_id: "prj_0000000099",
		project: { name: "Agent project", standalone: false },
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
		fps: 60,
		microphone: "m1",
		system_audio: true,
		notes: "Speak slowly",
	};
	const tracks = [
		{ kind: "screen", start_ms: 0, duration_ms: 0, bytes: 0 },
		{ kind: "microphone", start_ms: 0, duration_ms: 0, bytes: 0 },
		{ kind: "system", start_ms: 0, duration_ms: 0, bytes: 0 },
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
				levels: { microphone: 420, system: 150 },
				limits,
				marks: [],
			};
			await route.fulfill({ json: current });
			return;
		}
		await route.fulfill({ json: { recordings: [current], capture: NATIVE } });
	});
	await page.route(`**/api/v1/recordings/${id}`, (route) =>
		route.fulfill({ json: current }),
	);
	await page.route(`**/api/v1/recordings/${id}/stop`, async (route) => {
		current = {
			...base,
			state: "ready",
			review: "pending",
			duration_ms: 134_000,
			tracks,
			marks: [],
		};
		await route.fulfill({ json: current });
	});

	await page.goto("/record");
	await expect(page.locator("[data-record-step]")).toHaveAttribute(
		"data-record-step",
		"pick",
	);
	// frame 24e: what the agent prepared, by the names of the helper, and what an agent may and may not do
	const prepared = page.locator(`[data-record-prepared-item="${id}"]`);
	await expect(prepared).toContainText("Agent project");
	await expect(prepared).toContainText("Display 1, 2560 × 1440");
	await expect(prepared).toContainText("Studio microphone");
	await expect(prepared).toContainText("Speak slowly");
	await expect(page.locator("[data-record-who]")).toContainText(
		"An agent never starts or resumes a capture",
	);
	await expect(page.locator('[data-record-fact="system_audio"]')).toContainText(
		"Available",
	);
	await shoot(page, info, "prepared");

	// Adjust only fills the setup of the person
	await page.locator(`[data-record-prepared-adjust="${id}"]`).click();
	await expect(
		page.getByRole("switch", { name: "System sound" }),
	).toBeChecked();
	await expect(
		page.getByRole("combobox", { name: "Microphone to record" }),
	).toContainText("Studio microphone");
	await expect(
		page.getByRole("combobox", { name: "Frames per second" }),
	).toContainText("60");
	await page.getByRole("switch", { name: "Webcam" }).click();
	await shoot(page, info, "native-setup");
	// ADR-0051: the page started nothing by itself
	expect(startBodies).toEqual([]);

	await page.locator(`[data-record-prepared-start="${id}"]`).click();
	await expect(page.locator("[data-record-countdown]")).toBeVisible();
	expect(startBodies).toEqual([]);
	await expect(page.locator("[data-record-step]")).toHaveAttribute(
		"data-record-step",
		"recording",
	);
	expect(startBodies).toEqual([{ recording_id: id }]);
	await expect(page.locator("[data-record-clock]")).toHaveText("0:42");
	await expect(page.locator('[data-record-meter="microphone"]')).toBeVisible();
	await expect(page.locator('[data-record-meter="system"]')).toBeVisible();
	await expect(page.locator("[data-record-limits]")).toContainText("212.0 GB");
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
		"Screen, Microphone, System sound",
	);
	await shoot(page, info, "native-review");
});

// The take of the tests below. The service says what its project is; the list of projects only fills the choices.
const realId = "prj_0000000055";
const realTake = {
	...browserTake,
	project_id: realId,
	timeline_id: realId,
	project: { name: "Not in the list", standalone: false },
	state: "ready",
	review: "pending",
};

// Serves one take, and keeps the body of every confirm. A confirm is refused, so the take stays on the screen.
async function serveTake(
	page: Page,
	take: () => Record<string, unknown>,
): Promise<unknown[]> {
	const confirms: unknown[] = [];
	const { recording_id: id } = take();
	await fakeStreams(page);
	await noDesktopHelper(page);
	await page.route("**/api/v1/recordings", (route) =>
		route.fulfill({ json: { recordings: [take()], capture: NO_NATIVE } }),
	);
	await page.route(`**/api/v1/recordings/${id}`, (route) =>
		route.fulfill({ json: take() }),
	);
	await page.route(`**/api/v1/recordings/${id}/confirm`, async (route) => {
		confirms.push(route.request().postDataJSON());
		await route.fulfill({
			status: 409,
			json: { code: "E_INVALID_STATE", message: "Refused by the test" },
		});
	});
	return confirms;
}

test("a real project is named while the list of projects loads, and it is the one the confirm sends", async ({
	page,
}, info) => {
	const confirms = await serveTake(page, () => realTake);
	let release = (): void => undefined;
	const held = new Promise<void>((resolve) => {
		release = resolve;
	});
	await page.route("**/api/v1/projects?*", async (route) => {
		await held;
		await route.fulfill({ json: { projects: [], next_cursor: null } });
	});
	await page.goto("/record");
	const facts = page.locator("[data-record-review-facts]");
	const add = page.locator("[data-record-add]");
	await expect(facts).toContainText("Not in the list");
	await expect(facts).not.toContainText("A standalone session");
	await expect(add).toHaveText("Confirm and take to the project");
	await add.click();
	await expect.poll(() => confirms).toEqual([{ project_id: realId }]);

	// the list arrives without the project, as for one in the trash: it is still a project, with no choice of another
	release();
	await expect(add).toBeEnabled();
	await expect(facts).toContainText("Not in the list");
	await expect(page.locator("[data-record-review-project]")).toHaveCount(0);
	await expect(page.locator("[data-record-take]")).toContainText(
		"Not in the list",
	);
	await shoot(page, info, "review-project");
});

test("a list of projects that fails says so and loads again, and the confirm sends the project the person picks", async ({
	page,
	request,
}) => {
	await seedProject(request, { name: "Launch video" });
	const confirms = await serveTake(page, () => ({
		...realTake,
		project_id: sessionId,
		project: { name: "Screen recording", standalone: true },
	}));
	await page.route("**/api/v1/projects?*", (route) =>
		route.fulfill({
			status: 500,
			json: { code: "E_INTERNAL", message: "Down" },
		}),
	);
	await page.goto("/record");
	const facts = page.locator("[data-record-review-facts]");
	const add = page.locator("[data-record-add]");
	await expect(facts).toContainText("A standalone session");
	const note = page.locator('[data-record-projects="failed"]');
	await expect(note).toBeVisible();
	await add.click();
	await expect.poll(() => confirms).toEqual([{ project_id: sessionId }]);

	await page.unroute("**/api/v1/projects?*");
	await note.getByRole("button", { name: "Try again" }).click();
	const choice = facts.getByRole("combobox", { name: "Project" });
	await expect(choice).toContainText("A standalone session");
	const answer = page.waitForResponse(
		(response) => response.url().includes("/api/v1/projects?") && response.ok(),
	);
	await page.reload();
	const listed = (await (await answer).json()) as {
		projects: { id: string; name: string }[];
	};
	await choice.click();
	await page.getByRole("option", { name: "Launch video" }).first().click();
	await expect(choice).toContainText("Launch video");
	const picked = listed.projects.find((p) => p.name === "Launch video");
	await add.click();
	await expect
		.poll(() => confirms.at(-1))
		.toEqual({ project_id: picked?.id ?? "missing" });
});

test("a take whose project cannot be read waits: it is no session, and Confirm is off until the page can name it", async ({
	page,
}, info) => {
	let take: Record<string, unknown> = { ...realTake, project: undefined };
	const confirms = await serveTake(page, () => take);
	await page.goto("/record");
	const facts = page.locator("[data-record-review-facts]");
	const add = page.locator("[data-record-add]");
	await expect(facts).toContainText(realId);
	await expect(facts).not.toContainText("A standalone session");
	await expect(add).toBeDisabled();
	await shoot(page, info, "review-unknown");

	take = realTake;
	await page.locator("[data-record-check-again]").click();
	await expect(facts).toContainText("Not in the list");
	await add.click();
	await expect.poll(() => confirms).toEqual([{ project_id: realId }]);
});

test("the attach dialog never says there is no project when the list failed", async ({
	page,
	request,
}) => {
	await seedProject(request, { name: "Launch video" });
	await serveTake(page, () => ({
		...browserTake,
		state: "ready",
		review: "added",
		asset_id: assetId,
	}));
	await page.route(documentOf(sessionId), (route) =>
		route.fulfill({
			json: {
				project_id: sessionId,
				name: "Screen recording",
				standalone: true,
				revision: 1,
				document: {
					items: { clip: { id: "clip", type: "clip", asset: assetId } },
				},
			},
		}),
	);
	await page.route("**/api/v1/projects?*", (route) =>
		route.fulfill({
			status: 500,
			json: { code: "E_INTERNAL", message: "Down" },
		}),
	);
	await page.goto("/record");
	await page.getByRole("button", { name: "Open take" }).click();
	await page.locator("[data-record-attach-open]").click();
	const dialog = page.getByTestId("record-attach-dialog");
	await expect(dialog.locator('[data-record-projects="failed"]')).toBeVisible();
	await expect(dialog).not.toContainText("You have no project yet");
	await expect(dialog.locator("[data-record-attach]")).toBeDisabled();

	await page.unroute("**/api/v1/projects?*");
	await dialog.getByRole("button", { name: "Try again" }).click();
	await dialog.getByRole("combobox", { name: "Project to attach to" }).click();
	await page.getByRole("option", { name: "Launch video" }).first().click();
	await expect(dialog.locator("[data-record-attach]")).toBeEnabled();
});

test("a kept take says its project, and Add sends that one", async ({
	page,
}) => {
	const confirms = await serveTake(page, () => ({
		...realTake,
		review: "dismissed",
	}));
	await page.goto("/record");
	const kept = page.locator(`[data-record-kept-item="${recordingId}"]`);
	await expect(kept).toContainText("Not in the list");
	await kept.locator("[data-record-kept-add]").click();
	await expect.poll(() => confirms).toEqual([{ project_id: realId }]);
});

test("a prepared plan shows its own project, not the one of the setup, and Adjust keeps it", async ({
	page,
	request,
}) => {
	await seedProject(request, { name: "Launch video" });
	await page.route("**/api/v1/recording/sources", (route) =>
		route.fulfill({ json: sources }),
	);
	await page.route("**/api/v1/recordings", (route) =>
		route.fulfill({
			json: {
				recordings: [
					{
						...realTake,
						review: undefined,
						source: { kind: "display" },
						state: "prepared",
						actor: "agent:claude",
						plan: { source_id: "d1", fps: 60 },
					},
				],
				capture: NATIVE,
			},
		}),
	);
	await page.goto("/record");
	const plan = page.locator(`[data-record-prepared-item="${recordingId}"]`);
	const destination = page.getByRole("combobox", { name: "Save the take in" });
	await destination.click();
	await page.getByRole("option", { name: "Launch video" }).first().click();
	await expect(destination).toContainText("Launch video");
	await expect(plan).toContainText("Not in the list");
	await expect(plan).not.toContainText("Launch video");

	await plan.locator("[data-record-prepared-adjust]").click();
	await expect(destination).toContainText("Not in the list");
});

test("leaving the page during the countdown, or while the browser is asked, starts nothing and leaves no stream open", async ({
	page,
}) => {
	const uploads: string[] = [];
	await fakeStreams(page);
	await noDesktopHelper(page);
	await page.route("**/api/v1/recordings", (route) =>
		route.fulfill({ json: { recordings: [], capture: NO_NATIVE } }),
	);
	await page.route("**/api/v1/recordings/upload", async (route) => {
		uploads.push(route.request().url());
		await route.fulfill({ json: { ...browserTake, state: "recording" } });
	});
	const home = page
		.getByRole("navigation", { name: "Main navigation" })
		.getByRole("link", { name: "Home", exact: true });

	await page.goto("/record");
	await page.locator("[data-record-start]").click();
	await expect(page.locator("[data-record-countdown]")).toBeVisible();
	await home.click();
	await expect(page).toHaveURL(/\/$/);
	await expect.poll(() => liveTracks(page)).toBe(0);

	// the browser answers after the page was left: the microphone it gives is turned off at once
	await page
		.getByRole("navigation", { name: "Main navigation" })
		.getByRole("link", { name: "Record", exact: true })
		.click();
	await page.evaluate(() => {
		const media = navigator.mediaDevices;
		const ask = media.getUserMedia.bind(media);
		media.getUserMedia = (constraints) =>
			new Promise((resolve) => {
				window.addEventListener(
					"answer",
					() => void ask(constraints).then(resolve),
					{ once: true },
				);
			});
	});
	await page.getByRole("button", { name: "Test microphone" }).click();
	await home.click();
	await expect(page).toHaveURL(/\/$/);
	const before = await page.evaluate(
		() => (window as unknown as { fakeTracks: unknown[] }).fakeTracks.length,
	);
	await page.evaluate(() => window.dispatchEvent(new Event("answer")));
	await expect
		.poll(() =>
			page.evaluate(
				() =>
					(window as unknown as { fakeTracks: unknown[] }).fakeTracks.length,
			),
		)
		.toBe(before + 1);
	await expect.poll(() => liveTracks(page)).toBe(0);
	expect(uploads).toEqual([]);

	// the server answers the begin after the page was left: the recording is cancelled, so nobody records unseen
	let answer: () => void = () => {};
	const answered = new Promise<void>((resolve) => {
		answer = resolve;
	});
	await page.route("**/api/v1/recordings/upload", async (route) => {
		await answered;
		await route.fulfill({ json: { ...browserTake, state: "recording" } });
	});
	await page.route(`**/api/v1/recordings/${recordingId}/cancel`, (route) =>
		route.fulfill({ json: { ...browserTake, state: "cancelled" } }),
	);
	await page.goto("/record");
	const begun = page.waitForRequest("**/api/v1/recordings/upload");
	await page.locator("[data-record-start]").click();
	await begun;
	await home.click();
	await expect(page).toHaveURL(/\/$/);
	const cancelled = page.waitForRequest(
		`**/api/v1/recordings/${recordingId}/cancel`,
	);
	answer();
	await cancelled;
	await expect.poll(() => liveTracks(page)).toBe(0);
});

test("the setup fits a desktop and a phone in Brazilian Portuguese", async ({
	page,
}, info) => {
	await fakeStreams(page);
	await noDesktopHelper(page);
	await page.route("**/api/v1/recordings", (route) =>
		route.fulfill({ json: { recordings: [], capture: NO_NATIVE } }),
	);
	await page.addInitScript(() => localStorage.setItem("vv.lang", "pt-BR"));
	await page.goto("/record");
	await expect(
		page.getByRole("heading", { name: "Gravar tela", level: 1 }),
	).toBeVisible();
	await expect(page.locator("[data-record-start]")).toBeEnabled();
	const folder = shotsFolder(info);
	mkdirSync(folder, { recursive: true });
	expect(await axeFindings(page)).toEqual([]);
	await page.screenshot({ path: join(folder, "setup-pt-BR.png") });
	await page.setViewportSize(PHONE);
	expect(await overflow(page)).toBeLessThanOrEqual(0);
	await page.screenshot({ path: join(folder, "setup-phone-pt-BR.png") });
});

test("the setup is usable by keyboard and at the width of a phone, and choosing a project keeps the choices", async ({
	page,
	request,
}) => {
	const project = await seedProject(request, { name: "Keyboard project" });
	await fakeStreams(page);
	await noDesktopHelper(page);
	await page.route("**/api/v1/recordings", (route) =>
		route.fulfill({ json: { recordings: [], capture: NO_NATIVE } }),
	);
	await page.setViewportSize({ width: 390, height: 844 });
	await page.goto("/record");
	await expect(page.locator("[data-record-start]")).toBeVisible();
	expect(await overflow(page)).toBeLessThanOrEqual(0);

	// the layout tiles are radios: the arrow keys change the choice
	const first = page.getByRole("radio", { name: "Screen only" });
	await first.focus();
	await page.keyboard.press("ArrowRight");
	await expect(
		page.getByRole("radio", { name: "Picture in picture" }),
	).toBeChecked();

	// the switches and the kind of capture answer the keyboard
	const camera = page.getByRole("switch", { name: "Webcam" });
	await camera.focus();
	await page.keyboard.press("Space");
	await expect(camera).toBeChecked();
	const tab = page.getByRole("button", { name: "Browser tab" });
	await tab.focus();
	await page.keyboard.press("Enter");
	await expect(tab).toHaveAttribute("aria-pressed", "true");

	// the project of the take is one of the choices, not a reload of the page
	await page.getByRole("combobox", { name: "Save the take in" }).click();
	await page.getByRole("option", { name: "Keyboard project" }).first().click();
	await expect(
		page.getByRole("combobox", { name: "Save the take in" }),
	).toContainText("Keyboard project");
	await expect(camera).toBeChecked();
	await expect(tab).toHaveAttribute("aria-pressed", "true");
	expect(project.id).toMatch(/^prj_/);

	// the Start button answers the keyboard, and the take goes to that project
	const begun = page.waitForRequest("**/api/v1/recordings/upload");
	await page.locator("[data-record-start]").focus();
	await page.keyboard.press("Enter");
	const body = (await begun).postDataJSON() as { project_id?: string };
	expect(body.project_id).toMatch(/^prj_/);
});
