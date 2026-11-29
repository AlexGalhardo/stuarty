import { afterEach, beforeEach, describe, expect, test, vi } from "vitest";

import type { InputTap } from "./audioEngine";
import { TakeRecorder } from "./takeRecorder";

function fakeStream(): { stream: MediaStream; stopped: () => number } {
	const stop = vi.fn();
	return {
		stream: { getTracks: () => [{ stop }] } as unknown as MediaStream,
		stopped: () => stop.mock.calls.length,
	};
}

class FakeRecorder {
	state = "inactive";
	mimeType = "audio/webm";
	ondataavailable: ((event: { data: Blob }) => void) | null = null;
	onstop: (() => void) | null = null;

	start(): void {
		this.state = "recording";
	}

	// As a browser does: the last bytes and the end come after the call.
	stop(): void {
		this.state = "inactive";
		queueMicrotask(() => {
			this.ondataavailable?.({ data: new Blob(["heard"]) });
			this.onstop?.();
		});
	}
}

function build(
	options: {
		mixFrom?: number | null;
		openMicrophone?: () => Promise<MediaStream>;
		openInput?: () => Promise<InputTap | null>;
		createRecorder?: () => FakeRecorder;
	} = {},
) {
	const mic = fakeStream();
	const recorder = new FakeRecorder();
	const input = { level: () => 0.5, hear: vi.fn(), close: vi.fn() };
	const engine = {
		openInput: vi.fn(options.openInput ?? (async () => input)),
		play: vi.fn(async () => true),
		pause: vi.fn(),
	};
	const takes: Blob[] = [];
	const openMicrophone = vi.fn(
		options.openMicrophone ?? (async () => mic.stream),
	);
	const take = new TakeRecorder(
		engine,
		{
			begin: () => ({
				mixFrom: options.mixFrom === undefined ? 2 : options.mixFrom,
				done: (blob) => takes.push(blob),
			}),
		},
		{
			openMicrophone,
			createRecorder: () =>
				(options.createRecorder?.() ?? recorder) as unknown as MediaRecorder,
		},
	);
	return { take, engine, input, mic, recorder, takes, openMicrophone };
}

beforeEach(() => {
	vi.useFakeTimers();
});

afterEach(() => {
	vi.useRealTimers();
});

describe("a take", () => {
	test("counts in, records with the mix under it, and lets the microphone go when it stops", async () => {
		const { take, engine, input, mic, takes } = build();
		await take.start();
		expect(take.phase).toBe("counting");
		expect(take.listening).toBe(true);
		expect(take.level()).toBe(0.5);
		expect(engine.play).not.toHaveBeenCalled();

		await vi.advanceTimersByTimeAsync(3000);
		expect(take.phase).toBe("recording");
		expect(engine.play).toHaveBeenCalledWith(2);
		expect(mic.stopped()).toBe(0);

		take.stop();
		expect(take.phase).toBe("idle");
		expect(engine.pause).toHaveBeenCalledTimes(1);
		expect(input.close).toHaveBeenCalledTimes(1);
		expect(mic.stopped()).toBe(1);
		await vi.advanceTimersByTimeAsync(0);
		expect(takes).toHaveLength(1);
		expect(await takes[0].text()).toBe("heard");
	});

	test("does not play, and does not stop, a mix that was not asked for", async () => {
		const { take, engine } = build({ mixFrom: null });
		await take.start();
		await vi.advanceTimersByTimeAsync(3000);
		take.stop();
		expect(engine.play).not.toHaveBeenCalled();
		expect(engine.pause).not.toHaveBeenCalled();
	});

	test("does not let the microphone be heard until it is asked for", async () => {
		const { take, input } = build();
		await take.start();
		expect(input.hear.mock.calls).toEqual([[false]]);
		take.hear(true);
		take.hear(false);
		expect(input.hear.mock.calls).toEqual([[false], [true], [false]]);
	});

	test("that is stopped in the count-in leaves nothing", async () => {
		const { take, input, mic, takes } = build();
		await take.start();
		await vi.advanceTimersByTimeAsync(1000);
		take.stop();
		await vi.advanceTimersByTimeAsync(5000);
		expect(take.phase).toBe("idle");
		expect(takes).toHaveLength(0);
		expect(input.close).toHaveBeenCalledTimes(1);
		expect(mic.stopped()).toBe(1);
	});

	test("asks for one microphone, however many times it is started", async () => {
		const { take, openMicrophone } = build();
		await Promise.all([take.start(), take.start()]);
		expect(openMicrophone).toHaveBeenCalledTimes(1);
	});
});

describe("a take that does not end with the button", () => {
	test("a microphone that opens after the page closed is closed, and its graph is not made", async () => {
		const late = fakeStream();
		let give: (stream: MediaStream) => void = () => {};
		const { take, engine } = build({
			openMicrophone: () =>
				new Promise((resolve) => {
					give = resolve;
				}),
		});
		const started = take.start();
		expect(take.phase).toBe("opening");
		take.stop();
		give(late.stream);
		await started;
		expect(late.stopped()).toBe(1);
		expect(engine.openInput).not.toHaveBeenCalled();
		expect(take.phase).toBe("idle");
	});

	test("a graph that is made after the page closed is closed, and nothing is counted", async () => {
		const late: InputTap = { level: () => 0, hear: vi.fn(), close: vi.fn() };
		let give: (tap: InputTap) => void = () => {};
		const { take, mic } = build({
			openInput: () =>
				new Promise((resolve) => {
					give = resolve;
				}),
		});
		const started = take.start();
		await vi.advanceTimersByTimeAsync(0);
		take.stop();
		expect(mic.stopped()).toBe(1);
		give(late);
		await started;
		expect(late.close).toHaveBeenCalledTimes(1);
		await vi.advanceTimersByTimeAsync(5000);
		expect(take.phase).toBe("idle");
	});

	test("a microphone that is unplugged ends the take, the mix too, and keeps what was recorded", async () => {
		const { take, engine, input, recorder, takes } = build();
		await take.start();
		await vi.advanceTimersByTimeAsync(3000);
		recorder.stop();
		await vi.advanceTimersByTimeAsync(0);
		expect(take.phase).toBe("idle");
		expect(engine.pause).toHaveBeenCalledTimes(1);
		expect(input.close).toHaveBeenCalledTimes(1);
		expect(takes).toHaveLength(1);
	});

	test("the end of an older take does not end the one that follows", async () => {
		const recorders: FakeRecorder[] = [];
		const { take, takes } = build({
			createRecorder: () => {
				const made = new FakeRecorder();
				made.stop = () => {
					made.state = "inactive";
				};
				recorders.push(made);
				return made;
			},
		});
		await take.start();
		await vi.advanceTimersByTimeAsync(3000);
		take.stop();
		await take.start();
		await vi.advanceTimersByTimeAsync(3000);
		recorders[0].onstop?.();
		expect(takes).toHaveLength(1);
		expect(take.phase).toBe("recording");
	});

	test("a refused microphone or recorder says so and leaves nothing open", async () => {
		const refused = build({
			openMicrophone: () => Promise.reject(new Error("NotAllowedError")),
		});
		await refused.take.start();
		expect(refused.take.denied).toBe(true);
		expect(refused.take.phase).toBe("idle");

		const broken = build({
			createRecorder: () => {
				throw new Error("NotSupportedError");
			},
		});
		await broken.take.start();
		await vi.advanceTimersByTimeAsync(3000);
		expect(broken.take.denied).toBe(true);
		expect(broken.take.phase).toBe("idle");
		expect(broken.mic.stopped()).toBe(1);
		expect(broken.input.close).toHaveBeenCalledTimes(1);
		expect(broken.engine.play).not.toHaveBeenCalled();
	});

	test("the launcher records at once, with no mix, and its page that closes throws the take away", async () => {
		for (const closes of [false, true]) {
			const mic = fakeStream();
			const done = vi.fn();
			const recorder = new FakeRecorder();
			const take = new TakeRecorder(
				null,
				{ begin: () => ({ mixFrom: null, done }) },
				{
					countIn: 0,
					openMicrophone: async () => mic.stream,
					createRecorder: () => recorder as unknown as MediaRecorder,
				},
			);
			await take.start();
			expect(take.phase).toBe("recording");
			if (closes) take.discard();
			else take.stop();
			await vi.advanceTimersByTimeAsync(0);
			expect(mic.stopped()).toBe(1);
			expect(recorder.state).toBe("inactive");
			expect(done).toHaveBeenCalledTimes(closes ? 0 : 1);
		}
	});

	test("a browser with no graph records with no bar", async () => {
		const { take, takes } = build({
			openInput: () => Promise.reject(new Error("no audio")),
		});
		await take.start();
		expect(take.listening).toBe(false);
		expect(take.level()).toBe(0);
		await vi.advanceTimersByTimeAsync(3000);
		take.stop();
		await vi.advanceTimersByTimeAsync(0);
		expect(takes).toHaveLength(1);
	});
});
