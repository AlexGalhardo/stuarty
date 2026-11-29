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
					// It never answers: the request ends when the client cancels it (or when the fake is closed).
					response.on("close", () => {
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

interface Traffic {
	sent: string[];
	// What came back, read to its end: the bodies of the API answers that are not an event stream.
	received(): Promise<string[]>;
}

// Everything the browser sent and received from now on. A body is read apart from the event that announces it, so
// the answers are waited for before any of them is looked at. An event stream has no end to wait for: what it
// carries is read from the transcript instead.
function watch(page: Page): Traffic {
	const sent: string[] = [];
	const bodies: Promise<string>[] = [];
	page.on("request", (request) => {
		sent.push(
			`${request.method()} ${request.url()} ${JSON.stringify(request.headers())} ${request.postData() ?? ""}`,
		);
	});
	page.on("response", (response) => {
		const type = response.headers()["content-type"] ?? "";
		if (
			response.url().includes("/api/") &&
			!type.startsWith("text/event-stream")
		) {
			const name = `${response.request().method()} ${response.url()}`;
			bodies.push(
				response.text().then(
					(text) => `${name} ${text}`,
					// A body the browser dropped when it left the page was never shown.
					() => name,
				),
			);
		}
	});
	return { sent, received: () => Promise.all(bodies) };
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

// The button of one connection in the card "Use in chat", found by the name a screen reader says: the specs share a
// workspace, so another connection may be in the card.
function openButton(page: Page, label: string) {
	return page
		.getByTestId("connections-chat")
		.getByRole("button", { name: `Open the chat ${label} · OpenRouter` });
}

// The card "Use in chat" of the Connections page opens the setup of the panel with the connection in the form. It
// reads nothing from the provider: the person asks for the models.
async function openFromCard(page: Page, label: string): Promise<void> {
	await page.goto("/connections");
	await openButton(page, label).click();
	await expect(page.getByTestId("chat-panel")).toBeVisible();
}

async function saveProviderProfile(
	page: Page,
	label: string,
	name: string,
): Promise<void> {
	const setup = page.getByTestId("chat-provider-setup");
	await expect(setup).toBeVisible();
	await expect(
		setup.getByLabel("Connection").locator("option:checked"),
	).toHaveText(`${label} · OpenRouter`);
	await setup.getByRole("button", { name: "Read the models" }).click();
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
		await connectedByKeyOnly(await caller(request), label);
		await signInAsPerson(page);
		await clearProfiles(page);
	}

	async function connectedByKeyOnly(
		api: Awaited<ReturnType<typeof caller>>,
		label: string,
	): Promise<void> {
		const made = (await api("POST", "/connections", {
			kind: "openrouter",
			label,
			endpoint: `${fake.url}/api/v1`,
			accepts: ["text"],
			secret: SECRET,
		})) as { id: string };
		connections.push(String(made.id));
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

		await expect(page.getByTestId("connections-chat")).toBeVisible();
		await expect(openButton(page, label)).toHaveCount(0);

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

		// The card names the connection by the label the person gave it. Opening the chat from it puts the connection
		// in the form, and asks nothing of the provider (not even its models), saves nothing, starts no session and
		// asks for no approval.
		const sentBefore = traffic.sent.length;
		await openButton(page, label).click();
		const panel = page.getByTestId("chat-panel");
		await expect(panel).toBeVisible();
		await expect(
			panel.getByLabel("Connection").locator("option:checked"),
		).toHaveText(`${label} · OpenRouter`);
		await expect(panel.getByLabel("Model")).toBeDisabled();

		// The models are read once, when the person asks, and the agent is saved by one request: a read, a session or a
		// save made when the panel opened would be one more request here, whenever it was answered.
		await saveProviderProfile(page, label, "e2e-router");
		const since = traffic.sent.slice(sentBefore);
		expect(
			since.filter(
				(t) =>
					t.startsWith("GET ") && t.includes(`/connections/${made.id}/models`),
			),
		).toHaveLength(1);
		const changes = since.filter((t) => !t.startsWith("GET "));
		expect(changes).toHaveLength(1);
		expect(changes[0]).toMatch(/^PUT \S+\/api\/v1\/agents\/profiles\//);
		expect(fake.requests).toHaveLength(0);
		const pending = JSON.stringify(
			await api("GET", "/approvals?state=pending"),
		);
		expect(pending).not.toContain(made.id);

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

		// No key is in the page. The browser sent it once, in the request that saved it, and no answer holds it, the
		// answer of that request included.
		await expect(page.locator("body")).not.toContainText(SECRET);
		expect(await page.content()).not.toContain(SECRET);
		const received = await traffic.received();
		const create = /^POST \S+\/api\/v1\/connections /;
		expect(received.some((line) => create.test(line))).toBe(true);
		expect(received.filter((line) => line.includes(SECRET))).toEqual([]);
		const withKey = traffic.sent.filter((line) => line.includes(SECRET));
		expect(withKey).toHaveLength(1);
		expect(withKey[0]).toMatch(create);
		// What the stream of the session carried, as the service keeps it.
		const listedSessions = (await (
			await page.request.get(`/api/v1/projects/${project}/chat/sessions`)
		).json()) as { sessions: { id: string }[] };
		const transcript = await page.request.get(
			`/api/v1/chat/sessions/${listedSessions.sessions[0]?.id}/transcript`,
		);
		expect(transcript.ok()).toBe(true);
		const spoken = await transcript.text();
		expect(spoken).toContain("Finished the read step.");
		expect(spoken).not.toContain(SECRET);
		await page.reload();
		await expect(page.locator("body")).not.toContainText(SECRET);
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
		// The largest answer alone may cost $0.12, so five cents cannot pay for a step: the amount is large enough to be
		// shown, and stays whole because nothing was reserved or spent.
		await startAndApprove(page, project, "e2e-router", "0.05", fake);
		await say(page, "Hello");
		await expect(panel.getByTestId("chat-notice").last()).toContainText(
			"This chat used its approved budget.",
		);
		expect(fake.requests).toHaveLength(0);
		await expect(panel.getByTestId("chat-provider-session")).toContainText(
			"Budget left: $0.05",
		);
	});

	test("with an agent already connected, the card still opens the setup of the connection that was picked", async ({
		page,
		request,
	}) => {
		const api = await caller(request);
		const tag = unique();
		const label = `Router ${tag}`;
		const second = `Second ${tag}`;
		const project = await makeProject(api, `Chat pick ${tag}`);
		projects.push(project);
		await connectedByKey(page, request, label);
		await openFromCard(page, label);
		await saveProviderProfile(page, label, "e2e-router");

		await connectedByKeyOnly(api, second);
		await openFromCard(page, second);
		await expect(page.getByTestId("chat-profiles")).toContainText("e2e-router");
		await saveProviderProfile(page, second, "e2e-second");
		// Once it is saved the conversation is shown, with both agents to pick from.
		await expect(
			page.getByTestId("chat-panel").getByLabel("Agent", { exact: true }),
		).toContainText("e2e-second");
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

	test("a server on a network offers no chat and refuses a profile for the reason the card shows", async ({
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
			// The login answers five attempts a minute for one email, so a 429 is asked again, never slept on.
			await expect
				.poll(
					async () =>
						(
							await context.post("/auth/login", {
								data: NETWORK_ADMIN,
								headers: { Origin: NETWORK_URL },
							})
						).status(),
					{ intervals: [5_000], timeout: 60_000 },
				)
				.toBe(200);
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
			// Nothing to connect is suggested where no connection can run a chat.
			await expect(card.getByTestId("connections-chat-none")).toContainText(
				"A server shared on a network runs no chat",
			);
			await expect(page.locator("body")).not.toContainText(SECRET);

			const profile = await context.put("/api/v1/agents/profiles/e2e-network", {
				data: { connection_id: connection, model: MODEL },
				headers: { Origin: NETWORK_URL, "Content-Type": "application/json" },
			});
			expect(profile.ok()).toBe(false);
			expect(await profile.text()).toContain('"reason":"local_only"');
			expect(fake.modelReads).toBe(0);
			expect(fake.requests).toHaveLength(0);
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
				const open = card.getByRole("button", {
					name: `${lang === "en" ? "Open the chat" : "Abrir o chat"} ${label} · OpenRouter`,
				});
				await open.focus();
				await page.keyboard.press("Enter");
				const panel = page.getByTestId("chat-panel");
				await expect(panel).toBeVisible();
				await expect(panel.getByRole("heading", { level: 2 })).toBeFocused();
				await expect(panel.getByTestId("chat-provider-setup")).toBeVisible();
				await expect(
					panel.getByTestId("chat-provider-read-models"),
				).toBeVisible();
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
