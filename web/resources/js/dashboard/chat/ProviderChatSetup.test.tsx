import { renderToString } from "react-dom/server";
import { describe, expect, test } from "vitest";

import { I18nProvider } from "@/lib/i18n";
import { messages } from "../../shell/testSupport";
import ProviderChatSetup, {
	chatChoices,
	ModelsStatus,
} from "./ProviderChatSetup";

function draw(): string {
	return renderToString(
		<I18nProvider messages={messages} locale="en" locales={["en", "pt-BR"]}>
			<ProviderChatSetup
				busy={false}
				failure={null}
				listProviders={async () => ({ providers: [], prices: [] })}
				listModels={async (id) => ({
					connection_id: id,
					provider: "",
					models: [],
					fetched_at: "",
					cached: false,
				})}
				onSave={async () => true}
			/>
		</I18nProvider>,
	);
}

describe("the read of the models", () => {
	const status = (reading: boolean, failed: boolean): string =>
		renderToString(
			<I18nProvider messages={messages} locale="en" locales={["en", "pt-BR"]}>
				<ModelsStatus reading={reading} failed={failed} />
			</I18nProvider>,
		);

	test("a wait is a skeleton and a sentence, a failure is announced, and otherwise nothing is drawn", () => {
		const wait = status(true, false);
		expect(wait).toContain('data-slot="loading-state"');
		expect(wait).toContain('role="status"');

		const failed = status(false, true);
		expect(failed).toContain('role="alert"');
		expect(failed).toContain(
			"The models of this connection could not be read.",
		);

		expect(status(false, false)).toBe("");
	});
});

describe("the provider chat setup", () => {
	test("asks for a connection and a model and never for a program", () => {
		const html = draw();
		expect(html).toContain("Chat with a connected provider");
		expect(html).not.toContain("chat-profile-command");
	});

	test("shows the sign-in first and the API key second, on the Connections page", () => {
		const html = draw();
		const signIn = html.indexOf("Sign in with OpenRouter");
		expect(signIn).toBeGreaterThan(-1);
		expect(html.indexOf("Or use an API key")).toBeGreaterThan(signIn);
		expect(html.match(/href="\/connections"/g)).toHaveLength(2);
	});

	test("offers only the connections the service says a chat may use", () => {
		const provider = {
			id: "openai",
			name: "OpenAI",
			capabilities: ["text", "chat"],
			credential_kinds: ["api_key", "oauth"],
			default_endpoint: "",
			docs_url: "",
			connections: ["con_signin", "con_key"],
		};
		expect(
			chatChoices({
				providers: [
					{
						...provider,
						chat_connections: [{ id: "con_key", label: "Work" }],
					},
					provider,
				],
				prices: [],
			}),
		).toEqual([{ connectionId: "con_key", text: "Work · OpenAI" }]);
	});

	test("names a connection by its label, with the id only when two read the same", () => {
		const provider = {
			id: "openai",
			name: "OpenAI",
			capabilities: ["chat"],
			credential_kinds: ["api_key"],
			default_endpoint: "",
			docs_url: "",
			connections: [],
			chat_connections: [
				{ id: "con_a", label: "Main" },
				{ id: "con_b", label: "Main" },
				{ id: "con_c", label: "Other" },
			],
		};
		expect(
			chatChoices({ providers: [provider], prices: [] }).map((c) => c.text),
		).toEqual([
			"Main · OpenAI · con_a",
			"Main · OpenAI · con_b",
			"Other · OpenAI",
		]);
	});

	test("says that a ChatGPT sign-in cannot run a chat", () => {
		expect(draw()).toContain("cannot run a chat with Stuarty");
	});
});
