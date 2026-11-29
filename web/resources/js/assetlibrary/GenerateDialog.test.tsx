import { renderToString } from "react-dom/server";
import { describe, expect, test } from "vitest";

import { I18nProvider } from "@/lib/i18n";
import type { Transport } from "../editor/api/transport";
import type { ModelView, ProviderView } from "../editor/api/types";
import {
	anyMaker,
	choicesOf,
	firstFrames,
	libraryOf,
	ModelLimitsNote,
	ModelsLoading,
	orderedModels,
	pickOption,
} from "./GenerateDialog";

const provider = (
	id: string,
	capabilities: string[],
	connections: string[],
): ProviderView => ({
	id,
	name: id,
	capabilities,
	credential_kinds: ["api_key"],
	default_endpoint: "https://example.test/v1",
	docs_url: "https://example.test/keys",
	connections,
});

const model = (
	id: string,
	capability?: ModelView["capability"],
): ModelView => ({
	id,
	name: id,
	context_tokens: 0,
	output_tokens: 0,
	price: null,
	price_source: "none",
	...(capability === undefined ? {} : { capability }),
});

describe("the choices of the Generate dialog", () => {
	test("names a connection as the person named it and never by its id", () => {
		const providers = [
			provider("openai", ["image"], ["con_o1", "con_o2", "con_o3"]),
		];
		const labels = choicesOf(providers, "image", {
			con_o1: "openai",
			con_o2: "Work key",
		}).map((c) => c.label);
		expect(labels).toEqual(["openai 1", "openai (Work key)", "openai 2"]);
		for (const label of labels) expect(label).not.toContain("con_");
	});

	test("offers the connections of the providers that have the capability", () => {
		const providers = [
			provider("anthropic", ["text"], ["con_a"]),
			provider("openai", ["text", "image", "voice"], ["con_o1", "con_o2"]),
		];
		expect(choicesOf(providers, "image").map((c) => c.connectionId)).toEqual([
			"con_o1",
			"con_o2",
		]);
		expect(choicesOf(providers, "voice")).toHaveLength(2);
		expect(
			choicesOf([provider("anthropic", ["text"], ["con_a"])], "image"),
		).toEqual([]);
	});

	test("puts the models hinted for the capability first and keeps the rest, since a hint is not a rule", () => {
		const models = [
			model("gpt-test", "text"),
			model("tts-test", "voice"),
			model("gpt-image-test", "image"),
			model("whisper-test"),
		];
		expect(orderedModels(models, "image").map((m) => m.id)).toEqual([
			"gpt-image-test",
			"gpt-test",
			"tts-test",
			"whisper-test",
		]);
		expect(orderedModels(models, "voice")[0]?.id).toBe("tts-test");
	});

	test("offers the video tab only the connections of a provider that makes video, and puts its models first (epic 11)", () => {
		const providers = [
			provider("openai", ["text", "image", "voice"], ["con_o1"]),
			provider("clips", ["video"], ["con_c1"]),
		];
		expect(choicesOf(providers, "video").map((c) => c.connectionId)).toEqual([
			"con_c1",
		]);
		expect(
			choicesOf([provider("openai", ["text", "image"], ["con_o1"])], "video"),
		).toEqual([]);

		const models = [model("gpt-test", "text"), model("clip-1", "video")];
		expect(orderedModels(models, "video").map((m) => m.id)).toEqual([
			"clip-1",
			"gpt-test",
		]);
	});

	test("tells apart no provider that makes video from one that is not connected (epic 11)", () => {
		// No provider of the product makes video: there is nothing to connect, so no link to Connections.
		const today = [
			provider("openai", ["text", "image", "voice"], ["con_o1"]),
			provider("anthropic", ["text"], []),
		];
		expect(anyMaker(today, "video")).toBe(false);
		expect(choicesOf(today, "video")).toEqual([]);

		// A provider makes video and has no connection yet: the person is sent to connect one.
		const later = [...today, provider("clips", ["video"], [])];
		expect(anyMaker(later, "video")).toBe(true);
		expect(choicesOf(later, "video")).toEqual([]);
	});
});

describe("the library the first frame is listed from (VV-334)", () => {
	test("is the first active timeline of a production that has two, never the production id", () => {
		const items = [
			{ id: "itm_1", kind: "brief", state: "active" },
			{ id: "itm_2", kind: "timeline", state: "trashed", timeline_id: "tl_0" },
			{ id: "itm_3", kind: "timeline", state: "active", timeline_id: "tl_1" },
			{ id: "itm_4", kind: "timeline", state: "active", timeline_id: "tl_2" },
		];
		expect(libraryOf(items)).toBe("tl_1");
	});

	test("is none for a production with no timeline, whose images only the library lists", () => {
		expect(
			libraryOf([{ id: "itm_1", kind: "brief", state: "active" }]),
		).toBeNull();
	});
});

describe("the first frames of a production (VV-334)", () => {
	const timelineItem = (timeline_id: string, state = "active") => ({
		id: `pit_${timeline_id}`,
		kind: "timeline",
		title: timeline_id,
		state,
		timeline_id,
	});
	const media = (asset_id: string, extra: object = {}) => ({
		asset_id,
		kind: "image",
		state: "ready",
		trashed: false,
		...extra,
	});

	// A server of the requests the dialog makes: it answers by path and records them.
	function server(answers: Record<string, unknown>): {
		transport: Transport;
		paths: string[];
	} {
		const paths: string[] = [];
		return {
			paths,
			transport: {
				send: async ({ path }) => {
					paths.push(path);
					const body = answers[path];
					if (body === undefined) throw new Error(`unexpected ${path}`);
					return { status: 200, body };
				},
				openStream: () => ({ close: () => {} }),
			},
		};
	}

	test("with two timelines the first is named, since it has the id of the production", async () => {
		const { transport, paths } = server({
			"/projects/prj_x/describe": {
				items: [timelineItem("prj_x"), timelineItem("prj_y")],
			},
			"/projects/prj_x/media?timeline_id=prj_x": {
				assets: [
					media("ast_ready"),
					media("ast_video", { kind: "video" }),
					media("ast_busy", { state: "pending" }),
					media("ast_gone", { trashed: true }),
				],
			},
		});
		expect(await firstFrames(transport, "prj_x")).toEqual(["ast_ready"]);
		expect(paths).toContain("/projects/prj_x/media?timeline_id=prj_x");
	});

	test("with the first in the trash, the next one is the library", async () => {
		const { transport } = server({
			"/projects/prj_x/describe": {
				items: [timelineItem("prj_x", "trashed"), timelineItem("prj_y")],
			},
			"/projects/prj_y/media?timeline_id=prj_y": {
				assets: [media("ast_second")],
			},
		});
		expect(await firstFrames(transport, "prj_x")).toEqual(["ast_second"]);
	});

	test("with no timeline they come from the library, by the id each has in this production", async () => {
		const { transport, paths } = server({
			"/projects/prj_x/describe": { items: [] },
			"/assets?kind=image&project=prj_x": {
				assets: [
					{
						hash: "sha256:a",
						state: "ready",
						poster: { timeline_id: "prj_x", asset_id: "ast_here" },
					},
					{
						hash: "sha256:b",
						state: "ready",
						poster: { timeline_id: "prj_a", asset_id: "ast_of_another" },
					},
				],
			},
			"/assets/sha256%3Ab": {
				uses: [
					{
						project_id: "prj_a",
						timelines: ["prj_a"],
						asset_id: "ast_of_another",
					},
					{ project_id: "prj_x", timelines: ["prj_x"], asset_id: "ast_shared" },
				],
			},
		});
		expect(await firstFrames(transport, "prj_x")).toEqual([
			"ast_here",
			"ast_shared",
		]);
		expect(paths.some((path) => path.includes("/media"))).toBe(false);
	});

	test("with no timeline a file still importing or missing from the store is not offered", async () => {
		const { transport, paths } = server({
			"/projects/prj_x/describe": { items: [] },
			"/assets?kind=image&project=prj_x": {
				assets: [
					{
						hash: "sha256:a",
						state: "importing",
						poster: { timeline_id: "prj_x", asset_id: "ast_busy" },
					},
					{
						hash: "sha256:b",
						state: "missing",
						poster: { timeline_id: "prj_a", asset_id: "ast_gone" },
					},
					{
						hash: "sha256:c",
						state: "ready",
						poster: { timeline_id: "prj_x", asset_id: "ast_here" },
					},
				],
			},
		});
		expect(await firstFrames(transport, "prj_x")).toEqual(["ast_here"]);
		expect(paths).not.toContain("/assets/sha256%3Ab");
	});
});

const limitMessages = {
	"ui.generate.limits.loading": "Reading the models.",
	"ui.generate.limits.title": "What this model accepts",
	"ui.generate.limits.none": "No limits documented.",
	"ui.generate.limits.prompt": "Prompt: up to {chars} characters.",
	"ui.generate.limits.prompt_utf16":
		"Prompt: up to {chars} characters, emoji count double.",
	"ui.generate.limits.lengths": "Only {lengths} seconds.",
	"ui.generate.limits.frame_seconds": "An image only with {seconds} seconds.",
	"ui.generate.limits.text": "Text: up to {chars} characters.",
	"ui.generate.limits.sizes": "Sizes: {sizes}.",
	"ui.generate.limits.sizes_any": "Any size from {min} to {max}.",
	"ui.generate.limits.count": "Up to {count} per request.",
	"ui.generate.limits.seconds": "Length: {min} to {max} seconds.",
	"ui.generate.limits.aspects": "Aspect ratios: {aspects}.",
	"ui.generate.limits.frame": "Can start from an image.",
	"ui.generate.limits.no_frame": "Takes no first frame.",
	"ui.generate.limits.formats": "Formats: {formats}.",
};

function limitsOf(m: ModelView | undefined, kind: "image" | "video" | "voice") {
	return renderToString(
		<I18nProvider messages={limitMessages} locale="en" locales={["en"]}>
			<ModelLimitsNote model={m} kind={kind} />
		</I18nProvider>,
	);
}

// The limits are the service's (SDD-016 section 5.6): the dialog words what it was told and keeps no list.
describe("the limits of the chosen model", () => {
	test("an image model says its prompt, its sizes and its count as the service gave them", () => {
		const html = limitsOf(
			{
				...model("gpt-image-test", "image"),
				limits: {
					image: {
						prompt_chars: 4000,
						sizes: ["1024x1024", "1536x1024"],
						min_side: 64,
						max_side: 4096,
						max_count: 3,
					},
				},
			},
			"image",
		);
		expect(html).toContain("Prompt: up to 4000 characters.");
		expect(html).toContain("Sizes: 1024x1024, 1536x1024.");
		expect(html).toContain("Up to 3 per request.");
	});

	test("a model that takes any size says the range, not a list", () => {
		const html = limitsOf(
			{
				...model("m", "image"),
				limits: {
					image: {
						prompt_chars: 4000,
						min_side: 64,
						max_side: 4096,
						max_count: 10,
					},
				},
			},
			"image",
		);
		expect(html).toContain("Any size from 64 to 4096.");
		expect(html).not.toContain("Sizes:");
	});

	test("a clip model says its length, its aspects and whether it takes a first frame", () => {
		const html = limitsOf(
			{
				...model("gen4.5", "video"),
				limits: {
					video: {
						prompt_chars: 1000,
						min_seconds: 2,
						max_seconds: 10,
						aspects: ["16:9", "9:16"],
						first_frame: false,
					},
				},
			},
			"video",
		);
		expect(html).toContain("Prompt: up to 1000 characters.");
		expect(html).toContain("Length: 2 to 10 seconds.");
		expect(html).toContain("Aspect ratios: 16:9, 9:16.");
		expect(html).toContain("Takes no first frame.");
	});

	test("a clip model with a few lengths, one for a first frame, and a prompt in UTF-16 says each", () => {
		const html = limitsOf(
			{
				...model("ray-3.2", "video"),
				limits: {
					video: {
						prompt_chars: 1000,
						prompt_utf16: true,
						min_seconds: 5,
						max_seconds: 10,
						lengths: [5, 10],
						aspects: ["16:9"],
						first_frame: true,
						first_frame_seconds: 5,
					},
				},
			},
			"video",
		);
		expect(html).toContain("1000 characters, emoji count double.");
		expect(html).toContain("Only 5, 10 seconds.");
		expect(html).not.toContain("Length:");
		expect(html).toContain("An image only with 5 seconds.");
	});

	test("while the models are read there is a skeleton and a sentence that is announced", () => {
		const html = renderToString(
			<I18nProvider messages={limitMessages} locale="en" locales={["en"]}>
				<ModelsLoading />
			</I18nProvider>,
		);
		expect(html).toContain('data-slot="loading-state"');
		expect(html).toContain('role="status"');
		expect(html).toContain("Reading the models.");
	});

	test("the options of a select are the model's, and what was picked stays only when it is one", () => {
		expect(pickOption(["9:16", "16:9"], "16:9").value).toBe("16:9");
		expect(pickOption(["9:16", "16:9"], "1:1")).toEqual({
			options: ["9:16", "16:9"],
			value: "9:16",
		});
		expect(pickOption(undefined, "mp3")).toEqual({
			options: ["mp3"],
			value: "mp3",
		});
	});

	test("a voice model says the length of the text and its formats", () => {
		const html = limitsOf(
			{
				...model("tts", "voice"),
				limits: { voice: { text_chars: 4096, formats: ["mp3", "wav"] } },
			},
			"voice",
		);
		expect(html).toContain("Text: up to 4096 characters.");
		expect(html).toContain("Formats: mp3, wav.");
	});

	test("only the limits of the kind of the dialog are shown, and a model with none says so", () => {
		const m: ModelView = {
			...model("gpt-test", "text"),
			limits: { voice: { text_chars: 10, formats: ["mp3"] } },
		};
		expect(limitsOf(m, "image")).toContain("No limits documented.");
		expect(limitsOf(m, "image")).not.toContain("Formats");
		expect(limitsOf(undefined, "image")).toBe("");
	});
});
