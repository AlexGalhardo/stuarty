import { renderToString } from "react-dom/server";
import { describe, expect, test } from "vitest";

import { I18nProvider } from "@/lib/i18n";
import { messages } from "../../shell/testSupport";
import ProviderChatSetup from "./ProviderChatSetup";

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

describe("the provider chat setup", () => {
	test("asks for a connection and a model and never for a program", () => {
		const html = draw();
		expect(html).toContain("Chat with a connected provider");
		expect(html).not.toContain("chat-profile-command");
	});

	test("says that a ChatGPT sign-in cannot run a chat", () => {
		expect(draw()).toContain("cannot run a chat with Stuarty");
	});
});
