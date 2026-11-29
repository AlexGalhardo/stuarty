import { describe, expect, test } from "vitest";

import { ApiError } from "../api/errors";
import type {
	CaptureState,
	Recording,
	RecordingListResult,
	RecordingSourcesResult,
} from "../api/types";
import { browserOffered, openRecording as openWith } from "./recordFlow";

type Client = Parameters<typeof openWith>[0];

const openRecording = (c: Client, scope: string | undefined) =>
	openWith(c, scope, () => undefined);

// SDD-025 section 21.8: the recorder asks the list whether native capture is here, and asks the sources only
// when it is. A machine with no helper makes no request that the browser logs as a failure.

const sources: RecordingSourcesResult = {
	displays: [{ id: "d1", name: "Display 1", width: 1920, height: 1080 }],
	windows: [],
	microphones: [],
	cameras: [],
	system_audio: false,
};

const take = (over: Partial<Recording>): Recording =>
	({
		recording_id: "rec_0123456789",
		project_id: "prj_0123456789",
		state: "ready",
		review: "added",
		...over,
	}) as Recording;

// A client that counts its calls: the sources answer as `onSources` says.
function client(
	capture: CaptureState | undefined,
	recordings: Recording[] = [],
	onSources: () => RecordingSourcesResult = () => sources,
) {
	const calls = { list: 0, sources: 0 };
	return {
		calls,
		listRecordings: async (): Promise<RecordingListResult> => {
			calls.list += 1;
			return capture === undefined ? { recordings } : { recordings, capture };
		},
		recordingSources: async (): Promise<RecordingSourcesResult> => {
			calls.sources += 1;
			return onSources();
		},
	};
}

const apiError = (status: number, code: string, reason?: string) =>
	new ApiError(status, {
		code,
		message: "x",
		details: reason === undefined ? undefined : { reason },
	});

describe("opening the recorder", () => {
	test.each([
		"platform",
		"web",
		"network_mode",
		"ffmpeg_missing",
		"helper_missing",
	])(
		"%s: does not ask the sources, and says the reason of the list",
		async (reason) => {
			const c = client({ available: false, reason });
			const opened = await openRecording(c, undefined);
			expect(opened).toMatchObject({ kind: "no_native", reason });
			expect(c.calls).toEqual({ list: 1, sources: 0 });
		},
	);

	test("a list with no reason is the platform", async () => {
		const opened = await openRecording(client({ available: false }), "prj_a");
		expect(opened).toMatchObject({ kind: "no_native", reason: "platform" });
	});

	test("the browser is offered for every reason but a missing FFmpeg, as before", () => {
		for (const reason of [
			"platform",
			"web",
			"network_mode",
			"helper_missing",
			"protocol_version",
		]) {
			expect(browserOffered(reason)).toBe(true);
		}
		expect(browserOffered("ffmpeg_missing")).toBe(false);
	});

	test("with capture available it asks the sources once", async () => {
		const c = client({ available: true });
		const opened = await openRecording(c, "prj_a");
		expect(opened).toMatchObject({ kind: "pick", sources });
		expect(c.calls).toEqual({ list: 1, sources: 1 });
	});

	// A server older than `capture` answers as it did before: with its sources, or with the reason in the error.
	test("a list that does not say leaves the answer to the sources", async () => {
		const here = client(undefined);
		expect(await openRecording(here, undefined)).toMatchObject({
			kind: "pick",
			sources,
		});
		expect(here.calls).toEqual({ list: 1, sources: 1 });

		const missing = client(undefined, [], () => {
			throw apiError(503, "E_CAPTURE_UNAVAILABLE", "ffmpeg_missing");
		});
		expect(await openRecording(missing, undefined)).toMatchObject({
			kind: "no_native",
			reason: "ffmpeg_missing",
		});
	});

	test("the helper taken away after the list said it was here is a reason", async () => {
		const c = client({ available: true }, [], () => {
			throw apiError(503, "E_CAPTURE_UNAVAILABLE", "helper_missing");
		});
		expect(await openRecording(c, undefined)).toMatchObject({
			kind: "no_native",
			reason: "helper_missing",
		});
	});

	test("the list is told before the sources are asked, also when they fail", async () => {
		const kept = take({ review: "dismissed" });
		const order: string[] = [];
		const c = client({ available: true }, [kept], () => {
			order.push("sources");
			throw apiError(500, "E_CAPTURE_FAILED", "helper_lost");
		});
		await expect(
			openWith(c, undefined, ({ recordings }) => {
				order.push(...recordings.map((r) => r.recording_id));
			}),
		).rejects.toBeInstanceOf(ApiError);
		expect(order).toEqual([kept.recording_id, "sources"]);
	});

	test("a recording that waits for the person needs no sources", async () => {
		const c = client({ available: true }, [take({ review: "pending" })]);
		const opened = await openRecording(c, undefined);
		expect(opened.kind).toBe("waiting");
		expect(c.calls).toEqual({ list: 1, sources: 0 });
	});

	test("a helper of another version is a reason, not a failure", async () => {
		const c = client({ available: true }, [], () => {
			throw apiError(503, "E_CAPTURE_UNAVAILABLE", "protocol_version");
		});
		const opened = await openRecording(c, undefined);
		expect(opened).toMatchObject({
			kind: "no_native",
			reason: "protocol_version",
		});
		expect(c.calls).toEqual({ list: 1, sources: 1 });
	});

	test.each([
		["the helper crashed", apiError(500, "E_CAPTURE_FAILED", "helper_lost")],
		["permission denied", apiError(403, "E_FORBIDDEN")],
		["a server error", apiError(500, "E_INTERNAL")],
		["no network", new TypeError("Failed to fetch")],
	])("%s still reaches the person", async (_name, error) => {
		const c = client({ available: true }, [], () => {
			throw error;
		});
		await expect(openRecording(c, undefined)).rejects.toBe(error);
	});

	test("a list that fails reaches the person and asks no sources", async () => {
		const c = client({ available: true });
		const failing = {
			...c,
			listRecordings: async (): Promise<RecordingListResult> => {
				throw apiError(500, "E_INTERNAL");
			},
		};
		await expect(openRecording(failing, undefined)).rejects.toBeInstanceOf(
			ApiError,
		);
		expect(c.calls.sources).toBe(0);
	});
});
