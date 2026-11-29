import { renderToString } from "react-dom/server";
import { beforeEach, describe, expect, test, vi } from "vitest";

import { I18nProvider } from "@/lib/i18n";
import en from "../../../lang/en.json";
import ptBR from "../../../lang/pt-BR.json";
import type { Recording } from "../../editor/api/types";
import type { RecordView } from "../../editor/record/recordFlow";
import type { RecordFlow } from "../../editor/record/useRecordFlow";

vi.mock("@inertiajs/react", () => ({
	Head: () => null,
	Link: ({ children, href }: { children: unknown; href: string }) => (
		<a href={href}>{children as string}</a>
	),
	usePage: () => ({ props: {}, url: "/record" }),
}));

const state: { flow: RecordFlow } = {
	flow: undefined as unknown as RecordFlow,
};
vi.mock("../../editor/record/useRecordFlow", () => ({
	useRecordFlow: () => state.flow,
}));

import Index from "./Index";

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

const rec = (over: Partial<Recording>): Recording => ({
	recording_id: "rec_0123456789",
	project_id: "prj_0123456789",
	state: "ready",
	source: { kind: "browser" },
	fps: 30,
	duration_ms: 65_000,
	frames: 0,
	dropped: 0,
	bytes: 0,
	actor: "local:ui",
	created_at: "2026-11-24T00:00:00Z",
	text: "",
	...over,
});

function flowOf(view: RecordView, over: Partial<RecordFlow> = {}): RecordFlow {
	return {
		view,
		failure: null,
		busy: false,
		placed: false,
		notice: null,
		recent: [],
		startPrepared: async () => {},
		decide: async () => {},
		start: async () => {},
		startBrowser: async () => {},
		stopBrowser: async () => {},
		stop: async () => {},
		pause: async () => {},
		resume: async () => {},
		confirm: async () => {},
		dismiss: async () => {},
		remove: async () => {},
		place: async () => {},
		reset: () => {},
		...over,
	};
}

const browserView: RecordView = {
	step: "browser",
	capability: {
		ok: true,
		mimeType: "video/webm;codecs=vp9,opus",
		container: "webm",
		label: "vp9",
		camera: true,
		microphone: true,
	},
	kept: [],
};

function draw(locale: "en" | "pt-BR" = "en"): string {
	const messages = flat((locale === "en" ? en : ptBR).ui, "ui.");
	return renderToString(
		<I18nProvider messages={messages} locale={locale} locales={["en", "pt-BR"]}>
			<Index />
		</I18nProvider>,
	);
}

describe("the record page", () => {
	beforeEach(() => {
		state.flow = flowOf(browserView);
	});

	test("setup with no desktop helper falls back to browser capture and says so", () => {
		const html = draw();
		expect(html).toContain("Record screen");
		expect(html).toContain('data-record-step="browser"');
		expect(html).toContain('data-record-start=""');
		expect(html).toContain(en.ui.record.browser);
		expect(html).not.toContain(en.ui.record.native);
		expect(html).toContain(en.ui.record.style);
		expect(html).toContain(en.ui.editor.teleprompter.title);
	});

	test("setup with the desktop helper lists the sources and says native capture is active", () => {
		state.flow = flowOf({
			step: "pick",
			sources: {
				displays: [{ id: "d1", name: "Display 1", width: 1920, height: 1080 }],
				windows: [],
				microphones: [],
				cameras: [],
				system_audio: true,
			},
			kept: [],
		});
		const html = draw();
		expect(html).toContain("Display 1");
		expect(html).toContain(en.ui.record.native);
		expect(html).toContain('data-record-start=""');
	});

	test("while recording there is no setup column and no style controls", () => {
		state.flow = flowOf({
			step: "browser_live",
			state: {
				recordingId: "rec_0123456789",
				elapsedMs: 3000,
				shared: {
					screen: true,
					microphone: false,
					displayAudio: false,
					camera: false,
				},
				upload: {
					phase: "sending",
					pending: 0,
					chunks: { screen: 1, camera: 0 },
					bytes: 10,
					end: null,
				},
				stoppedBy: null,
				recording: null,
				error: null,
				phase: "recording",
			},
		});
		const html = draw();
		expect(html).not.toContain(en.ui.record.style);
		expect(html).not.toContain(en.ui.editor.teleprompter.title);
	});

	test("after the take the polish stage replaces the capture panel", () => {
		state.flow = flowOf({
			step: "added",
			recording: rec({ asset_id: "ast_0123456789" }),
		});
		const html = draw();
		expect(html).toContain('data-testid="record-polish"');
		expect(html).toContain(en.ui.record.polish);
		expect(html).not.toContain('data-record-start=""');
		expect(html).toContain("/media/ast_0123456789/proxy");
	});

	test("recent takes list each take with open and delete, and an empty state otherwise", () => {
		expect(draw()).toContain(en.ui.record.empty);
		state.flow = flowOf(browserView, {
			recent: [
				rec({ recording_id: "rec_0000000001", state: "ready" }),
				rec({ recording_id: "rec_0000000002", state: "failed" }),
				rec({ recording_id: "rec_0000000003", state: "finishing" }),
			],
			openTake: async () => {},
		});
		const html = draw();
		expect(html).not.toContain(en.ui.record.empty);
		expect(html).toContain(en.ui.record.open_take);
		expect(html).toContain(en.ui.editor.record.delete);
		expect(html.match(/<li /g)).toHaveLength(3);
		expect(html.split(en.ui.record.open_take).length - 1).toBe(1);
		expect(html.split(en.ui.editor.record.delete).length - 1).toBe(2);
	});

	test("the page renders in Brazilian Portuguese", () => {
		const html = draw("pt-BR");
		expect(html).toContain(ptBR.ui.record.title);
		expect(html).toContain(ptBR.ui.record.recent);
	});
});
