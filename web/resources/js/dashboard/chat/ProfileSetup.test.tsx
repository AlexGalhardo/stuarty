import { renderToString } from "react-dom/server";
import { describe, expect, test } from "vitest";

import { I18nProvider } from "@/lib/i18n";
import { SessionProvider } from "@/lib/session";
import en from "../../../lang/en.json";
import type { AgentProfileListResult } from "../../editor/api/types";
import ProfileSetup from "./ProfileSetup";

function flat(
	tree: Record<string, unknown>,
	prefix: string,
	out: Record<string, string> = {},
): Record<string, string> {
	for (const [key, value] of Object.entries(tree)) {
		if (typeof value === "string") out[`${prefix}${key}`] = value;
		else flat(value as Record<string, unknown>, `${prefix}${key}.`, out);
	}
	return out;
}
const messages = flat(en.ui, "ui.");

const suggestion = {
	name: "opencode",
	title: "OpenCode",
	executables: ["opencode"],
	args: ["acp"],
	install: "Install OpenCode, then sign in to it the way you always do.",
	found: true,
	found_path: "/usr/bin/opencode",
};

function draw(
	result: Partial<AgentProfileListResult>,
	privileged = true,
): string {
	return renderToString(
		<I18nProvider messages={messages} locale="en" locales={["en", "pt-BR"]}>
			<SessionProvider session={{ privileged, mode: "local" }}>
				<ProfileSetup
					profiles={{
						profiles: [],
						suggestions: [suggestion],
						can_write: false,
						available: true,
						...result,
					}}
					busy={false}
					failure={null}
					onSave={async () => true}
					onSaveProvider={async () => true}
					listProviders={async () => ({ providers: [], prices: [] })}
					listModels={async (id: string) => ({
						connection_id: id,
						provider: "",
						models: [],
						fetched_at: "",
						cached: false,
					})}
					onRemove={() => {}}
				/>
			</SessionProvider>
		</I18nProvider>,
	);
}

describe("ProfileSetup", () => {
	test("with no agent it says which agents it knows and how to connect one", () => {
		const html = draw({ can_write: true });
		expect(html).toContain("No agent connected");
		expect(html).toContain("OpenCode");
		expect(html).toContain("Found on this machine");
		expect(html).toContain("never installs an agent");
		expect(html).toContain('data-testid="chat-profile-form"');
	});

	test("shows the full command of a profile, as text", () => {
		const html = draw({
			can_write: true,
			profiles: [
				{
					name: "mine",
					command: "C:\\Program Files\\Agent\\agent.exe",
					args: ["--mode", "<b>x</b>"],
					created_by: "local:ui",
					created_at: "2026-11-19T12:00:00Z",
					updated_at: "2026-11-19T12:00:00Z",
				},
			],
		});
		expect(html).toContain("Program Files");
		expect(html).toContain("&lt;b&gt;x&lt;/b&gt;");
		expect(html).not.toContain("<b>x</b>");
	});

	test("a person who may not write a profile is sent to the administrator", () => {
		const html = draw({ can_write: false }, true);
		expect(html).toContain("Ask the administrator");
		expect(html).not.toContain('data-testid="chat-profile-form"');
	});

	test("a session that is not a person's is told where to do it, not sent to an administrator (VV-331)", () => {
		const html = draw({ can_write: false }, false);
		expect(html).toContain("Only a person in the Stuarty desktop app");
		expect(html).not.toContain("Ask the administrator");
		expect(html).not.toContain('data-testid="chat-profile-form"');
	});

	test("says when this process cannot run an agent", () => {
		expect(draw({ available: false })).toContain("cannot run an agent");
	});

	test("each state has a word: connected, found, not found, and the program that runs with your access", () => {
		const html = draw({
			can_write: true,
			suggestions: [suggestion, { ...suggestion, name: "other", found: false }],
			profiles: [
				{
					name: "mine",
					command: "agent",
					args: [],
					created_by: "local:ui",
					created_at: "2026-11-19T12:00:00Z",
					updated_at: "2026-11-19T12:00:00Z",
				},
			],
		});
		expect(html).toContain("Connected");
		expect(html).toContain("Found on this machine");
		expect(html).toContain("Not found on this machine");
		expect(html).toContain("This program runs with your access");
	});

	test("an agent name with markup is drawn as text", () => {
		const html = draw({
			profiles: [
				{
					name: "<img src=x onerror=1>",
					command: "",
					args: [],
					created_by: "local:ui",
					created_at: "2026-11-19T12:00:00Z",
					updated_at: "2026-11-19T12:00:00Z",
				},
			],
		});
		expect(html).not.toContain("<img");
	});
});

// Epic 107: the provider chat is the first way to connect, and the local agents, with their program and arguments,
// are inside a collapsed part (acceptance criterion 1).
describe("the order of the setup", () => {
	test("the provider chat comes first and the local agents are collapsed", () => {
		const html = draw({ can_write: true });
		const provider = html.indexOf('data-testid="chat-provider-setup"');
		const local = html.indexOf('data-testid="chat-local-advanced"');
		expect(provider).toBeGreaterThan(-1);
		expect(local).toBeGreaterThan(provider);
		expect(html.slice(local - 1, local + 60)).not.toContain(" open");
	});
});
