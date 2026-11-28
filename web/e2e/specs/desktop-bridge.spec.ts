import type { Page } from "@playwright/test";
import { expect, seedProject, test, testClip } from "./helpers";

// P3-DSK-003 (SDD-012 sections 13.1 item 2 and 21.1): the desktop shell defines
// window.vukemDesktop; the library then offers "Choose files" and accepts drops,
// and sends the paths to the import route once the person has answered the library
// copy question (epic 106). In a browser the object is absent and the files go as bytes.

function recordImports(page: Page): string[][] {
	const imports: string[][] = [];
	page.on("request", (r) => {
		if (r.method() === "POST" && r.url().endsWith("/assets/import")) {
			const body = r.postDataJSON() as { paths: string[] };
			imports.push(body.paths);
		}
	});
	return imports;
}

// Ctrl+I goes to the chooser of the window; it does nothing while the editor loads, so it is pressed until the
// library copy question appears.
async function pressImportShortcut(page: Page): Promise<void> {
	await expect(async () => {
		await page.keyboard.press("Control+i");
		await expect(page.getByTestId("library-copy-modal")).toBeVisible({
			timeout: 500,
		});
	}).toPass({ timeout: 15_000 });
}

// The library copy question of the import: the paths are used only in this project.
async function useOnlyHere(page: Page): Promise<void> {
	await page.getByTestId("library-copy-only-here").click();
}

async function fakeBridge(page: Page, picked: string[]): Promise<void> {
	await page.addInitScript((paths) => {
		const w = window as unknown as Record<string, unknown>;
		let drop: ((p: string[]) => void) | null = null;
		w.vukemDesktop = {
			pickFiles: () => Promise.resolve(paths),
			onDropPaths: (cb: (p: string[]) => void) => {
				drop = cb;
				return () => {
					drop = null;
				};
			},
		};
		w.__dropPaths = (p: string[]) => drop?.(p);
		const revealed: string[] = [];
		w.__revealed = revealed;
		(w.vukemDesktop as Record<string, unknown>).showInFolder = (p: string) => {
			revealed.push(p);
			return Promise.resolve([]);
		};
	}, picked);
}

test.describe("desktop-bridge", () => {
	test("Choose files sends one importMedia request per picked path", async ({
		page,
		request,
	}) => {
		const seeded = await seedProject(request, { tracks: 1, perTrack: 0 });
		const picked = [testClip(1), testClip(2)];
		await fakeBridge(page, picked);
		await page.goto(`/editor/${seeded.id}`);
		const imports = recordImports(page);
		await page.locator("[data-import-open]").click();

		await page.getByRole("button", { name: "Choose files" }).click();
		await useOnlyHere(page);
		await expect.poll(() => imports.length).toBe(2);
		expect(imports).toEqual([[picked[0]], [picked[1]]]);
	});

	// VV-217: the import shortcut reaches the chooser of the window, as it
	// reaches the path field in a browser, also when the library is hidden.
	test("Ctrl+I opens the file chooser of the window, with the library shown or hidden", async ({
		page,
		request,
	}) => {
		const seeded = await seedProject(request, { tracks: 1, perTrack: 0 });
		const picked = [testClip(1)];
		await fakeBridge(page, picked);
		await page.goto(`/editor/${seeded.id}`);
		await expect(page.locator("[data-import-open]")).toBeVisible();
		const imports = recordImports(page);

		await pressImportShortcut(page);
		await useOnlyHere(page);
		await expect.poll(() => imports.length).toBe(1);
		expect(imports[0]).toEqual(picked);

		// Hide the library region, then press the shortcut again.
		await page.keyboard.press("Alt+1");
		await expect(
			page.getByRole("button", { name: "Choose files" }),
		).toHaveCount(0);
		await pressImportShortcut(page);
		await useOnlyHere(page);
		await expect.poll(() => imports.length).toBe(2);
	});

	test("dropped paths go to importMedia and the browser message stays hidden", async ({
		page,
		request,
	}) => {
		const seeded = await seedProject(request, { tracks: 1, perTrack: 0 });
		await fakeBridge(page, []);
		await page.goto(`/editor/${seeded.id}`);
		await page.locator("[data-import-open]").click();
		await expect(
			page.getByRole("button", { name: "Choose files" }),
		).toBeVisible();
		const imports = recordImports(page);

		const dropped = [testClip(3)];
		// The shell drops a path as soon as it likes: until the editor is ready for edits the drop is ignored, as it
		// always was, so the drop is repeated until the question appears.
		await expect(async () => {
			await page.evaluate((paths) => {
				(window as unknown as { __dropPaths(p: string[]): void }).__dropPaths(
					paths,
				);
			}, dropped);
			await expect(page.getByTestId("library-copy-modal")).toBeVisible({
				timeout: 500,
			});
		}).toPass({ timeout: 15_000 });
		await useOnlyHere(page);
		await expect.poll(() => imports.length).toBe(1);
		expect(imports[0]).toEqual(dropped);

		await page.getByRole("region", { name: "Media" }).dispatchEvent("drop");
		await expect(page.getByText("Nothing to import was dropped")).toHaveCount(
			0,
		);
	});

	test("without the object the files go as bytes, and the path is under Use server path", async ({
		page,
		request,
	}) => {
		const seeded = await seedProject(request, { tracks: 1, perTrack: 0 });
		await page.goto(`/editor/${seeded.id}`);
		await page.locator("[data-import-open]").click();
		// The button opens the file dialog of the browser: the bytes are sent, never a path.
		await expect(
			page.getByRole("button", { name: "Choose files" }),
		).toBeVisible();

		// VV-062: the page explains when a path is the right way, under "Use server path".
		await page.getByText("Use server path").click();
		await expect(
			page.getByText("The server reads a path from its own disk"),
		).toBeVisible();

		await page.getByRole("region", { name: "Media" }).dispatchEvent("drop");
		await expect(page.getByText("Nothing to import was dropped")).toBeVisible();
	});
});

test.describe("desktop-bridge show in folder", () => {
	// VV-027: a finished export offers "Show in folder" in the window, with the
	// path the server wrote; a browser has no such button.
	test("a finished export is shown in its folder through the bridge", async ({
		page,
		request,
	}) => {
		test.setTimeout(120_000);
		const seeded = await seedProject(request, { tracks: 1, perTrack: 1 });
		await fakeBridge(page, []);
		await page.goto(`/editor/${seeded.id}`);
		await expect(page.locator("[data-item-id]")).toHaveCount(1);
		await page.getByRole("button", { name: "Export" }).click();
		await page.getByRole("button", { name: "Start export" }).click();
		const dialog = page.getByRole("dialog");
		await expect(dialog.getByText("Export finished")).toBeVisible({
			timeout: 90_000,
		});
		await dialog.getByRole("button", { name: "Show in folder" }).click();
		const revealed = await page.evaluate(
			() => (window as unknown as { __revealed: string[] }).__revealed,
		);
		expect(revealed).toHaveLength(1);
		expect(revealed[0]).toMatch(/\.mp4$/);
	});
});

test.describe("desktop-bridge first-run tour", () => {
	test.use({ tipsSeen: false });

	// VV-054: the library step does not say "paste a path" only, as the window
	// also has the button and the drop.
	test("the library step names Choose files in the window", async ({
		page,
		request,
	}) => {
		const seeded = await seedProject(request, { tracks: 1, perTrack: 0 });
		await fakeBridge(page, []);
		await page.goto(`/editor/${seeded.id}`);
		await expect(page.locator("[data-tour-card]")).toContainText(
			"Choose files, drop them here",
		);
	});

	test("the library step says to drop files in a browser", async ({
		page,
		request,
	}) => {
		const seeded = await seedProject(request, { tracks: 1, perTrack: 0 });
		await page.goto(`/editor/${seeded.id}`);
		await expect(page.locator("[data-tour-card]")).toContainText(
			"Drop files on this panel or choose them",
		);
	});
});

// TASK-0295 (SDD-012 section 21.3 item 4): the native menu bar sends an action id
// through onMenuAction, and the page runs the same action as its own control.
test.describe("desktop-bridge native menu", () => {
	async function menuBridge(page: Page): Promise<void> {
		await page.addInitScript(() => {
			const w = window as unknown as Record<string, unknown>;
			const callbacks: ((action: string) => void)[] = [];
			w.vukemDesktop = {
				onMenuAction: (cb: (action: string) => void) => {
					callbacks.push(cb);
					return () => {
						callbacks.splice(callbacks.indexOf(cb), 1);
					};
				},
			};
			w.__menu = (action: string) => {
				for (const cb of callbacks) cb(action);
			};
		});
	}

	test("a menu action runs the page action, and an unknown id does nothing", async ({
		page,
		request,
	}) => {
		const seeded = await seedProject(request, {
			tracks: 1,
			perTrack: 1,
			clipDuration: "4s",
		});
		await menuBridge(page);
		const batches: string[][] = [];
		page.on("request", (r) => {
			if (r.method() === "POST" && r.url().endsWith("/edit")) {
				const body = r.postDataJSON() as { operations: { op: string }[] };
				batches.push(body.operations.map((o) => o.op));
			}
		});
		await page.goto(`/editor/${seeded.id}?debug=1`);
		await expect(page.locator("[data-item-id]")).toHaveCount(1);
		const call = (action: string): Promise<void> =>
			page.evaluate(
				(a) => (window as unknown as { __menu(a: string): void }).__menu(a),
				action,
			);

		await call("surface.select_all");
		await expect(
			page.locator("[data-item-id][aria-selected='true']"),
		).toHaveCount(1);
		await call("not.an.action");
		await call("addTrack.audio");
		await expect.poll(() => batches).toEqual([["track.add"]]);
		await call("surface.cheat_sheet");
		await expect(
			page.getByRole("dialog", { name: "Keyboard shortcuts" }),
		).toBeVisible();
	});
});
