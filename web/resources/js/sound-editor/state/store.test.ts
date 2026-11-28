import { describe, expect, test, vi } from "vitest";

import { ApiError } from "../../editor/api/errors";
import type { SoundApi } from "../api/soundApi";
import type { SoundDocument, SoundEditResult } from "../api/types";
import { createSoundStore } from "./store";

function doc(revision: number): SoundDocument {
	return {
		sound_id: "aud_aaaaaaaaaa",
		revision,
		name: "T",
		sample_rate: 48000,
		duration_ms: 0,
		project_id: null,
		document: {
			schema_version: 1,
			id: "aud_aaaaaaaaaa",
			name: "T",
			sample_rate: 48000,
			tracks: [],
			master: { gain_db: 0, target_lufs: null, ceiling_dbtp: -1 },
			markers: [],
		},
		findings: [],
		lint: { errors: 0, warnings: 0 },
		text: "",
	};
}

const result = (revision: number): SoundEditResult => ({
	sound_id: "aud_aaaaaaaaaa",
	revision,
	base_revision: revision - 1,
	applied: true,
	dry_run: false,
	replayed: false,
	created: [],
	findings: [],
	lint: { errors: 0, warnings: 0 },
	description: "",
});

function fake(over: Partial<SoundApi>): SoundApi {
	return {
		describe: vi.fn(async () => doc(1)),
		checkpoints: vi.fn(async () => ({
			sound_id: "aud_aaaaaaaaaa",
			revision: 1,
			checkpoints: [],
		})),
		...over,
	} as unknown as SoundApi;
}

describe("the store of the Sound Editor", () => {
	test("a batch goes out against the revision on screen and the answer replaces the document", async () => {
		const edit = vi.fn(async () => result(2));
		const read = vi
			.fn()
			.mockResolvedValueOnce(doc(1))
			.mockResolvedValue(doc(2));
		const store = createSoundStore(
			fake({ edit, describe: read }),
			"aud_aaaaaaaaaa",
		);
		await store.getState().open();
		await store.getState().send([{ op: "audio.set", args: { name: "x" } }]);

		expect(edit).toHaveBeenCalledWith("aud_aaaaaaaaaa", 1, [
			{ op: "audio.set", args: { name: "x" } },
		]);
		expect(store.getState().doc?.revision).toBe(2);
		expect(store.getState().busy).toBe(false);
	});

	test("a refused batch leaves the document and keeps the error for the bar", async () => {
		const edit = vi.fn(async () => {
			throw new ApiError(422, { code: "E_VALIDATION", message: "no" });
		});
		const store = createSoundStore(fake({ edit }), "aud_aaaaaaaaaa");
		await store.getState().open();
		const out = await store.getState().send([{ op: "audio.set", args: {} }]);

		expect(out).toBeNull();
		expect(store.getState().doc?.revision).toBe(1);
		expect(store.getState().error?.code).toBe("E_VALIDATION");
	});

	test("a stale revision reads the document again", async () => {
		const edit = vi.fn(async () => {
			throw new ApiError(409, {
				code: "E_REVISION_CONFLICT",
				message: "stale",
			});
		});
		const read = vi
			.fn()
			.mockResolvedValueOnce(doc(1))
			.mockResolvedValue(doc(5));
		const store = createSoundStore(
			fake({ edit, describe: read }),
			"aud_aaaaaaaaaa",
		);
		await store.getState().open();
		await store.getState().send([{ op: "audio.set", args: {} }]);

		expect(store.getState().doc?.revision).toBe(5);
	});

	test("the zoom stays between its limits", () => {
		const store = createSoundStore(fake({}), "aud_aaaaaaaaaa");
		store.getState().setZoom(100000);
		expect(store.getState().zoom).toBeLessThanOrEqual(800);
		store.getState().setZoom(0);
		expect(store.getState().zoom).toBeGreaterThanOrEqual(10);
	});
});
