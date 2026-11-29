import { describe, expect, test, vi } from "vitest";

import { DEVICE_OFF, DeviceCheck, type DeviceState } from "./deviceCheck";

interface Fake {
	stream: MediaStream;
	stop: ReturnType<typeof vi.fn>;
	end(): void;
}

function fake(): Fake {
	const stop = vi.fn();
	let ended = (): void => {};
	const track = {
		stop,
		addEventListener: (_type: string, fn: () => void) => {
			ended = fn;
		},
	};
	return {
		stream: { getTracks: () => [track] } as unknown as MediaStream,
		stop,
		end: () => ended(),
	};
}

// The browser answers when the test says so.
function world() {
	const answers: ((stream: MediaStream) => void)[] = [];
	const refusals: ((error: Error) => void)[] = [];
	const states: DeviceState[] = [];
	const ask = vi.fn(
		() =>
			new Promise<MediaStream>((resolve, reject) => {
				answers.push(resolve);
				refusals.push(reject);
			}),
	);
	const check = new DeviceCheck(ask, (state) => states.push(state));
	return { answers, refusals, states, ask, check };
}

describe("the check of a microphone or a camera", () => {
	test("gives the stream and stops its tracks on release", async () => {
		const w = world();
		const device = fake();
		const started = w.check.start();
		expect(w.states.at(-1)?.asking).toBe(true);
		w.answers[0]?.(device.stream);
		await started;
		expect(w.states.at(-1)?.stream).toBe(device.stream);
		w.check.release();
		expect(device.stop).toHaveBeenCalledTimes(1);
		expect(w.states.at(-1)).toBe(DEVICE_OFF);
	});

	test("an answer that arrives after the page was left is stopped and never shown", async () => {
		const w = world();
		const device = fake();
		const started = w.check.start();
		w.check.release();
		w.answers[0]?.(device.stream);
		await started;
		expect(device.stop).toHaveBeenCalledTimes(1);
		expect(w.states.every((state) => state.stream === null)).toBe(true);
	});

	test("asking again before the first answer keeps only the second stream", async () => {
		const w = world();
		const first = fake();
		const second = fake();
		const one = w.check.start();
		const two = w.check.start();
		w.answers[0]?.(first.stream);
		w.answers[1]?.(second.stream);
		await Promise.all([one, two]);
		expect(first.stop).toHaveBeenCalledTimes(1);
		expect(second.stop).not.toHaveBeenCalled();
		expect(w.states.at(-1)?.stream).toBe(second.stream);
	});

	test("a refusal is said, and a device that goes away is released", async () => {
		const w = world();
		const refused = w.check.start();
		w.refusals[0]?.(new Error("NotAllowedError"));
		await refused;
		expect(w.states.at(-1)).toEqual({
			stream: null,
			asking: false,
			denied: true,
		});

		const device = fake();
		const started = w.check.start();
		w.answers[1]?.(device.stream);
		await started;
		device.end();
		expect(w.states.at(-1)).toBe(DEVICE_OFF);
	});
});
