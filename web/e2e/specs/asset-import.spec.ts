import { readFileSync } from "node:fs";

import { audioClip, caller, expect, test, testClip } from "./helpers";
import { testPhoto } from "./image-support";

// Epic 106 (SDD-011 section 14.13, author decision D-160): a file goes into the library with no project and no
// typed path, every import asks whether to keep a copy in the library, a file in the library is linked into a
// project in one click, and its detail says where it is used. The files are real ones, made by FFmpeg and read by
// the real ingest.
test.describe.configure({ timeout: 180_000 });

const PROMPT_EN =
	"Do you want to keep a copy of this import in your Stuarty asset library?";
const PROMPT_PT =
	"Você quer guardar uma cópia desse import na sua biblioteca de assets do Stuarty?";

// The workspace of a local run is kept between runs, and the same bytes are the same file, so every file of this
// spec has a variant of its own for each run: a file that an earlier run left in a project would not be "library
// only".
// The runner lists the tests in one process and runs them in others: the number is made once and handed on by the
// environment, so every process names the same tests.
process.env.STUARTY_E2E_RUN_NUMBER ??= String(Date.now());
const RUN = Number(process.env.STUARTY_E2E_RUN_NUMBER);
const PICTURE = 200 + (RUN % 4000);
const CLIP = 5000 + (RUN % 4000);
const SOUND = 100 + (RUN % 100);
const OTHER_SOUND = 100 + ((RUN + 50) % 100);
const variant = (offset: number): number => CLIP + offset * 4000;

const SECTIONS = [
	{
		path: "/visual-assets",
		name: `photo-${PICTURE}.png`,
		file: () => testPhoto(PICTURE),
		heading: "Images",
	},
	{
		path: "/video-assets",
		name: `gradient10-${CLIP}.mp4`,
		file: () => testClip(CLIP),
		heading: "Videos",
	},
	{
		path: "/sound-assets",
		name: `tone4-${SOUND}.wav`,
		file: () => audioClip(SOUND),
		heading: "Sounds",
	},
] as const;

test.describe("library imports with no project", () => {
	for (const section of SECTIONS) {
		test(`${section.path}: drop-style import of ${section.name} asks the copy question and keeps the file`, async ({
			page,
		}) => {
			await page.goto(section.path);
			await expect(page.getByTestId("asset-dropzone")).toBeVisible();
			// No path is typed: the person chooses the file from the computer.
			await page.getByTestId("asset-file-input").setInputFiles(section.file());

			const modal = page.getByTestId("library-copy-modal");
			await expect(modal.getByTestId("library-copy-prompt")).toHaveText(
				PROMPT_EN,
			);
			// In the library itself there is nothing to choose but to keep the copy, or to cancel.
			await expect(modal.getByTestId("library-copy-only-here")).toHaveCount(0);
			await modal.getByTestId("library-copy-keep").click();
			await expect(page.getByTestId("asset-import-done")).toBeVisible();

			const card = page
				.locator("[data-asset-hash]")
				.filter({ hasText: section.name });
			await expect(async () => {
				await page.reload();
				await expect(card.first()).toBeVisible({ timeout: 1500 });
			}).toPass({ timeout: 60_000 });

			// A sound opens from the button of its row; a card opens when it is clicked.
			if (section.path === "/sound-assets") {
				await card
					.first()
					.getByRole("button", { name: new RegExp(section.name) })
					.click();
			} else {
				await card.first().click();
			}
			const detail = page.getByTestId("asset-detail");
			await expect(detail.getByTestId("asset-library-only")).toBeVisible();
		});
	}

	test("a file dragged from the computer onto the dropzone asks the question and goes into the library", async ({
		page,
		request,
	}) => {
		const name = `photo-${PICTURE + 2}.png`;
		const bytes = readFileSync(testPhoto(PICTURE + 2)).toString("base64");
		await page.goto("/visual-assets");
		const zone = page.getByTestId("asset-dropzone");
		// A real drop: the DataTransfer holds a File, as when a person drags it from the file manager.
		const transfer = await page.evaluateHandle(
			({ data, fileName }) => {
				const raw = Uint8Array.from(atob(data), (c) => c.charCodeAt(0));
				const dt = new DataTransfer();
				dt.items.add(new File([raw], fileName, { type: "image/png" }));
				return dt;
			},
			{ data: bytes, fileName: name },
		);
		await zone.dispatchEvent("dragover", { dataTransfer: transfer });
		await expect(zone).toHaveAttribute("data-over", "true");
		await zone.dispatchEvent("drop", { dataTransfer: transfer });

		const modal = page.getByTestId("library-copy-modal");
		await expect(modal.getByTestId("library-copy-prompt")).toHaveText(
			PROMPT_EN,
		);
		await expect(modal).toContainText(name);
		await modal.getByTestId("library-copy-keep").click();
		await expect(page.getByTestId("asset-import-done")).toBeVisible();

		const call = await caller(request);
		await expect(async () => {
			const visual = (await call(
				"GET",
				"/assets?section=visual&limit=500",
			)) as {
				assets: { name: string; projects: number }[];
			};
			expect(visual.assets.find((a) => a.name === name)?.projects).toBe(0);
		}).toPass({ timeout: 60_000 });
	});

	test("a cancelled import keeps nothing", async ({ page, request }) => {
		const call = await caller(request);
		const before = (await call("GET", "/assets?limit=500")) as {
			total: number;
		};
		await page.goto("/visual-assets");
		await page
			.getByTestId("asset-file-input")
			.setInputFiles(testPhoto(PICTURE + 1));
		await page.getByTestId("library-copy-modal").waitFor();
		await page
			.getByTestId("library-copy-modal")
			.getByRole("button", { name: "Cancel" })
			.click();
		await expect(page.getByTestId("library-copy-modal")).toHaveCount(0);
		const after = (await call("GET", "/assets?limit=500")) as { total: number };
		expect(after.total).toBe(before.total);
	});

	test("the question is asked in Portuguese", async ({ page }) => {
		await page.addInitScript(() => localStorage.setItem("vv.lang", "pt-BR"));
		await page.goto("/video-assets");
		await page
			.getByTestId("asset-file-input")
			.setInputFiles(testClip(variant(1)));
		await expect(page.getByTestId("library-copy-prompt")).toHaveText(PROMPT_PT);
	});

	test("the server path is collapsed, and a path imports through the same question", async ({
		page,
	}) => {
		await page.goto("/sound-assets");
		const disclosure = page.getByTestId("server-path");
		await expect(disclosure.locator("textarea")).toBeHidden();
		await disclosure.getByText("Use server path").click();
		await disclosure
			.getByLabel("Path on the machine running Stuarty")
			.fill(audioClip(OTHER_SOUND));
		await disclosure.getByRole("button", { name: "Import from path" }).click();
		await expect(page.getByTestId("library-copy-prompt")).toHaveText(PROMPT_EN);
		await page.getByTestId("library-copy-keep").click();
		await expect(page.getByTestId("asset-import-done")).toBeVisible();
	});

	test("a file in the library is linked to a project in one click and its detail names where it is used", async ({
		page,
		request,
	}) => {
		const call = await caller(request);
		const stamp = Date.now();
		const project = (
			(await call("POST", "/projects", { name: `Launch Video ${stamp}` })) as {
				project_id: string;
			}
		).project_id;

		const imported = (await call("POST", "/assets/import", {
			paths: [testClip(variant(2))],
			wait_ms: 20_000,
		})) as { assets: { hash: string; name: string }[] };
		const hash = imported.assets[0]?.hash;
		expect(hash).toMatch(/^sha256:[0-9a-f]{64}$/);

		await page.goto("/video-assets");
		await page.locator(`[data-asset-hash="${hash}"]`).click();
		const detail = page.getByTestId("asset-detail");
		await expect(detail.getByTestId("asset-library-only")).toBeVisible();

		await detail.getByRole("radio", { name: `Launch Video ${stamp}` }).check();
		await detail.getByRole("button", { name: "Use", exact: true }).click();
		await expect(detail.getByRole("status")).toContainText("No copy was made");

		const uses = detail.getByTestId("asset-uses");
		await expect(uses).toContainText(`Launch Video ${stamp}`);
		await expect(detail.getByTestId("asset-allocations")).toContainText(
			"Timeline",
		);
		await expect(detail.getByTestId("asset-library-only")).toHaveCount(0);
		const shown = (await call("GET", `/assets/${hash}`)) as {
			allocations: { project_id: string; target_kind: string }[];
			library_only: boolean;
		};
		expect(shown.library_only).toBe(false);
		expect(shown.allocations[0]).toMatchObject({
			project_id: project,
			target_kind: "timeline",
		});

		// Taking it out of the project leaves it in the library.
		await detail
			.getByRole("button", { name: `Take out of Launch Video ${stamp}` })
			.click();
		await expect(detail.getByTestId("asset-library-only")).toBeVisible();
		await expect(page.locator(`[data-asset-hash="${hash}"]`)).toBeVisible();
	});
});

test.describe("imports inside an editor", () => {
	test("Keep copy puts the file in the library, Use only here keeps it with the project", async ({
		page,
		request,
	}) => {
		const call = await caller(request);
		const stamp = Date.now();
		const project = (
			(await call("POST", "/projects", { name: `Editor import ${stamp}` })) as {
				project_id: string;
			}
		).project_id;

		await page.goto(`/editor/${project}`);
		await page.locator("[data-import-open]").click();

		const library = page.locator("#library-import");
		await library
			.getByTestId("asset-file-input")
			.setInputFiles(testClip(variant(3)));
		const modal = page.getByTestId("library-copy-modal");
		await expect(modal.getByTestId("library-copy-prompt")).toHaveText(
			PROMPT_EN,
		);
		await modal.getByTestId("library-copy-keep").click();
		await expect(modal).toHaveCount(0);
		await expect(
			page.getByRole("button", { name: "Add to timeline" }).first(),
		).toBeEnabled({ timeout: 60_000 });

		await library
			.getByTestId("asset-file-input")
			.setInputFiles(testClip(variant(4)));
		await page.getByTestId("library-copy-only-here").click();
		await expect(page.getByTestId("library-copy-modal")).toHaveCount(0);

		// Both files are in the project; only the first is kept in the library.
		const media = (await call("GET", `/projects/${project}/media`)) as {
			assets: { name: string }[];
		};
		await expect(async () => {
			const again = (await call("GET", `/projects/${project}/media`)) as {
				assets: { name: string }[];
			};
			expect(again.assets.length).toBe(2);
		}).toPass({ timeout: 30_000 });
		expect(media.assets.length).toBeGreaterThan(0);

		// Both files are ready (in the document of the project) before they are taken out of it.
		await expect(async () => {
			const again = (await call("GET", `/projects/${project}/media`)) as {
				assets: { state: string }[];
			};
			expect(again.assets.map((a) => a.state)).toEqual(["ready", "ready"]);
		}).toPass({ timeout: 60_000 });

		const listed = async (): Promise<{ hash: string; name: string }[]> =>
			(
				(await call("GET", "/assets?section=video&limit=500")) as {
					assets: { hash: string; name: string }[];
				}
			).assets;
		const withName = async (
			part: string,
		): Promise<{ hash: string; name: string } | undefined> =>
			(await listed()).find((a) => a.name.includes(part));
		const keptFile = await withName(`gradient10-${variant(3)}`);
		const hereFile = await withName(`gradient10-${variant(4)}`);
		expect(keptFile).toBeDefined();
		expect(hereFile).toBeDefined();

		// Letting the project go of each file shows the difference: the copy that was kept stays in the library, the
		// one used only here goes with its project.
		for (const file of [keptFile, hereFile]) {
			await call("POST", `/assets/${file?.hash}/unlink`, {
				project_id: project,
			});
		}
		expect(await withName(`gradient10-${variant(3)}`)).toBeDefined();
		expect(await withName(`gradient10-${variant(4)}`)).toBeUndefined();
	});
});
