import { describe, expect, test } from "vitest";

import type { Transport } from "../../editor/api/transport";
import { createSoundApi, fileUrl, previewUrl } from "./soundApi";

function recording(): {
	transport: Transport;
	sent: { method: string; path: string; body?: unknown }[];
} {
	const sent: { method: string; path: string; body?: unknown }[] = [];
	const transport = {
		send: async (request: { method: string; path: string; body?: unknown }) => {
			sent.push({
				method: request.method,
				path: request.path,
				body: request.body,
			});
			return { status: 200, body: {} };
		},
	} as unknown as Transport;
	return { transport, sent };
}

describe("the calls of the Sound Editor", () => {
	test("each call is a route of /audio-docs, with the name encoded", async () => {
		const { transport, sent } = recording();
		const api = createSoundApi(transport);

		await api.describe("aud_aaaaaaaaaa");
		await api.edit("aud_aaaaaaaaaa", 3, [
			{ op: "audio.set", args: { name: "x" } },
		]);
		await api.undo("aud_aaaaaaaaaa");
		await api.removeCheckpoint("aud_aaaaaaaaaa", "a b");
		await api.analyze("aud_aaaaaaaaaa", {
			series: true,
			fxId: "afx_aaaaaaaaaa",
		});
		await api.waveform("aud_aaaaaaaaaa", {
			from: 0,
			until: 0,
			buckets: 300,
			clipId: "acl_aaaaaaaaaa",
		});
		await api.exportSound("aud_aaaaaaaaaa", {
			format: "mp3",
			bitrate_kbps: 192,
		});

		expect(sent.map((s) => `${s.method} ${s.path}`)).toEqual([
			"GET /audio-docs/aud_aaaaaaaaaa",
			"POST /audio-docs/aud_aaaaaaaaaa/edit",
			"POST /audio-docs/aud_aaaaaaaaaa/undo",
			"DELETE /audio-docs/aud_aaaaaaaaaa/checkpoints/a%20b",
			"GET /audio-docs/aud_aaaaaaaaaa/loudness?series=true&fx_id=afx_aaaaaaaaaa",
			"GET /audio-docs/aud_aaaaaaaaaa/waveform?from=0&until=0&buckets=300&clip_id=acl_aaaaaaaaaa",
			"POST /audio-docs/aud_aaaaaaaaaa/export",
		]);
		expect(sent[1]?.body).toEqual({
			base_revision: 3,
			operations: [{ op: "audio.set", args: { name: "x" } }],
		});
	});

	test("an export is sent to a project as a file of the library, by its hash", async () => {
		const { transport, sent } = recording();
		const api = createSoundApi(transport);
		const hash = `sha256:${"a".repeat(64)}`;

		await api.attachExportToProject("prj_aaaaaaaaaa", hash);

		expect(sent).toEqual([
			{
				method: "POST",
				path: "/projects/prj_aaaaaaaaaa/media",
				body: { files: [{ hash }] },
			},
		]);
	});

	test("the player and the downloads are links of the API", () => {
		expect(previewUrl("aud_aaaaaaaaaa", 4)).toBe(
			"/api/v1/audio-docs/aud_aaaaaaaaaa/preview?rev=4",
		);
		expect(fileUrl("aud_aaaaaaaaaa", "/ws/exports/sound/x/1-abc.wav")).toBe(
			"/api/v1/audio-docs/aud_aaaaaaaaaa/exports/1-abc.wav",
		);
	});
});

describe("a render that the server has no room for", () => {
	const busy = {
		status: 429,
		body: { code: "E_QUEUE_FULL", message: "busy", retryable: true },
	};

	function sequence(answers: { status: number; body: unknown }[]): {
		transport: Transport;
		calls: number;
	} {
		const state = { calls: 0 };
		const transport = {
			send: async () => {
				const answer = answers[Math.min(state.calls, answers.length - 1)];
				state.calls += 1;
				return answer;
			},
		} as unknown as Transport;
		return {
			transport,
			get calls() {
				return state.calls;
			},
		};
	}

	test("the reads of a render ask again, a little later, and then answer", async () => {
		const seq = sequence([busy, busy, { status: 200, body: { ok: true } }]);
		const waits: number[] = [];
		const api = createSoundApi(seq.transport, async (ms) => {
			waits.push(ms);
		});
		await expect(
			api.spectrogram("aud_aaaaaaaaaa", {
				from: 0,
				until: 0,
				columns: 4,
				bins: 4,
			}),
		).resolves.toEqual({ ok: true });
		expect(seq.calls).toBe(3);
		expect(waits).toEqual([400, 800]);
	});

	test("it gives up after three more tries, and a refusal of another kind is not asked again", async () => {
		const always = sequence([busy]);
		const api = createSoundApi(always.transport, async () => {});
		await expect(api.analyze("aud_aaaaaaaaaa")).rejects.toMatchObject({
			code: "E_QUEUE_FULL",
		});
		expect(always.calls).toBe(4);

		const other = sequence([
			{ status: 422, body: { code: "E_VALIDATION", message: "no" } },
		]);
		const second = createSoundApi(other.transport, async () => {});
		await expect(
			second.waveform("aud_aaaaaaaaaa", { from: 0, until: 0, buckets: 4 }),
		).rejects.toMatchObject({ code: "E_VALIDATION" });
		expect(other.calls).toBe(1);
	});

	test("an edit is never asked again by itself", async () => {
		const seq = sequence([busy]);
		const api = createSoundApi(seq.transport, async () => {});
		await expect(api.undo("aud_aaaaaaaaaa")).rejects.toBeDefined();
		expect(seq.calls).toBe(1);
	});
});
