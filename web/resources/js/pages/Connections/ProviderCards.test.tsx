import { renderToString } from "react-dom/server";
import { describe, expect, test } from "vitest";

import { I18nProvider } from "@/lib/i18n";
import { SessionProvider } from "@/lib/session";
import type {
	Connection,
	CostSummary,
	ModelView,
	ProviderView,
} from "../../editor/api/types";
import ProviderCards, {
	ChatCard,
	ConnectForm,
	ModelRow,
} from "./ProviderCards";
import { testResultText } from "./testResult";

const PAYLOAD = "<img src=x onerror=window.__pwned=1>";

const messages = {
	"ui.providers.title": "AI providers",
	"ui.providers.intro": "Connect your own key.",
	"ui.providers.docs": "Where to find the key",
	"ui.providers.none": "Not connected yet.",
	"ui.providers.connect_title": "Connect {provider} with an API key",
	"ui.providers.connect_action": "Connect with an API key",
	"ui.providers.connect_name": "Name for this connection",
	"ui.providers.connect_address": "Base address of the API",
	"ui.providers.connect_key": "API key",
	"ui.providers.connect_hint": "Stored encrypted.",
	"ui.providers.connect_submit": "Save the key",
	"ui.providers.check": "Check the key",
	"ui.providers.models": "Show the models",
	"ui.providers.limits":
		"Up to {context} tokens, {output} of them in the answer",
	"ui.providers.price":
		"Per million tokens: {input} in, {output} out ({source})",
	"ui.providers.price_none": "No price yet.",
	"ui.providers.price_unit.image": "Per image: {amount} ({source})",
	"ui.providers.price_unit.mchar":
		"Per million characters: {amount} ({source})",
	"ui.providers.price_unit.second": "Per second of video: {amount} ({source})",
	"ui.providers.source.user": "your price",
	"ui.providers.source.catalogue": "published by the provider",
	"ui.providers.source.none": "none",
	"ui.providers.set_price": "Set the price",
	"ui.providers.spend": "Spent today: {amount}",
	"ui.providers.spend_none": "Nothing spent today.",
	"ui.providers.connect_hosts": "Hosts of the generated files",
	"ui.providers.connect_hosts_help": "Where the files are fetched from.",
	"ui.providers.connect_hosts_ph": "files.example.com",
	"ui.providers.key_hint.higgsfield": "Paste id:secret.",
	"ui.providers.capabilities": "What this provider makes",
	"ui.providers.capability.text": "Text",
	"ui.providers.capability.image": "Image",
	"ui.providers.capability.video": "Video",
	"ui.providers.capability.voice": "Voice",
	"ui.providers.filter": "Filter the providers",
	"ui.providers.filter_all": "All",
	"ui.providers.filter_text": "Text",
	"ui.providers.filter_image": "Image",
	"ui.providers.filter_video": "Video",
	"ui.providers.filter_voice": "Voice",
};

const provider: ProviderView = {
	id: "openai",
	name: "OpenAI",
	capabilities: ["text"],
	credential_kinds: ["api_key"],
	default_endpoint: "https://api.openai.com/v1",
	docs_url: "https://platform.openai.com/api-keys",
	connections: ["con_1"],
};

const connection: Connection = {
	id: "con_1",
	kind: "openai",
	label: PAYLOAD,
	endpoint: "https://api.openai.com/v1",
	hosts: ["api.openai.com"],
	accepts: ["text"],
	created_at: "2026-11-19T12:00:00Z",
	last_used_at: null,
	secret_set: true,
};

const model = (extra: Partial<ModelView> = {}): ModelView => ({
	id: "a-model",
	name: "A model",
	context_tokens: 0,
	output_tokens: 0,
	price: null,
	price_source: "none",
	...extra,
});

function wrap(node: React.ReactNode): string {
	return renderToString(
		<I18nProvider messages={messages} locale="en" locales={["en"]}>
			{node}
		</I18nProvider>,
	);
}

function form(provider: ProviderView): string {
	return wrap(
		<ConnectForm provider={provider} onConnected={() => undefined} />,
	);
}

const cost = (micros: number): CostSummary => ({
	ceilings: [],
	today: [],
	day: "2026-11-19",
	days: [
		{
			day: "2026-11-19",
			connection_id: "con_1",
			currency: "USD",
			micros,
		},
		{
			day: "2026-11-18",
			connection_id: "con_1",
			currency: "USD",
			micros: 999_000_000,
		},
		{
			day: "2026-11-19",
			connection_id: "con_2",
			currency: "USD",
			micros: 888_000_000,
		},
	],
});

// SDD-007 section 8.5, threat T-22: the label of a connection and the name of a model are text from a
// person and from the network; both reach the page as text, never as markup.
describe("the provider cards render text from people and from the network as text", () => {
	test("the label of a connection and the name of a model", () => {
		const html = wrap(
			<ProviderCards
				providers={[provider]}
				connections={[connection]}
				cost={null}
				onChanged={() => undefined}
			/>,
		);
		expect(html).toContain("&lt;img src=x onerror=window.__pwned=1&gt;");
		expect(html).not.toContain("<img");

		const row = wrap(
			<ul>
				<ModelRow
					model={model({ name: PAYLOAD })}
					onPrice={() => Promise.resolve()}
				/>
			</ul>,
		);
		expect(row).toContain("&lt;img");
		expect(row).not.toContain("<img");
	});
});

describe("a provider card", () => {
	test("names the provider, links to where the key is, and has the button that opens the form", () => {
		const html = wrap(
			<ProviderCards
				providers={[provider]}
				connections={[connection]}
				cost={null}
				onChanged={() => undefined}
			/>,
		);
		expect(html).toContain("OpenAI");
		expect(html).toContain("https://platform.openai.com/api-keys");
		expect(html).toContain('data-provider-connect="openai"');
		expect(html).toContain("Connect with an API key");
		expect(html).not.toContain('type="password"');
	});

	test("the form takes a key without showing it", () => {
		const html = form(provider);
		expect(html).toContain('type="password"');
		expect(html).toContain("https://api.openai.com/v1");
		expect(html).toContain("Save the key");
	});

	test("says so when there is no connection yet", () => {
		const html = wrap(
			<ProviderCards
				providers={[{ ...provider, connections: [] }]}
				connections={[]}
				cost={null}
				onChanged={() => undefined}
			/>,
		);
		expect(html).toContain("Not connected yet.");
	});

	test("shows the spend of today of the connection and nothing of other days or connections", () => {
		const html = wrap(
			<ProviderCards
				providers={[provider]}
				connections={[connection]}
				cost={cost(1_500_000)}
				onChanged={() => undefined}
			/>,
		);
		expect(html).toContain("Spent today:");
		expect(html).toContain("1.50");
		expect(html).not.toContain("999");
		expect(html).not.toContain("888");
	});

	test("says nothing was spent when no line of today is the connection's", () => {
		const html = wrap(
			<ProviderCards
				providers={[provider]}
				connections={[connection]}
				cost={{ ...cost(0), days: [] }}
				onChanged={() => undefined}
			/>,
		);
		expect(html).toContain("Nothing spent today.");
	});
});

describe("a model row", () => {
	test("says a model has no price, and where a price comes from", () => {
		expect(
			wrap(
				<ul>
					<ModelRow model={model()} onPrice={() => Promise.resolve()} />
				</ul>,
			),
		).toContain("No price yet.");

		const priced = wrap(
			<ul>
				<ModelRow
					model={model({
						price: {
							currency: "USD",
							input_micros_per_mtok: 2_500_000,
							output_micros_per_mtok: 10_000_000,
						},
						price_source: "user",
						context_tokens: 128000,
						output_tokens: 16000,
					})}
					onPrice={() => Promise.resolve()}
				/>
			</ul>,
		);
		expect(priced).toContain("2.50");
		expect(priced).toContain("10.00");
		expect(priced).toContain("your price");
		expect(priced).toContain("128,000");
		expect(priced).not.toContain("No price yet.");
	});

	test("prices an image model per image and says a price of tokens is no price for it", () => {
		const perImage = wrap(
			<ul>
				<ModelRow
					model={model({
						capability: "image",
						price: {
							currency: "USD",
							input_micros_per_mtok: 0,
							output_micros_per_mtok: 0,
							unit: "image",
							unit_micros: 40_000,
						},
						price_source: "user",
					})}
					onPrice={() => Promise.resolve()}
				/>
			</ul>,
		);
		expect(perImage).toContain("Per image: $0.04");
		expect(perImage).toContain("your price");

		// The price of tokens does not apply to an image: the row says there is none.
		const wrongUnit = wrap(
			<ul>
				<ModelRow
					model={model({
						capability: "image",
						price: {
							currency: "USD",
							input_micros_per_mtok: 2_500_000,
							output_micros_per_mtok: 10_000_000,
						},
						price_source: "user",
					})}
					onPrice={() => Promise.resolve()}
				/>
			</ul>,
		);
		expect(wrongUnit).toContain("No price yet.");
	});

	test("prices a video model per second (epic 11)", () => {
		const html = wrap(
			<ul>
				<ModelRow
					model={model({
						capability: "video",
						price: {
							currency: "USD",
							input_micros_per_mtok: 0,
							output_micros_per_mtok: 0,
							unit: "second",
							unit_micros: 400_000,
						},
						price_source: "user",
					})}
					onPrice={() => Promise.resolve()}
				/>
			</ul>,
		);
		expect(html).toContain("Per second of video: $0.40");
	});
});

// Epic 12 (SDD-016 section 12): a provider that can be signed in to has the button, and a connection made
// by a sign-in shows its state, which the service computed. The account is text the provider wrote.
describe("the sign-in of a provider", () => {
	const signInMessages = {
		...messages,
		"ui.providers.signin_title": "Or sign in, with no key to copy",
		"ui.providers.signin.openai": "Sign in with ChatGPT",
		"ui.providers.signin.generic": "Sign in to {provider}",
		"ui.providers.signin_hint.openai": "Uses your ChatGPT plan.",
		"ui.providers.signin_hint.generic": "You sign in on the provider's page.",
		"ui.providers.signin_ready": "Signed in",
		"ui.providers.signin_needs": "Needs sign-in",
		"ui.providers.signin_needs_help": "Nothing was deleted: sign in again.",
		"ui.providers.signin_again": "Sign in again",
		"ui.session.person_only.local": "Only a person in the app can do this.",
	};
	const withSignIn: ProviderView = {
		...provider,
		credential_kinds: ["api_key", "oauth"],
	};
	const render = (node: React.ReactNode): string =>
		renderToString(
			<I18nProvider messages={signInMessages} locale="en" locales={["en"]}>
				{node}
			</I18nProvider>,
		);

	test("the button is there only for a provider with the sign-in credential kind", () => {
		const base = {
			connections: [],
			cost: null,
			onChanged: () => undefined,
		};
		expect(
			render(<ProviderCards providers={[provider]} {...base} />),
		).not.toContain("Sign in with ChatGPT");
		const html = render(<ProviderCards providers={[withSignIn]} {...base} />);
		expect(html).toContain("Sign in with ChatGPT");
		expect(html).toContain('data-provider-signin="openai"');
		expect(html).toContain("Uses your ChatGPT plan.");
	});

	test("a provider with no text of its own gets the generic sign-in text", () => {
		const html = render(
			<ProviderCards
				providers={[{ ...withSignIn, id: "other", name: "Other" }]}
				connections={[]}
				cost={null}
				onChanged={() => undefined}
			/>,
		);
		expect(html).toContain("Sign in to Other");
	});

	test("a ready connection shows who it is for, as text, and one that needs a sign-in says so", () => {
		const ready = render(
			<ProviderCards
				providers={[withSignIn]}
				connections={[connection]}
				signIns={[
					{
						connection_id: "con_1",
						provider: "openai",
						label: "ChatGPT",
						account: PAYLOAD,
						state: "ready",
					},
				]}
				cost={null}
				onChanged={() => undefined}
			/>,
		);
		expect(ready).toContain('data-signin-state="ready"');
		expect(ready).toContain("Signed in");
		expect(ready).toContain("&lt;img src=x onerror=window.__pwned=1&gt;");
		expect(ready).not.toContain("<img");
		expect(ready).not.toContain('role="alert"');

		const needs = render(
			<ProviderCards
				providers={[withSignIn]}
				connections={[connection]}
				signIns={[
					{
						connection_id: "con_1",
						provider: "openai",
						label: "ChatGPT",
						state: "needs_sign_in",
					},
				]}
				cost={null}
				onChanged={() => undefined}
			/>,
		);
		expect(needs).toContain('data-signin-state="needs_sign_in"');
		expect(needs).toContain("Needs sign-in");
		expect(needs).toContain("Nothing was deleted: sign in again.");
		expect(needs).toContain('role="alert"');
		expect(needs).toContain("Sign in again");
	});

	test("a connection with a key has no sign-in state and no sign-in again", () => {
		const html = render(
			<ProviderCards
				providers={[withSignIn]}
				connections={[connection]}
				signIns={[]}
				cost={null}
				onChanged={() => undefined}
			/>,
		);
		expect(html).not.toContain("data-signin-state");
		expect(html).not.toContain("Sign in again");
	});

	describe("in a session that is not a person's (VV-331)", () => {
		const cards = (privileged: boolean): string =>
			render(
				<SessionProvider session={{ privileged, mode: "local" }}>
					<ProviderCards
						providers={[withSignIn]}
						connections={[connection]}
						signIns={[
							{
								connection_id: "con_1",
								provider: "openai",
								label: "ChatGPT",
								state: "needs_sign_in",
							},
						]}
						cost={null}
						onChanged={() => undefined}
					/>
				</SessionProvider>,
			);
		const buttonWith = (html: string, label: string): string =>
			(html.match(/<button[^>]*>[\s\S]*?<\/button>/g) ?? [])
				.find((button) => button.includes(label))
				?.split(">")[0] ?? "";

		test("both sign-ins are disabled and described by the reason; the key form and the check are not", () => {
			const html = cards(false);
			const first = buttonWith(html, "Sign in with ChatGPT");
			const again = buttonWith(html, "Sign in again");
			expect(first).toContain('disabled=""');
			expect(first).toContain('aria-describedby="signin-person-only-openai"');
			expect(again).toContain('disabled=""');
			expect(again).toContain('aria-describedby="signin-person-only-con_1"');
			expect(html).toContain('id="signin-person-only-openai"');
			expect(html).toContain('id="signin-person-only-con_1"');
			expect(buttonWith(html, "Check the key")).not.toContain('disabled=""');
		});

		test("a person has both, and no reason", () => {
			const html = cards(true);
			expect(buttonWith(html, "Sign in with ChatGPT")).not.toContain(
				'disabled=""',
			);
			expect(buttonWith(html, "Sign in again")).not.toContain('disabled=""');
			expect(html).not.toContain("person-only");
		});
	});
});

// Epic 109: the cards of the providers that make images, video and voice.
describe("the cards of the native media providers", () => {
	const higgsfield: ProviderView = {
		id: "higgsfield",
		name: "Higgsfield",
		capabilities: ["image", "video"],
		credential_kinds: ["api_key"],
		default_endpoint: "https://api.higgsfield.ai",
		docs_url: "https://console.higgsfield.ai",
		connections: [],
	};
	const fal: ProviderView = {
		...higgsfield,
		id: "fal",
		name: "fal.ai",
		default_endpoint: "https://queue.fal.run",
		media_hosts: ["v3.fal.media", "fal.media"],
	};

	function html(providers: ProviderView[]): string {
		return wrap(
			<ProviderCards
				providers={providers}
				connections={[]}
				cost={null}
				onChanged={() => undefined}
			/>,
		);
	}

	test("a filter by what a provider makes, with every kind and All, and every card showing at first", () => {
		const out = html([provider, higgsfield]);
		for (const kind of ["all", "text", "image", "video", "voice"]) {
			expect(out).toContain(`data-provider-filter="${kind}"`);
		}
		expect(out).toContain('data-provider="openai"');
		expect(out).toContain('data-provider="higgsfield"');
		expect(out).toContain('aria-pressed="true"');
	});

	test("each card has a neutral badge and the capabilities of the provider", () => {
		const out = html([higgsfield]);
		expect(out).toContain('data-capability="image"');
		expect(out).toContain('data-capability="video"');
		expect(out).not.toContain('data-capability="text"');
		// The badge is the first letters of the name: no logo is drawn.
		expect(out).toMatch(/aria-hidden="true"[^>]*>Hi</);
	});

	test("a provider that makes media has the hosts field, filled with the hosts its documentation names", () => {
		const out = form(fal);
		expect(out).toContain('id="provider-hosts-fal"');
		expect(out).toContain('value="v3.fal.media, fal.media"');
		expect(form(provider)).not.toContain("provider-hosts-openai");
	});

	test("Higgsfield says what to paste as its key", () => {
		expect(form(higgsfield)).toContain("Paste id:secret.");
		expect(form(fal)).toContain("Stored encrypted.");
	});
});

test("the test of a connection says the destination answered only when it was asked", () => {
	const t = (key: string, params?: Record<string, string>) =>
		`${key} ${params?.status ?? ""}`.trim();
	expect(testResultText(t, { ok: true, status: 200 })).toBe(
		"ui.connections.test_ok 200",
	);
	expect(testResultText(t, { ok: false, status: 401 })).toBe(
		"ui.connections.test_failed 401",
	);
	expect(testResultText(t, { ok: false, status: 0 })).toBe(
		"ui.connections.test_failed 0",
	);
	expect(testResultText(t, { ok: true, status: 0 })).toBe(
		"ui.connections.test_not_checked",
	);
});

const chatMessages = {
	"ui.providers.chat.title": "Use in chat",
	"ui.providers.chat.intro": "Opening the chat starts nothing.",
	"ui.providers.chat.offered": "Connections that can run a chat",
	"ui.providers.chat.none": "No connection can run a chat yet.",
	"ui.providers.chat.none_network":
		"A server on a network runs no provider chat.",
	"ui.session.person_only.local": "Only a person in the app can do this.",
	"ui.providers.chat.refused": "Not offered for a chat",
	"ui.providers.chat.open": "Open the chat",
	"ui.agent_failure.sign_in_not_supported":
		"Sign in with ChatGPT cannot run a chat with Stuarty's tools.",
	"ui.agent_failure.local_only":
		"A chat on a connected provider is offered only when Stuarty runs on your own machine.",
};

function chatCard(
	providers: ProviderView[],
	open?: (connectionId: string) => void,
	session: { privileged: boolean; mode: "local" | "network" } = {
		privileged: true,
		mode: "local",
	},
): string {
	return renderToString(
		<I18nProvider messages={chatMessages} locale="en" locales={["en"]}>
			<SessionProvider session={session}>
				<ChatCard providers={providers} onOpenChat={open} />
			</SessionProvider>
		</I18nProvider>,
	);
}

// SDD-017 section 14: the card lists what the service says a chat may use, by label, and the reason it gives for
// the rest; the label is text a person typed and is never markup.
describe("the card that uses a connection in chat", () => {
	test("lists the connections the service offers, by label and provider, and the button that opens the chat", () => {
		const html = chatCard(
			[
				{
					...provider,
					chat_connections: [{ id: "con_1", label: "Work key" }],
				},
			],
			() => undefined,
		);
		expect(html).toContain("Use in chat");
		expect(html).toContain("Work key");
		expect(html).toContain("OpenAI");
		expect(html).toContain('data-testid="connections-open-chat"');
		expect(html).not.toContain("connections-chat-none");
		expect(html).not.toContain("connections-chat-refused");
	});

	test("says why a connection is refused, with the sentence of the reason the service gave", () => {
		const html = chatCard(
			[
				{
					...provider,
					chat_refused: [
						{ id: "con_9", label: "Plan", reason: "sign_in_not_supported" },
					],
				},
			],
			() => undefined,
		);
		expect(html).toContain("Not offered for a chat");
		expect(html).toContain("Plan");
		expect(html).toContain(
			"Sign in with ChatGPT cannot run a chat with Stuarty&#x27;s tools.",
		);
		expect(html).toContain("connections-chat-none");
		// With nothing to run a chat over there is nothing to open it for.
		expect(html).not.toContain("connections-open-chat");
	});

	test("a server on a network offers none and says it is for your own machine", () => {
		const html = chatCard([
			{
				...provider,
				chat_refused: [{ id: "con_1", label: "Key", reason: "local_only" }],
			},
		]);
		expect(html).toContain("only when Stuarty runs on your own machine");
		expect(html).not.toContain("connections-open-chat");
	});

	test("each connection has its own button, named by the connection it opens", () => {
		const html = chatCard(
			[
				{
					...provider,
					chat_connections: [
						{ id: "con_1", label: "Work key" },
						{ id: "con_2", label: "Home key" },
					],
				},
			],
			() => undefined,
		);
		expect(html.match(/data-testid="connections-open-chat"/g)).toHaveLength(2);
		// The accent is for the one primary action of the page, which is not in this card (design system 4.2).
		expect(html).not.toContain("bg-accent ");
		for (const id of ["con_1", "con_2"]) {
			expect(html).toContain(
				`aria-labelledby="chat-open-${id} chat-connection-${id}"`,
			);
		}
		expect(html).not.toContain("disabled=");
	});

	test("a session that is not a person's sees the buttons off, with the reason", () => {
		const html = chatCard(
			[{ ...provider, chat_connections: [{ id: "con_1", label: "Key" }] }],
			() => undefined,
			{ privileged: false, mode: "local" },
		);
		expect(html).toContain("disabled=");
		expect(html).toContain('aria-describedby="chat-open-person-only"');
		expect(html).toContain('id="chat-open-person-only"');
	});

	test("a server on a network with no connection suggests nothing to connect", () => {
		const html = chatCard([provider], () => undefined, {
			privileged: true,
			mode: "network",
		});
		expect(html).toContain("A server on a network runs no provider chat.");
		expect(html).not.toContain("No connection can run a chat yet.");
	});

	test("the label of a connection is text, never markup", () => {
		const html = chatCard(
			[
				{
					...provider,
					chat_connections: [{ id: "con_1", label: PAYLOAD }],
					chat_refused: [{ id: "con_2", label: PAYLOAD, reason: "local_only" }],
				},
			],
			() => undefined,
		);
		expect(html).toContain("&lt;img src=x onerror=window.__pwned=1&gt;");
		expect(html).not.toContain("<img");
	});

	test("shows nothing where no chat can be opened and nothing is known", () => {
		expect(chatCard([provider])).toBe("");
	});
});
