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

	test("an added take opens in the editor of its timeline and has no Delete, and a discarded one is not listed", () => {
		state.flow = flowOf(browserView, {
			recent: [
				rec({
					recording_id: "rec_0000000001",
					review: "added",
					timeline_id: "prj_0000000777",
				}),
				rec({ recording_id: "rec_0000000002", state: "cancelled" }),
			],
		});
		const html = draw();
		expect(html).toContain('href="/editor/prj_0000000777"');
		expect(html).not.toContain(en.ui.editor.record.delete);
		expect(html.match(/data-record-take=/g)).toHaveLength(1);
	});

	test("the countdown says nothing is recorded yet and can be cancelled", () => {
		state.flow = flowOf(browserView, { countdown: 2, busy: true });
		const html = draw();
		expect(html).toContain('data-record-countdown="2"');
		expect(html).toContain("The recording starts in 2.");
		expect(html).toMatch(/<button[^>]*disabled=""[^>]*data-record-start/);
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

	test("a native capture that runs shows the clock, the levels, the limits and the marks the service reports", () => {
		const GIB = 1024 ** 3;
		state.flow = flowOf({
			step: "recording",
			recording: rec({
				state: "recording",
				source: { kind: "display" },
				duration_ms: 42_000,
				tracks: [
					{
						kind: "screen",
						start_ms: 0,
						duration_ms: 0,
						bytes: 0,
					},
					{
						kind: "microphone",
						start_ms: 0,
						duration_ms: 0,
						bytes: 0,
					},
					{ kind: "system", start_ms: 0, duration_ms: 0, bytes: 0 },
				],
				levels: { microphone: 420, system: 15 },
				limits: {
					max_seconds: 14_490,
					max_bytes: 2 * GIB,
					min_free_bytes: 1,
					free_bytes: 212 * GIB,
				},
				marks: [
					{
						n: 1,
						kind: "good",
						at_ms: 8_000,
						actor: "local:ui",
						created_at: "2026-11-24T00:00:00Z",
					},
					{
						n: 2,
						kind: "mistake",
						at_ms: 27_000,
						actor: "agent",
						created_at: "2026-11-24T00:00:00Z",
					},
				],
			}),
		});
		const html = draw();
		expect(html).toContain("data-record-studio-live");
		expect(html).toMatch(/data-record-clock[^>]*>0:42</);
		expect(html).toContain('data-record-meter="microphone"');
		expect(html).toContain('data-record-meter="system"');
		expect(html).toContain("212.0 GB");
		expect(html).toContain("4 h 1 min 30 s");
		expect(html).toContain(
			"You are recording a screen, the microphone, the system sound.",
		);
		expect(html).toContain('data-record-band="recording"');
		expect(html).toContain("Take 1");
		expect(html).toContain("Mistake 2");
		expect(html).toContain("0:27");
		expect(html).toContain('data-record-stop=""');
		expect(html).not.toContain(en.ui.record.style);
	});

	test("a browser capture that runs shows the recorder clock and says when there is no level to draw", () => {
		state.flow = flowOf({
			step: "browser_live",
			state: {
				recordingId: "rec_0123456789",
				elapsedMs: 42_000,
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
				phase: "paused",
			},
		});
		const html = draw();
		expect(html).toMatch(/data-record-clock[^>]*>0:42</);
		expect(html).toContain('data-record-browser-live="paused"');
		expect(html).toContain(en.ui.record.no_levels);
		expect(html).not.toContain("data-record-meter=");
		expect(html).toContain('data-record-mark="good"');
		// a paused take takes marks too: the service allows them while it runs or is paused
		expect(html).not.toMatch(/<button[^>]*disabled=""[^>]*data-record-mark/);
	});

	test("the setup says what this system lets Stuarty record, from what the service and the browser report", () => {
		state.flow = flowOf({
			step: "pick",
			sources: {
				displays: [{ id: "d1", name: "Display 1", width: 1920, height: 1080 }],
				windows: [{ id: "w1", name: "Notes", width: 800, height: 600 }],
				microphones: [{ id: "m1", name: "Mic", default: true }],
				cameras: [],
				system_audio: false,
			},
			kept: [],
		});
		let html = draw();
		expect(html).toContain('data-record-fact="screen"');
		expect(html).toContain("Screens: 1. Windows: 1.");
		expect(html).toContain("Found: 1");
		expect(html).toContain('data-record-fact="clicks"');
		expect(html).toContain(en.ui.record.native_levels);

		state.flow = flowOf(browserView);
		html = draw();
		expect(html).toContain('data-record-fact="format"');
		expect(html).toContain("video/webm;codecs=vp9,opus");
		expect(html).toContain(en.ui.record.facts.web_clicks);
		expect(html).toContain(en.ui.record.mic_test);
		expect(html).toContain(en.ui.record.web_title);
		expect(html).toContain("data-record-web-notes");
		expect(html).toContain(en.ui.record.facts_no_clicks);
		for (const surface of Object.values(en.ui.record.surfaces)) {
			expect(html).toContain(surface);
		}
		// the camera is off, so it is not asked for and has no preview
		expect(html).not.toContain(en.ui.record.camera_preview);
		expect(html).toMatch(
			/data-record-fact="clicks".*?Not available.*?Not recorded in a browser/,
		);
	});

	test("on a page that is not a secure context the facts give the reason and recording stays off", () => {
		state.flow = flowOf({
			step: "browser",
			capability: { ok: false, reason: "insecure_context" },
			kept: [],
		});
		const html = draw();
		expect(html).toContain("HTTPS or on localhost");
		expect(html).toContain('data-record-fact="screen"');
		expect(html).not.toContain(en.ui.record.mic_test);
	});

	test("an agent's prepared plan starts nothing: the person presses Start, and the rules are said", () => {
		const start = vi.fn(async () => {});
		const startPrepared = vi.fn(async () => {});
		const startBrowser = vi.fn(async () => {});
		state.flow = flowOf(
			{
				step: "pick",
				sources: {
					displays: [
						{ id: "d1", name: "Display 1", width: 1920, height: 1080 },
					],
					windows: [],
					microphones: [],
					cameras: [],
					system_audio: true,
				},
				kept: [],
				prepared: [
					rec({
						recording_id: "rec_0000000009",
						state: "prepared",
						actor: "agent:claude",
						source: { kind: "display" },
						plan: { source_id: "d1", fps: 30, notes: "Speak slowly" },
					}),
				],
			},
			{ start, startPrepared, startBrowser },
		);
		const html = draw();
		expect(html).toContain('data-record-prepared-start="rec_0000000009"');
		expect(html).toContain("Speak slowly");
		expect(html).toContain(en.ui.record.who_start);
		expect(start).not.toHaveBeenCalled();
		expect(startPrepared).not.toHaveBeenCalled();
		expect(startBrowser).not.toHaveBeenCalled();
	});

	test("the review of a take says where it goes and what it holds", () => {
		state.flow = flowOf({
			step: "review",
			recording: rec({
				state: "ready",
				review: "pending",
				project: { name: "Screen recording", standalone: true },
				duration_ms: 134_000,
				tracks: [
					{ kind: "screen", start_ms: 0, duration_ms: 1, bytes: 1 },
					{ kind: "camera", start_ms: 0, duration_ms: 1, bytes: 1 },
				],
				marks: [
					{
						n: 1,
						kind: "good",
						at_ms: 1,
						actor: "x",
						created_at: "2026-11-24T00:00:00Z",
					},
				],
			}),
		});
		const html = draw();
		expect(html).toContain("data-record-review-facts");
		expect(html).toContain(en.ui.record.standalone);
		expect(html).toContain("2:14");
		expect(html).toContain("Screen, Webcam");
		expect(html).toContain('data-record-add=""');
	});

	// nothing has answered here yet, so the list of projects is still loading in each of these
	describe("the project of a take is the one the service names", () => {
		const addButton = (html: string): string =>
			html.match(/<button[^>]*data-record-add=""[^>]*>/)?.[0] ?? "";
		const inProject = {
			project_id: "prj_0000000055",
			project: { name: "Launch video", standalone: false },
		};

		test("a real project is named in the review while the list loads", () => {
			state.flow = flowOf({
				step: "review",
				recording: rec({ review: "pending", ...inProject }),
			});
			const html = draw();
			expect(html).toContain("Launch video");
			expect(html).not.toContain(en.ui.record.standalone);
			expect(html).toContain(en.ui.record.review_confirm);
			expect(addButton(html)).not.toBe("");
			expect(addButton(html)).not.toContain('disabled=""');
		});

		test.each(["en", "pt-BR"] as const)(
			"a project the service could not read is never a session, and cannot be confirmed (%s)",
			(locale) => {
				state.flow = flowOf({
					step: "review",
					recording: rec({ review: "pending", project_id: "prj_0000000055" }),
				});
				const html = draw(locale);
				const text = (locale === "en" ? en : ptBR).ui.record;
				expect(html).not.toContain(text.standalone);
				expect(html).toContain("prj_0000000055");
				expect(html).toContain("data-record-check-again");
				expect(addButton(html)).toContain('disabled=""');
			},
		);

		test("the recent takes, the kept ones and the title of a capture name it too", () => {
			const take = rec({ recording_id: "rec_0000000001", ...inProject });
			state.flow = flowOf(browserView, { recent: [take] });
			expect(draw().split("data-record-take=")[1]).toContain("Launch video");

			state.flow = flowOf({
				...browserView,
				kept: [
					{ ...take, review: "dismissed" },
					rec({ recording_id: "rec_0000000002", review: "dismissed" }),
				],
			});
			const kept = draw().split("data-record-kept-item=");
			expect(kept[1]).toContain("Launch video");
			expect(kept[1]).not.toMatch(
				/<button[^>]*disabled=""[^>]*data-record-kept-add/,
			);
			// the second one has no project the page can show
			expect(kept[2]).toMatch(
				/<button[^>]*disabled=""[^>]*data-record-kept-add/,
			);

			state.flow = flowOf({
				step: "recording",
				recording: { ...take, state: "recording" },
			});
			expect(draw()).toContain("Recording: Launch video");
		});

		test("a prepared plan says where its take goes before Start", () => {
			const plan = { source_id: "d1", fps: 30 };
			state.flow = flowOf({
				step: "pick",
				sources: {
					displays: [
						{ id: "d1", name: "Display 1", width: 1920, height: 1080 },
					],
					windows: [],
					microphones: [],
					cameras: [],
					system_audio: true,
				},
				kept: [],
				prepared: [
					rec({
						recording_id: "rec_0000000009",
						state: "prepared",
						plan,
						...inProject,
					}),
					rec({ recording_id: "rec_0000000010", state: "prepared", plan }),
				],
			});
			const plans = draw().split("data-record-prepared-item=");
			expect(plans[1]).toContain("Launch video");
			expect(plans[1]).not.toMatch(
				/<button[^>]*disabled=""[^>]*data-record-prepared-start/,
			);
			expect(plans[2]).toMatch(
				/<button[^>]*disabled=""[^>]*data-record-prepared-start/,
			);
		});

		test("a proposal of cuts says which project it would change", () => {
			state.flow = flowOf({
				...browserView,
				proposals: [
					rec({
						review: "added",
						...inProject,
						proposals: [
							{
								proposal_id: "prp_0000000001",
								state: "pending",
								actor: "agent:claude",
								created_at: "2026-11-24T00:00:00Z",
								ranges: [{ from_ms: 0, to_ms: 500, reason: "Silence" }],
							},
						],
					}),
				],
			});
			expect(draw().split("data-record-proposal=")[1]).toContain(
				"Launch video",
			);
		});

		test("markup in the name of a project is shown as text", () => {
			state.flow = flowOf({
				step: "review",
				recording: rec({
					review: "pending",
					project: { name: "<b>Launch</b>", standalone: false },
				}),
			});
			const html = draw();
			expect(html).toContain("&lt;b&gt;Launch&lt;/b&gt;");
			expect(html).not.toContain("<b>Launch</b>");
		});
	});

	test("the layout is chosen from tiles, one radio each", () => {
		const html = draw();
		expect(html.match(/name="record-layout"/g)).toHaveLength(4);
		expect(html).toContain('role="radiogroup"');
	});

	test("the page renders in Brazilian Portuguese", () => {
		const html = draw("pt-BR");
		expect(html).toContain(ptBR.ui.record.title);
		expect(html).toContain(ptBR.ui.record.recent);
	});
});
