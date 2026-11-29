import { randomBytes } from "node:crypto";
import { closeSync, openSync, readFileSync, rmSync, writeSync } from "node:fs";
import {
	createServer,
	type IncomingMessage,
	type Server,
	type ServerResponse,
} from "node:http";
import type { AddressInfo } from "node:net";
import { join } from "node:path";
import AxeBuilder from "@axe-core/playwright";
import type { APIRequestContext, Page } from "@playwright/test";
import { ensureAccount, signInWithPassword } from "../support/account";
import { NETWORK_ADMIN, NETWORK_URL } from "../support/network";
import { horizontalOverflow, undersizedTargets } from "../support/wcag";
import { caller, expect, home, test } from "./helpers";

// Epic 107 (ADR-0054, SDD-017 section 14, SDD-016 section 13): a creator who connected a provider with a key chats
// with Stuarty about a project. The provider is a server of this spec on loopback that speaks the Chat Completions
// wire of OpenRouter as documented, follows a script chosen by the words of the message, and records what it
// receives; the server and the service are the real ones, so the tools run through the real MCP endpoint with the
// session token. No real provider is called, no real key is used and nothing is paid.
//
// @chromium-only: the sessions and the profiles belong to the whole workspace, which the browsers share, and the
// lock below keeps this file and the agent-chat spec from using it at the same time.
test.describe.configure({ mode: "serial", timeout: 180_000 });

const SECRET = "sk-or-v1-e2e-chat-CANARY-9f3a1c27";
const MODEL = "e2e/chat-model";
const NO_TOOLS_MODEL = "e2e/plain-model";
// Each model request reports this many input tokens, which the catalogue prices at $3 a million: $0.15 a step.
const STEP_TOKENS = 50_000;

const lockPath = (): string => join(home, "agent-chat.e2e.lock");

function takeLock(): boolean {
	try {
		const fd = openSync(lockPath(), "wx");
		writeSync(fd, String(process.pid));
		closeSync(fd);
		return true;
	} catch {
		let holder = Number.NaN;
		try {
			holder = Number(readFileSync(lockPath(), "utf8"));
		} catch {
			return false;
		}
		try {
			process.kill(holder, 0);
			return false;
		} catch {
			rmSync(lockPath(), { force: true });
			return false;
		}
	}
}

test.beforeAll(async () => {
	test.setTimeout(20 * 60_000);
	await expect
		.poll(takeLock, {
			message: "another browser holds the workspace of the chat tests",
			timeout: 19 * 60_000,
		})
		.toBe(true);
});

test.afterAll(() => {
	try {
		if (Number(readFileSync(lockPath(), "utf8")) === process.pid) {
			rmSync(lockPath(), { force: true });
		}
	} catch {
		// no lock to release
	}
});

interface Seen {
	auth: string;
	body: {
		messages: { role: string; content: string | null }[];
		tools?: unknown[];
	};
}

interface FakeProvider {
	url: string;
	requests: Seen[];
	modelReads: number;
	aborted: number;
	close(): Promise<void>;
}

function readBody(request: IncomingMessage): Promise<string> {
	return new Promise((resolve) => {
		let data = "";
		request.on("data", (chunk) => {
			data += String(chunk);
		});
		request.on("end", () => resolve(data));
	});
}

// What the model does is chosen by the person's message, which carries one of these words and an id: READ calls a
// tool that only reads, TRASH calls one that changes the project, SLOW never answers until the request is cancelled,
// FAIL is refused as a key the provider does not know. After a tool result the model says what happened.
async function fakeProvider(): Promise<FakeProvider> {
	const fake: FakeProvider = {
		url: "",
		requests: [],
		modelReads: 0,
		aborted: 0,
		close: () => Promise.resolve(),
	};
	let n = 0;
	const server: Server = createServer(
		(request: IncomingMessage, response: ServerResponse) => {
			void (async () => {
				const body = await readBody(request);
				const json = (status: number, value: unknown) => {
					response.writeHead(status, { "Content-Type": "application/json" });
					response.end(JSON.stringify(value));
				};
				const auth = String(request.headers.authorization ?? "");
				if (request.method === "GET" && request.url === "/api/v1/models") {
					fake.modelReads++;
					json(200, {
						data: [
							{
								id: MODEL,
								name: "E2E chat model",
								context_length: 200000,
								top_provider: { max_completion_tokens: 8192 },
								pricing: { prompt: "0.000003", completion: "0.000015" },
								supported_parameters: ["max_tokens", "tools"],
							},
							{
								id: NO_TOOLS_MODEL,
								name: "E2E model with no tools",
								context_length: 8000,
								top_provider: { max_completion_tokens: 1000 },
								pricing: { prompt: "0.000003", completion: "0.000015" },
							},
						],
					});
					return;
				}
				if (
					request.method !== "POST" ||
					request.url !== "/api/v1/chat/completions"
				) {
					json(404, {});
					return;
				}
				const parsed = JSON.parse(body) as Seen["body"];
				fake.requests.push({ auth, body: parsed });
				const last = parsed.messages[parsed.messages.length - 1];
				const said = [...parsed.messages]
					.reverse()
					.find((m) => m.role === "user")?.content;
				const order = /E2E-(READ|TRASH|SLOW|FAIL)\s+(\S+)/.exec(said ?? "");
				const answer = (
					text: string | null,
					calls: { name: string; args: unknown }[] = [],
				) =>
					json(200, {
						model: MODEL,
						choices: [
							{
								message: {
									content: text,
									tool_calls: calls.map((c, i) => ({
										id: `call_${++n}_${i}`,
										type: "function",
										function: {
											name: c.name,
											arguments: JSON.stringify(c.args),
										},
									})),
								},
								finish_reason: calls.length > 0 ? "tool_calls" : "stop",
							},
						],
						usage: { prompt_tokens: STEP_TOKENS, completion_tokens: 0 },
					});
				if (order === null) {
					answer("Hello from the fake model.");
				} else if (order[1] === "FAIL") {
					json(401, { error: { code: 401, message: "No auth credentials" } });
				} else if (order[1] === "SLOW") {
					const timer = setTimeout(() => answer("Too late."), 40_000);
					response.on("close", () => {
						clearTimeout(timer);
						if (!response.writableEnded) fake.aborted++;
					});
				} else if (last?.role === "tool") {
					answer(
						String(last.content).includes("did not allow")
							? "I could not do it: it was not allowed."
							: `Finished the ${order[1].toLowerCase()} step.`,
					);
				} else if (order[1] === "READ") {
					answer(null, [
						{ name: "project_get", args: { project_id: order[2] } },
					]);
				} else {
					answer(null, [
						{ name: "project_trash", args: { project_id: order[2] } },
					]);
				}
			})();
		},
	);
	await new Promise<void>((resolve) =>
		server.listen(0, "127.0.0.1", () => resolve()),
	);
	fake.url = `http://127.0.0.1:${(server.address() as AddressInfo).port}`;
	fake.close = () =>
		new Promise((resolve) => {
			server.closeAllConnections();
			server.close(() => resolve());
		});
	return fake;
}

const unique = () => randomBytes(3).toString("hex");

const JSON_HEADERS = {
	"Content-Type": "application/json",
	"Sec-Fetch-Site": "same-origin",
};

async function signInAsPerson(page: Page): Promise<void> {
	await ensureAccount(page.request, home);
	await signInWithPassword(page);
	await page.goto("/");
}

// The profiles belong to the workspace: a person removes every one, so that the panel opens on the setup.
async function clearProfiles(page: Page): Promise<void> {
	const listed = await page.request.get("/api/v1/agents/profiles");
	expect(listed.ok()).toBe(true);
	const { profiles } = (await listed.json()) as {
		profiles: { name: string }[];
	};
	for (const p of profiles) {
		const gone = await page.request.delete(
			`/api/v1/agents/profiles/${encodeURIComponent(p.name)}`,
			{ headers: JSON_HEADERS },
		);
		expect(gone.ok()).toBe(true);
	}
}

// A person ends the sessions that are live, so that none is left to the next test (a workspace holds four).
async function endSessions(page: Page, projects: string[]): Promise<void> {
	for (const project of projects) {
		const listed = await page.request.get(
			`/api/v1/projects/${project}/chat/sessions`,
		);
		if (!listed.ok()) continue;
		const { sessions } = (await listed.json()) as {
			sessions: { id: string; live: boolean }[];
		};
		for (const s of sessions.filter((x) => x.live)) {
			await page.request.post(`/api/v1/chat/sessions/${s.id}/cancel`, {
				data: { end: true },
				headers: JSON_HEADERS,
			});
		}
	}
}

async function makeProject(
	api: Awaited<ReturnType<typeof caller>>,
	name: string,
): Promise<string> {
	const created = await api("POST", "/projects", { name });
	return String(created.project_id);
}

async function removeConnection(page: Page, id: string): Promise<void> {
	await page.request.delete(`/api/v1/connections/${id}`, {
		headers: JSON_HEADERS,
	});
}

// What a browser sent and received after the key was typed: no key may be among it.
function watch(page: Page): { traffic: string[] } {
	const traffic: string[] = [];
	page.on("request", (request) => {
		traffic.push(
			`${request.method()} ${request.url()} ${request.postData() ?? ""}`,
		);
	});
	page.on("response", (response) => {
		if (response.url().includes("/api/")) {
			void response
				.text()
				.then((text) => traffic.push(`${response.url()} ${text}`))
				.catch(() => undefined);
		}
	});
	return { traffic };
}

// The connection form of the card of OpenRouter, as a person fills it: the key is typed once and never shown again.
async function connectOpenRouter(
	page: Page,
	label: string,
	fake: FakeProvider,
): Promise<void> {
	const card = page.locator('[data-provider="openrouter"]');
	await card
		.getByRole("button", { name: "Connect with an API key OpenRouter" })
		.click();
	const form = page.getByRole("dialog");
	await form.getByLabel("Name for this connection").fill(label);
	await form.getByLabel("Base address of the API").fill(`${fake.url}/api/v1`);
	await form.getByLabel("API key").fill(SECRET);
	await form.getByRole("button", { name: "Save the key" }).click();
	await expect(form).toHaveCount(0);
	await expect(card).toContainText(label);
}

// The card "Use in chat" of the Connections page opens the panel: from there on the setup is the one of the panel.
async function openFromCard(page: Page, label: string): Promise<void> {
	await page.goto("/connections");
	const card = page.getByTestId("connections-chat");
	await expect(card.getByTestId("connections-chat-offered")).toContainText(
		label,
	);
	await card.getByTestId("connections-open-chat").click();
	await expect(page.getByTestId("chat-panel")).toBeVisible();
}

async function saveProviderProfile(
	page: Page,
	label: string,
	name: string,
): Promise<void> {
	const setup = page.getByTestId("chat-provider-setup");
	await expect(setup).toBeVisible();
	await setup
		.getByLabel("Connection")
		.selectOption({ label: `${label} · OpenRouter` });
	// A model that takes no tools is not offered for a chat.
	await expect(setup.getByLabel("Model").locator("option")).toHaveText([MODEL]);
	await setup.getByLabel("Name", { exact: true }).fill(name);
	await setup.getByRole("button", { name: "Connect the agent" }).click();
	await expect(page.getByLabel("Message to the agent")).toBeVisible();
}

// Starts a session over the profile, and decides its budget in Approvals in a second tab of the same person, so that
// the panel keeps its live connection. Nothing is sent to the provider before it is decided.
async function startAndApprove(
	page: Page,
	project: string,
	name: string,
	budget: string,
	fake: FakeProvider,
): Promise<void> {
	const panel = page.getByTestId("chat-panel");
	await panel.getByLabel("Project").selectOption(project);
	await panel.getByLabel("Agent", { exact: true }).selectOption(name);
	await panel.getByLabel("Budget for this chat").fill(budget);
	const before = fake.requests.length;
	await panel
		.getByRole("button", { name: /Start a conversation|New session/ })
		.click();
	await expect(panel.getByTestId("chat-budget-pending")).toBeVisible();
	expect(fake.requests.length).toBe(before);

	// The request of this session, named by the service, so a request another run left in the queue is not decided.
	const listed = await page.request.get(
		`/api/v1/projects/${project}/chat/sessions`,
	);
	const { sessions } = (await listed.json()) as {
		sessions: { live: boolean; budget_request_id?: string }[];
	};
	const requestId = sessions.find((s) => s.live)?.budget_request_id;
	if (requestId === undefined)
		throw new Error("the session has no budget request");
	const other = await page.context().newPage();
	try {
		await other.goto("/approvals");
		const row = other.locator(`[data-approval-id="${requestId}"]`);
		await expect(row).toContainText(`Chat with openrouter, model ${MODEL}`);
		await row.getByRole("button", { name: "Approve" }).click();
		await expect(row).toHaveCount(0);
	} finally {
		await other.close();
	}
	await expect(panel.getByTestId("chat-state")).toContainText(
		"Waiting for you",
	);
	await expect(panel.getByTestId("chat-state")).toContainText("Live");
}

async function say(page: Page, text: string): Promise<void> {
	await page.getByLabel("Message to the agent").fill(text);
	await page.getByRole("button", { name: "Send" }).click();
}

async function projectState(
	api: Awaited<ReturnType<typeof caller>>,
	project: string,
): Promise<string> {
	const list = (await api("GET", "/projects?include_trashed=true")) as {
		projects: { id: string; state: string }[];
	};
	return list.projects.find((p) => p.id === project)?.state ?? "gone";
}

test.describe("provider chat @chromium-only", () => {
	let fake: FakeProvider;
	const projects: string[] = [];
	const connections: string[] = [];

	test.beforeEach(async () => {
		fake = await fakeProvider();
	});

	test.afterEach(async ({ page }) => {
		await endSessions(page, projects.splice(0));
		await clearProfiles(page);
		for (const id of connections.splice(0)) await removeConnection(page, id);
		await fake.close();
	});

	async function connectedByKey(
		page: Page,
		request: APIRequestContext,
		label: string,
	): Promise<void> {
		const api = await caller(request);
		const made = (await api("POST", "/connections", {
			kind: "openrouter",
			label,
			endpoint: `${fake.url}/api/v1`,
			accepts: ["text"],
			secret: SECRET,
		})) as { id: string };
		connections.push(String(made.id));
		await signInAsPerson(page);
		await clearProfiles(page);
	}

	test("a creator opens the chat from the Connections card, sets it up with a budget, and a read call runs", async ({
		page,
		request,
	}) => {
		const api = await caller(request);
		const tag = unique();
		const label = `Router ${tag}`;
		const project = await makeProject(api, `Chat read ${tag}`);
		projects.push(project);
		await signInAsPerson(page);
		await clearProfiles(page);
		await page.goto("/connections");
		const connectsBefore = (
			(await api("GET", "/connections")) as { connections: { id: string }[] }
		).connections.map((c) => c.id);
		const traffic = watch(page);

		// With no connection, the card says what to connect and has no button to open a chat over nothing.
		const card = page.getByTestId("connections-chat");
		await expect(card).toBeVisible();
		await expect(card.getByTestId("connections-chat-none")).toBeVisible();
		await expect(card.getByTestId("connections-open-chat")).toHaveCount(0);

		await connectOpenRouter(page, label, fake);
		const made = (
			(await api("GET", "/connections")) as {
				connections: { id: string; label: string }[];
			}
		).connections.find(
			(c) => !connectsBefore.includes(c.id) && c.label === label,
		);
		if (made === undefined) throw new Error("The connection was not made");
		connections.push(made.id);
		const sentAtCreate = traffic.traffic.length;

		// The card lists the connection by the label the person gave it, and opening the chat from it calls no
		// provider and starts no session.
		await expect(card.getByTestId("connections-chat-offered")).toContainText(
			label,
		);
		const sessionsBefore = traffic.traffic.filter((t) =>
			/POST .*\/chat\/sessions/.test(t),
		).length;
		await card.getByTestId("connections-open-chat").click();
		const panel = page.getByTestId("chat-panel");
		await expect(panel).toBeVisible();
		await saveProviderProfile(page, label, "e2e-router");
		expect(fake.requests.length).toBe(0);
		expect(
			traffic.traffic.filter((t) => /POST .*\/chat\/sessions/.test(t)).length,
		).toBe(sessionsBefore);

		// The budget is shown and approved before the first message.
		await startAndApprove(page, project, "e2e-router", "1", fake);
		await expect(panel.getByTestId("chat-provider-session")).toContainText(
			"Budget left: $1.00",
		);
		await say(page, `E2E-READ ${project}`);
		await expect(panel.getByTestId("chat-tool").first()).toBeVisible();
		await expect(panel.getByTestId("chat-agent").last()).toContainText(
			"Finished the read step.",
		);
		await expect(panel.getByTestId("chat-state")).toContainText(
			"Waiting for you",
		);
		// Two model requests of $0.15 each were settled with the usage the provider reported.
		await expect(panel.getByTestId("chat-provider-session")).toContainText(
			"Budget left: $0.70",
		);
		expect(fake.requests).toHaveLength(2);
		for (const r of fake.requests) {
			expect(r.auth).toBe(`Bearer ${SECRET}`);
			expect(r.body.tools?.length ?? 0).toBeGreaterThan(0);
		}
		expect(await projectState(api, project)).toBe("active");

		// No key is in the page, and none went out in or came back from a request of the browser after the
		// one that saved it.
		await expect(page.locator("body")).not.toContainText(SECRET);
		expect(await page.content()).not.toContain(SECRET);
		await page.reload();
		await expect(page.locator("body")).not.toContainText(SECRET);
		for (const line of traffic.traffic.slice(sentAtCreate)) {
			expect(line).not.toContain(SECRET);
		}
		const list = JSON.stringify(await api("GET", "/connections"));
		const listed = JSON.stringify(await api("GET", "/providers"));
		expect(list).not.toContain(SECRET);
		expect(listed).not.toContain(SECRET);
	});

	test("a call that changes the project waits for the person: allowed once it runs, refused it never does", async ({
		page,
		request,
	}) => {
		const api = await caller(request);
		const tag = unique();
		const label = `Router ${tag}`;
		const allowed = await makeProject(api, `Chat allow ${tag}`);
		const refused = await makeProject(api, `Chat refuse ${tag}`);
		projects.push(allowed, refused);
		await connectedByKey(page, request, label);
		await openFromCard(page, label);
		await saveProviderProfile(page, label, "e2e-router");
		const panel = page.getByTestId("chat-panel");

		await startAndApprove(page, allowed, "e2e-router", "1", fake);
		await say(page, `E2E-TRASH ${allowed}`);
		const ask = panel.getByTestId("chat-permission");
		await expect(ask).toBeVisible();
		await expect(panel.getByTestId("chat-state")).toContainText(
			"Asking your permission",
		);
		// Nothing ran while the person had not answered, and the card is the server's, not the model's.
		expect(await projectState(api, allowed)).toBe("active");
		await expect(ask.getByRole("button", { name: /always/i })).toHaveCount(0);
		await ask.getByRole("button", { name: "Allow once" }).click();
		await expect(panel.getByTestId("chat-agent").last()).toContainText(
			"Finished the trash step.",
		);
		expect(await projectState(api, allowed)).not.toBe("active");

		// The same call, refused: the project stays and the model is told it was not allowed.
		await startAndApprove(page, refused, "e2e-router", "1", fake);
		await say(page, `E2E-TRASH ${refused}`);
		await expect(ask.last()).toBeVisible();
		await ask.last().getByRole("button", { name: "Reject" }).click();
		await expect(panel.getByTestId("chat-agent").last()).toContainText(
			"I could not do it: it was not allowed.",
		);
		expect(await projectState(api, refused)).toBe("active");
	});

	test("a budget that cannot pay for a step stops the turn before the provider is asked, in plain words", async ({
		page,
		request,
	}) => {
		const api = await caller(request);
		const tag = unique();
		const label = `Router ${tag}`;
		const project = await makeProject(api, `Chat budget ${tag}`);
		projects.push(project);
		await connectedByKey(page, request, label);
		await openFromCard(page, label);
		await saveProviderProfile(page, label, "e2e-router");
		const panel = page.getByTestId("chat-panel");
		await startAndApprove(page, project, "e2e-router", "0.001", fake);
		await say(page, "Hello");
		await expect(panel.getByTestId("chat-notice").last()).toContainText(
			"This chat used its approved budget.",
		);
		expect(fake.requests).toHaveLength(0);
		await expect(panel.getByTestId("chat-provider-session")).toContainText(
			"Budget left: $0.00",
		);
	});

	test("a turn that is cancelled ends with a plain sentence, and a refused key says so", async ({
		page,
		request,
	}) => {
		const api = await caller(request);
		const tag = unique();
		const label = `Router ${tag}`;
		const project = await makeProject(api, `Chat cancel ${tag}`);
		projects.push(project);
		await connectedByKey(page, request, label);
		await openFromCard(page, label);
		await saveProviderProfile(page, label, "e2e-router");
		const panel = page.getByTestId("chat-panel");
		await startAndApprove(page, project, "e2e-router", "1", fake);

		await say(page, "E2E-SLOW now");
		await expect(panel.getByTestId("chat-state")).toContainText("Working");
		await expect.poll(() => fake.requests.length).toBe(1);
		await panel.getByRole("button", { name: "Stop", exact: true }).click();
		await expect(panel.getByTestId("chat-notice").last()).toContainText(
			"The message was cancelled.",
		);
		await expect(panel.getByTestId("chat-state")).toContainText(
			"Waiting for you",
		);
		// The request in flight was cancelled, not left to finish.
		await expect.poll(() => fake.aborted).toBe(1);

		await say(page, "E2E-FAIL now");
		await expect(panel.getByTestId("chat-notice").last()).toContainText(
			"The provider refused the key.",
		);
		await expect(
			panel.getByText(/E_PROVIDER|401|No auth credentials/),
		).toHaveCount(0);
	});

	test("a ChatGPT sign-in and a server on a network are not offered for a chat, and the card says why", async ({
		page,
		playwright,
	}) => {
		// A server shared on a network refuses the chat itself: a connection of a provider that runs one is listed
		// with the reason, and the button that opens the chat is not there.
		const context = await playwright.request.newContext({
			baseURL: NETWORK_URL,
		});
		let connection = "";
		try {
			for (let attempt = 0; ; attempt++) {
				const login = await context.post("/auth/login", {
					data: NETWORK_ADMIN,
					headers: { Origin: NETWORK_URL },
				});
				if (login.ok()) break;
				if (login.status() !== 429 || attempt === 12) {
					throw new Error(`admin login: ${login.status()}`);
				}
				await new Promise((resolve) => setTimeout(resolve, 5_000));
			}
			const label = `Network ${unique()}`;
			const made = await context.post("/api/v1/connections", {
				data: {
					kind: "openrouter",
					label,
					endpoint: `${fake.url}/api/v1`,
					accepts: ["text"],
					secret: SECRET,
				},
				headers: { Origin: NETWORK_URL, "Content-Type": "application/json" },
			});
			expect(made.ok(), await made.text()).toBe(true);
			connection = String(((await made.json()) as { id: string }).id);

			const state = await context.storageState();
			await page.context().addCookies(state.cookies);
			await page.goto(`${NETWORK_URL}/connections`);
			const card = page.getByTestId("connections-chat");
			await expect(card).toContainText(label);
			await expect(card.getByTestId("connections-chat-refused")).toContainText(
				"only when Stuarty runs on your own machine",
			);
			await expect(card.getByTestId("connections-chat-offered")).toHaveCount(0);
			await expect(page.getByTestId("connections-open-chat")).toHaveCount(0);
			await expect(page.locator("body")).not.toContainText(SECRET);
		} finally {
			if (connection !== "") {
				await context.delete(`/api/v1/connections/${connection}`, {
					headers: { Origin: NETWORK_URL, "Content-Type": "application/json" },
				});
			}
			await context.dispose();
		}
	});

	for (const lang of ["en", "pt-BR"] as const) {
		for (const theme of ["light", "dark"] as const) {
			test(`the card and the setup of the chat, in ${lang} and the ${theme} theme, on a phone, by keyboard, with axe`, async ({
				page,
				request,
			}) => {
				test.setTimeout(240_000);
				const label = `Router ${unique()}`;
				await page.addInitScript(
					([l, th]) => {
						localStorage.setItem("vv.lang", l);
						localStorage.setItem("theme", th);
					},
					[lang, theme],
				);
				await connectedByKey(page, request, label);
				await page.setViewportSize({ width: 375, height: 740 });
				await page.goto("/connections");
				await expect(page.locator("html.dark")).toHaveCount(
					theme === "dark" ? 1 : 0,
				);
				const card = page.getByTestId("connections-chat");
				await expect(
					card.getByTestId("connections-chat-offered"),
				).toContainText(label);
				await expect(card.getByRole("heading", { level: 3 })).toHaveText(
					lang === "en" ? "Use in chat" : "Usar no chat",
				);

				// The card, with nothing that scrolls sideways and no target that is too small.
				expect(await horizontalOverflow(page)).toBeFalsy();
				expect(await undersizedTargets(page)).toEqual([]);
				let axe = await new AxeBuilder({ page })
					.withTags(["wcag2a", "wcag2aa", "wcag21aa", "wcag22aa"])
					.analyze();
				expect(axe.violations).toEqual([]);

				// The keyboard reaches the button and opens the panel; the panel takes the focus and Escape closes it.
				const open = card.getByTestId("connections-open-chat");
				await open.focus();
				await page.keyboard.press("Enter");
				const panel = page.getByTestId("chat-panel");
				await expect(panel).toBeVisible();
				await expect(panel.getByRole("heading", { level: 2 })).toBeFocused();
				await expect(panel.getByTestId("chat-provider-setup")).toBeVisible();
				expect(await horizontalOverflow(page)).toBeFalsy();
				axe = await new AxeBuilder({ page })
					.include("#chat-panel")
					.withTags(["wcag2a", "wcag2aa", "wcag21aa", "wcag22aa"])
					.analyze();
				expect(axe.violations).toEqual([]);
				await page.keyboard.press("Escape");
				await expect(panel).toBeHidden();
			});
		}
	}
});
