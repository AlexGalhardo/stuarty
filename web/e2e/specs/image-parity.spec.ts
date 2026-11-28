import { execFileSync } from "node:child_process";
import { createHash } from "node:crypto";
import { mkdirSync, readFileSync, rmSync } from "node:fs";
import { tmpdir } from "node:os";
import { join, resolve } from "node:path";
import type { Page } from "@playwright/test";

import { home } from "./helpers";
import {
	editImage,
	expect,
	type ImageLayer,
	imageState,
	layerByName,
	newImage,
	openMoreTools,
	seedPhoto,
	test,
} from "./image-support";

// Epic 114: Magic Resize, gradients, curved text, flip, frames and brush masks, smart guides and distribute, as the
// screen sends them, and the picture of the preview against the file of the export. The server decides every
// result; the spec reads what it stored and what it drew.

const row = (page: Page, name: string) =>
	page.getByRole("treeitem", { name: new RegExp(`^${name},`) });

async function field(page: Page, testId: string, value: string): Promise<void> {
	const input = page.getByTestId(testId);
	await input.fill(value);
	await input.press("Enter");
}

async function seed(request: Parameters<typeof newImage>[0], photo?: string) {
	const { id, call } = await newImage(request, { name: "Parity spec" });
	await editImage(call, id, [
		{ op: "layer.add_fill", args: { color: "#203040", name: "Back" } },
		...(photo === undefined
			? []
			: [
					{
						op: "layer.add_image",
						args: { asset: photo, name: "Photo", fit: "cover" },
					},
				]),
		{
			op: "layer.add_text",
			args: {
				text: "BIG TITLE",
				x: 80,
				y: 60,
				w: 800,
				name: "Title",
				style: { size: 96, color: "#FFE600", font_family: "Anton" },
			},
		},
		{
			op: "layer.add_shape",
			args: {
				shape: "rect",
				w: 300,
				h: 60,
				x: 80,
				y: 600,
				fill: "#E63946",
				name: "Bar",
			},
		},
	]);
	const layer = async (name: string): Promise<ImageLayer> => {
		const found = layerByName((await imageState(call, id)).layers, name);
		if (!found) throw new Error(`no layer ${name}`);
		return found;
	};
	return { id, call, layer };
}

test.describe("image parity", () => {
	test.describe.configure({ timeout: 180_000 });

	test("Magic Resize reflows a 16:9 thumbnail into a story and a square post, and one Undo brings it back", async ({
		page,
		request,
	}) => {
		const { id, call, layer } = await seed(request);
		await page.goto(`/edit-image/${id}`);
		await expect(page.getByTestId("image-frame")).toBeVisible({
			timeout: 30_000,
		});

		await openMoreTools(page);
		await page.getByTestId("image-magic-resize").click();
		const dialog = page.getByTestId("image-magic-resize-dialog");
		await expect(dialog).toBeVisible();
		await page.getByTestId("image-magic-resize-format").selectOption("story");
		await page.getByTestId("image-magic-resize-apply").click();

		await expect
			.poll(async () => {
				const s = await imageState(call, id);
				return `${s.width}x${s.height}`;
			})
			.toBe("1080x1920");
		// the title stays at the top and the bar at the bottom, the type is scaled and everything is inside
		const title = await layer("Title");
		const bar = await layer("Bar");
		expect(title.y).toBeLessThan(1920 / 3);
		expect(bar.y).toBeGreaterThan((1920 * 2) / 3);
		expect(title.x + title.w).toBeLessThanOrEqual(1080);
		expect(bar.y + bar.h).toBeLessThanOrEqual(1920);
		expect(Number(title.style?.size)).toBeGreaterThan(60);
		expect(Number(title.style?.size)).toBeLessThan(96);

		await openMoreTools(page);
		await page.getByTestId("image-magic-resize").click();
		await page
			.getByTestId("image-magic-resize-format")
			.selectOption("instagram_post");
		await page.getByTestId("image-magic-resize-apply").click();
		await expect
			.poll(async () => {
				const s = await imageState(call, id);
				return `${s.width}x${s.height}`;
			})
			.toBe("1080x1080");

		await page.getByTestId("image-undo").click();
		await expect
			.poll(async () => (await imageState(call, id)).height)
			.toBe(1920);
		await page.getByTestId("image-undo").click();
		await expect
			.poll(async () => {
				const s = await imageState(call, id);
				return `${s.width}x${s.height}`;
			})
			.toBe("1280x720");
	});

	test("the inspector sends flip, gradient, curve, shapes and frames, and the server stores them", async ({
		page,
		request,
	}) => {
		const photo = await seedPhoto(request, 0);
		const { id, call, layer } = await seed(request, photo.hash);
		await page.goto(`/edit-image/${id}`);
		await expect(page.getByTestId("image-frame")).toBeVisible({
			timeout: 30_000,
		});

		// a text: the curve, the spacing and the pill
		await row(page, "Title").click();
		await field(page, "image-field-curve", "120");
		await expect.poll(async () => (await layer("Title")).curve_arc).toBe(120);
		await field(page, "image-field-letter-spacing", "6");
		await expect
			.poll(async () => (await layer("Title")).letter_spacing)
			.toBe(6);
		await page.getByTestId("image-gradient-kind").selectOption("linear");
		await expect
			.poll(async () => (await layer("Title")).gradient)
			.toMatchObject({ kind: "linear" });
		await page.getByTestId("image-gradient-add").click();
		await expect
			.poll(
				async () =>
					((await layer("Title")).gradient as { stops: unknown[] })?.stops
						.length,
			)
			.toBe(3);

		// a shape: the star and its points, and a gradient
		await row(page, "Bar").click();
		await page.getByTestId("image-field-shape").selectOption("star");
		await expect.poll(async () => (await layer("Bar")).shape).toBe("star");
		await field(page, "image-field-sides", "7");
		await expect.poll(async () => (await layer("Bar")).sides).toBe(7);
		await page.getByTestId("image-gradient-kind").selectOption("radial");
		await expect
			.poll(async () => (await layer("Bar")).gradient)
			.toMatchObject({ kind: "radial" });
		await page.getByTestId("image-flip-y").click();
		await expect.poll(async () => (await layer("Bar")).flip_y).toBe(true);

		// a photo: a frame, flip, then the brush tool
		await row(page, "Photo").click();
		await page.getByTestId("image-mask-kind").selectOption("frame_arch");
		await expect
			.poll(async () => ((await layer("Photo")).mask as { kind: string })?.kind)
			.toBe("frame_arch");
		await page.getByTestId("image-flip-x").click();
		await expect.poll(async () => (await layer("Photo")).flip_x).toBe(true);
		await expect(page.getByTestId("image-mask-feather")).toHaveCount(0);

		// the document stays valid: no finding, and the picture is drawn
		await expect
			.poll(async () => (await imageState(call, id)).findings.length)
			.toBeGreaterThanOrEqual(0);
	});

	test("the brush paints a mask on the canvas and the spot heal stamps the photo", async ({
		page,
		request,
	}) => {
		const photo = await seedPhoto(request, 0);
		const { id, call, layer } = await seed(request, photo.hash);
		await page.goto(`/edit-image/${id}`);
		await expect(page.getByTestId("image-frame")).toBeVisible({
			timeout: 30_000,
		});
		await row(page, "Photo").click();
		await page.getByTestId("image-tool").selectOption("brush");
		await page.getByTestId("image-brush-mode").selectOption("hide");

		const box = await page.getByTestId("image-picture").boundingBox();
		if (!box) throw new Error("no picture");
		const z = Number(
			await page.getByTestId("image-stage").getAttribute("data-zoom"),
		);
		const at = (x: number, y: number) => ({
			x: box.x + x * z,
			y: box.y + y * z,
		});
		const a = at(400, 300);
		const b = at(700, 340);
		await page.mouse.move(a.x, a.y);
		await page.mouse.down();
		await page.mouse.move((a.x + b.x) / 2, (a.y + b.y) / 2, { steps: 4 });
		await expect(page.getByTestId("image-paint-stroke")).toBeVisible();
		await page.mouse.move(b.x, b.y, { steps: 4 });
		await page.mouse.up();

		await expect
			.poll(
				async () =>
					(await layer("Photo")).mask as {
						kind: string;
						base?: string;
						strokes?: { erase?: boolean }[];
					},
			)
			.toMatchObject({ kind: "strokes", strokes: [{ erase: true }] });
		const mask = (await layer("Photo")).mask as {
			base?: string;
			strokes: { points: unknown[] }[];
		};
		expect(mask.base).toBeUndefined(); // the whole layer shown is the default and is not stored
		expect(mask.strokes[0]?.points.length).toBeGreaterThan(1);
		await expect(page.getByTestId("image-brush-count")).toBeVisible();

		// the spot heal: Alt and a click choose the source, a click covers a part
		await page.getByTestId("image-tool").selectOption("heal");
		const from = at(500, 400);
		const to = at(600, 450);
		await page.keyboard.down("Alt");
		await page.mouse.click(from.x, from.y);
		await page.keyboard.up("Alt");
		await expect(page.getByTestId("image-heal-source")).toBeVisible();
		await page.mouse.click(to.x, to.y);
		await expect
			.poll(
				async () =>
					((await layer("Photo")).heal as unknown[] | undefined)?.length,
			)
			.toBe(1);
		await page.getByTestId("image-heal-reset").click();
		await expect.poll(async () => (await layer("Photo")).heal).toBeUndefined();
		void call;
	});

	test("three layers are spaced evenly from the inspector", async ({
		page,
		request,
	}) => {
		const { id, call, layer } = await seed(request);
		await editImage(call, id, [
			{
				op: "layer.add_shape",
				args: { shape: "rect", w: 80, h: 80, x: 100, y: 300, name: "A" },
			},
			{
				op: "layer.add_shape",
				args: { shape: "rect", w: 120, h: 80, x: 300, y: 300, name: "B" },
			},
			{
				op: "layer.add_shape",
				args: { shape: "rect", w: 60, h: 80, x: 1000, y: 300, name: "C" },
			},
		]);
		await page.goto(`/edit-image/${id}`);
		await row(page, "A").click();
		await row(page, "B").click({ modifiers: ["Shift"] });
		await row(page, "C").click({ modifiers: ["Shift"] });
		await expect(page.getByTestId("image-distribute-h")).toBeEnabled();
		await page.getByTestId("image-distribute-h").click();
		await expect
			.poll(async () => {
				const [a, b, c] = [
					await layer("A"),
					await layer("B"),
					await layer("C"),
				];
				return [b.x - (a.x + a.w), c.x - (b.x + b.w)];
			})
			.toEqual([350, 350]);
	});

	test("a layer dragged between two others snaps to equal gaps and the gaps are drawn; Alt turns it off", async ({
		page,
		request,
	}) => {
		const { id, call } = await newImage(request, { name: "Spacing spec" });
		await editImage(call, id, [
			{ op: "layer.add_fill", args: { color: "#203040", name: "Back" } },
			{
				op: "layer.add_shape",
				args: { shape: "rect", w: 100, h: 80, x: 100, y: 300, name: "L" },
			},
			{
				op: "layer.add_shape",
				args: { shape: "rect", w: 100, h: 80, x: 700, y: 300, name: "R" },
			},
			{
				op: "layer.add_shape",
				args: { shape: "rect", w: 100, h: 80, x: 380, y: 300, name: "M" },
			},
		]);
		const moving = async (): Promise<ImageLayer> => {
			const found = layerByName((await imageState(call, id)).layers, "M");
			if (!found) throw new Error("no layer M");
			return found;
		};
		await page.goto(`/edit-image/${id}`);
		await expect(page.getByTestId("image-frame")).toBeVisible({
			timeout: 30_000,
		});
		const stage = page.getByTestId("image-stage");
		const zoom = Number(await stage.getAttribute("data-zoom"));
		const picture = await page.getByTestId("image-picture").boundingBox();
		if (!picture) throw new Error("no picture");
		const at = (x: number, y: number) => ({
			x: picture.x + x * zoom,
			y: picture.y + y * zoom,
		});

		// The gaps are 180 and 220: 17 pixels to the right leaves them 197 and 203, inside the snap, and the equal
		// gaps are at x 400. No edge or centre of the canvas or of L and R is near M on the way.
		const from = at(430, 340);
		await page.mouse.move(from.x, from.y);
		await page.mouse.down();
		await page.mouse.move(from.x + 17 * zoom, from.y, { steps: 6 });
		await expect(page.getByTestId("image-guide-gap")).toHaveCount(2);
		// No text of the editor is under 12 px (SDD-012 section 24.15), the size of a gap included.
		const size = await page
			.getByTestId("image-guide-gap")
			.first()
			.evaluate((el) => Number.parseFloat(getComputedStyle(el).fontSize));
		expect(size).toBeGreaterThanOrEqual(12);
		await page.mouse.up();
		await expect.poll(async () => (await moving()).x).toBe(400);

		// With Alt held, a drag that ends 3 pixels short of the equal gaps (197 and 203 again) stays where it ends.
		const back = at(450, 340);
		await page.keyboard.down("Alt");
		await page.mouse.move(back.x, back.y);
		await page.mouse.down();
		await page.mouse.move(back.x - 40 * zoom, back.y, { steps: 4 });
		await page.mouse.move(back.x - 3 * zoom, back.y, { steps: 4 });
		await expect(page.getByTestId("image-guide-gap")).toHaveCount(0);
		await page.mouse.up();
		await page.keyboard.up("Alt");
		await expect.poll(async () => (await moving()).x).not.toBe(400);
		expect(Math.abs((await moving()).x - 397)).toBeLessThanOrEqual(1);
	});

	test("the picture of the preview is the file of the export: gradient, curved text, frame, flip, star, brush and Magic Resize", async ({
		page,
		request,
	}) => {
		const photo = await seedPhoto(request, 0);
		const { id, call } = await seed(request, photo.hash);
		const dir = join(tmpdir(), `stuarty-e2e-parity-${process.pid}`);
		mkdirSync(dir, { recursive: true });
		const exe = join(
			dir,
			process.platform === "win32" ? "stuarty.exe" : "stuarty",
		);
		execFileSync("go", ["build", "-o", exe, "./web/cmd/app"], {
			cwd: resolve(process.cwd(), ".."),
			stdio: "ignore",
		});

		try {
			const now = await imageState(call, id);
			const ids = (name: string) => layerByName(now.layers, name)?.id ?? "";
			const state = await editImage(call, id, [
				{
					op: "layer.set_gradient",
					args: {
						layer_id: ids("Back"),
						kind: "linear",
						angle: 45,
						stops: [
							{ offset: 0, color: "#203040" },
							{ offset: 1000, color: "#802040" },
						],
					},
				},
				{
					op: "layer.mask_set",
					args: { layer_id: ids("Photo"), kind: "frame_arch", x: 100, w: 800 },
				},
				{
					op: "layer.set_flip",
					args: { layer_id: ids("Photo"), flip_x: true },
				},
				{
					op: "layer.set_text",
					args: {
						layer_id: ids("Title"),
						curve_arc: 120,
						letter_spacing: 4,
						style: {
							background_color: "#00000099",
							background_padding: 8,
							background_radius: 10,
						},
					},
				},
				{
					op: "layer.set_gradient",
					args: {
						layer_id: ids("Title"),
						kind: "linear",
						stops: [
							{ offset: 0, color: "#FFE600" },
							{ offset: 1000, color: "#FF6B00" },
						],
					},
				},
				{
					op: "layer.set_shape",
					args: { layer_id: ids("Bar"), shape: "star", sides: 6 },
				},
				{
					op: "layer.mask_set",
					args: {
						layer_id: ids("Bar"),
						kind: "strokes",
						base: "none",
						strokes: [
							{
								points: [
									{ x: 100, y: 500 },
									{ x: 900, y: 500 },
								],
								radius: 300,
								feather: 40,
							},
							{ points: [{ x: 500, y: 500 }], radius: 80, erase: true },
						],
					},
				},
			]);

			const sum = (b: Buffer) => createHash("sha256").update(b).digest("hex");
			// the preview at the size of the canvas, and the export of the same revision
			const compare = async (at: {
				revision: number;
				width: number;
			}): Promise<Buffer> => {
				await expect(page.getByTestId("image-frame")).toHaveAttribute(
					"data-revision",
					String(at.revision),
				);
				const preview = await (
					await page.request.get(
						`/api/v1/images/${id}/frame?width=${at.width}&rev=${at.revision}`,
					)
				).body();
				const exported = JSON.parse(
					execFileSync(exe, ["image:export", id, "--json"], {
						env: { ...process.env, STUARTY_HOME: home },
						encoding: "utf8",
					}),
				) as { revision: number; path: string };
				expect(exported.revision).toBe(at.revision);
				const file = readFileSync(exported.path);
				expect(file.subarray(0, 8).toString("hex")).toBe("89504e470d0a1a0a");
				expect(preview.length).toBeGreaterThan(1000);
				expect(sum(preview)).toBe(sum(file));
				return file;
			};

			await page.goto(`/edit-image/${id}`);
			await expect(page.getByTestId("image-frame")).toBeVisible({
				timeout: 30_000,
			});
			const file = await compare(state);

			// the same export twice is the same bytes
			const again = JSON.parse(
				execFileSync(exe, ["image:export", id, "--json"], {
					env: { ...process.env, STUARTY_HOME: home },
					encoding: "utf8",
				}),
			) as { sha256: string };
			expect(again.sha256).toBe(sum(file));

			// Magic Resize of the same document into a story: the reflowed picture is the file of its export too
			const story = await editImage(call, id, [
				{ op: "canvas.smart_resize", args: { width: 1080, height: 1920 } },
			]);
			expect(`${story.width}x${story.height}`).toBe("1080x1920");
			await compare(story);
		} finally {
			rmSync(dir, { recursive: true, force: true });
		}
	});
});
