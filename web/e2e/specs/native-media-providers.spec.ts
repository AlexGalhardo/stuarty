import { randomBytes } from "node:crypto";
import { readFile } from "node:fs/promises";
import { createServer, type Server } from "node:http";
import type { AddressInfo } from "node:net";
import type { Page } from "@playwright/test";
import { ensureAccount, signInWithPassword } from "../support/account";
import {
	caller,
	expect,
	home,
	makeProject,
	test,
	testClip,
	validName,
} from "./helpers";

// Epic 109 (SDD-016 section 2.5): a creator filters the provider cards by what they make, connects Higgsfield with
// a key pair, prices a video model, asks for a clip, sees the estimate, approves, and finds the clip in the library
// with its origin. The provider is a server of this spec on loopback that answers what the documentation of
// Higgsfield describes and records what it receives; no real provider is called, no key is used and nothing is paid.
test.describe.configure({ mode: "serial", timeout: 240_000 });

const KEY_ID = "e2e-keyid";
const KEY_SECRET = "e2e-CANARY-5b2f19";
const VIDEO_MODEL = "kling-video/v3.0/pro/text-to-video";

interface FakeHiggsfield {
	url: string;
	apiAuth: string[];
	mediaAuth: string[];
	submissions: Record<string, unknown>[];
	idempotencyKeys: string[];
	close(): Promise<void>;
}

async function fakeHiggsfield(clip: Buffer): Promise<FakeHiggsfield> {
	const fake: FakeHiggsfield = {
		url: "",
		apiAuth: [],
		mediaAuth: [],
		submissions: [],
		idempotencyKeys: [],
		close: () => Promise.resolve(),
	};
	const id = `e2e-${randomBytes(6).toString("hex")}`;
	let polls = 0;
	const server: Server = createServer((request, response) => {
		const chunks: Buffer[] = [];
		request.on("data", (c: Buffer) => chunks.push(c));
		request.on("end", () => {
			if (request.url === "/out/clip.mp4") {
				fake.mediaAuth.push(String(request.headers.authorization));
				response.setHeader("content-type", "video/mp4");
				response.end(clip);
				return;
			}
			fake.apiAuth.push(String(request.headers.authorization));
			response.setHeader("content-type", "application/json");
			if (request.method === "POST" && request.url === `/${VIDEO_MODEL}`) {
				fake.submissions.push(
					JSON.parse(Buffer.concat(chunks).toString("utf8")) as Record<
						string,
						unknown
					>,
				);
				fake.idempotencyKeys.push(String(request.headers["idempotency-key"]));
				response.end(
					JSON.stringify({
						status: "queued",
						request_id: id,
						status_url: `${fake.url}/requests/${id}/status`,
						cancel_url: `${fake.url}/requests/${id}/cancel`,
					}),
				);
				return;
			}
			if (
				request.method === "GET" &&
				request.url === `/requests/${id}/status`
			) {
				polls += 1;
				response.end(
					JSON.stringify(
						polls < 2
							? { status: "in_progress", request_id: id }
							: {
									status: "completed",
									request_id: id,
									video: { url: `${fake.url}/out/clip.mp4` },
								},
					),
				);
				return;
			}
			response.statusCode = 404;
			response.end("{}");
		});
	});
	await new Promise<void>((resolve) =>
		server.listen(0, "127.0.0.1", () => resolve()),
	);
	const { port } = server.address() as AddressInfo;
	fake.url = `http://127.0.0.1:${port}`;
	fake.close = () => new Promise((resolve) => server.close(() => resolve()));
	return fake;
}

async function signInAsPerson(page: Page): Promise<void> {
	await ensureAccount(page.request, home);
	await signInWithPassword(page);
	await page.goto("/");
}

async function approve(page: Page, approvalId: string): Promise<void> {
	const other = await page.context().newPage();
	try {
		await other.goto("/approvals");
		const row = other.locator(`[data-approval-id="${approvalId}"]`);
		await row.getByRole("button", { name: "Approve" }).click();
		await expect(row).toHaveCount(0);
	} finally {
		await other.close();
	}
}

test.describe("Native media providers", () => {
	test("filter the cards, connect Higgsfield, price a video model, approve, and find the clip in the library", async ({
		page,
		request,
		browserName,
	}) => {
		const tag = `${browserName}-${randomBytes(3).toString("hex")}`;
		const marker = Buffer.alloc(8 + Buffer.byteLength(tag));
		marker.writeUInt32BE(marker.length, 0);
		marker.write("free", 4);
		marker.write(tag, 8);
		const clip = Buffer.concat([await readFile(testClip(0)), marker]);
		const api = await caller(request);
		const fake = await fakeHiggsfield(clip);
		const label = `Higgsfield ${tag}`;
		const projectName = validName(`Higgsfield clips ${tag}`);
		let connectionId: string | undefined;
		try {
			const projectId = String(
				(await makeProject(api, projectName)).project_id,
			);
			await signInAsPerson(page);
			await page.goto("/connections");

			// The filter shows only what each provider makes.
			const higgsfield = page.locator('[data-provider="higgsfield"]');
			const openai = page.locator('[data-provider="openai"]');
			await expect(higgsfield).toBeVisible();
			await expect(openai).toBeVisible();
			await page.locator('[data-provider-filter="video"]').click();
			await expect(higgsfield).toBeVisible();
			await expect(openai).toHaveCount(0);
			await expect(
				higgsfield.locator('[data-capability="video"]'),
			).toBeVisible();
			await page.locator('[data-provider-filter="all"]').click();
			await expect(openai).toBeVisible();

			// Connect with the pair the card asks for: the key never shows again.
			await expect(higgsfield).toContainText("id:secret");
			await higgsfield.getByLabel("Name for this connection").fill(label);
			await higgsfield.getByLabel("Base address of the API").fill(fake.url);
			await higgsfield.getByLabel("API key").fill(`${KEY_ID}:${KEY_SECRET}`);
			await higgsfield.getByRole("button", { name: "Save the key" }).click();
			const connection = higgsfield
				.locator("[data-provider-connection]")
				.filter({ hasText: label });
			await expect(connection).toContainText(label);
			await expect(page.locator("body")).not.toContainText(KEY_SECRET);

			connectionId = (
				(await api("GET", "/connections")) as {
					connections: { id: string; label: string }[];
				}
			).connections.find((c) => c.label === label)?.id;
			if (!connectionId) throw new Error("The connection was not made");

			// The price of a video model is per second; the product ships none.
			await connection.getByRole("button", { name: "Show the models" }).click();
			const model = connection.locator(`[data-model-id="${VIDEO_MODEL}"]`);
			await model.getByRole("button", { name: "Set the price" }).click();
			await model.getByLabel("Price of one second of video").fill("0.07");
			await model.getByRole("button", { name: "Save the price" }).click();
			await expect(model).toContainText("Per second of video: $0.07");

			await page.goto("/video-assets");
			await page.getByRole("button", { name: "Generate a video clip" }).click();
			const dialog = page.getByRole("dialog");
			await dialog.getByLabel("Project").selectOption({ label: projectName });
			await dialog.getByLabel("Connection").selectOption(connectionId);
			await dialog.getByLabel("Model").selectOption(VIDEO_MODEL);
			await dialog
				.getByLabel("What the clip shows")
				.fill("A paper boat crossing a puddle at dawn");
			await dialog.getByLabel("Seconds").fill("5");
			await dialog.getByLabel("Aspect ratio").selectOption("16:9");

			await dialog.getByRole("button", { name: "Show the estimate" }).click();
			await expect(dialog.getByTestId("generate-estimate")).toContainText(
				"Estimated cost: $0.35",
			);
			// The estimate and the wait make no outbound call.
			expect(fake.apiAuth).toHaveLength(0);

			await dialog.getByRole("button", { name: "Generate" }).click();
			await expect(dialog.getByTestId("generate-job")).toContainText(
				"Waiting for your approval.",
			);
			expect(fake.submissions).toHaveLength(0);

			const approvals = (await api("GET", "/approvals?state=pending")) as {
				requests: { id: string; kind: string; connection_id: string }[];
			};
			const pending = approvals.requests.find(
				(a) => a.kind === "video.generate" && a.connection_id === connectionId,
			);
			expect(pending).toBeDefined();
			await approve(page, String(pending?.id));

			await expect(dialog.getByTestId("generate-job")).toContainText(
				"1 of 1 made, it cost $0.35.",
				{ timeout: 120_000 },
			);
			// One submission with the key pair in the header and an idempotency key; the file came with no key.
			expect(fake.submissions).toHaveLength(1);
			expect(fake.submissions[0]).toMatchObject({
				prompt: "A paper boat crossing a puddle at dawn",
				duration: 5,
				aspect_ratio: "16:9",
			});
			expect(fake.idempotencyKeys[0]).not.toBe("undefined");
			expect(new Set(fake.apiAuth)).toEqual(
				new Set([`Key ${KEY_ID}:${KEY_SECRET}`]),
			);
			expect(fake.mediaAuth).toEqual(["undefined"]);
			await page.keyboard.press("Escape");

			const media = (await api("GET", `/projects/${projectId}/media`)) as {
				assets: { name: string; kind: string; state: string }[];
			};
			const asset = media.assets.find((a) => a.kind === "video");
			if (!asset) throw new Error("The project did not receive the video");
			expect(asset.state).toBe("ready");
		} finally {
			await fake.close();
			if (connectionId) await api("DELETE", `/connections/${connectionId}`);
		}
	});
});
