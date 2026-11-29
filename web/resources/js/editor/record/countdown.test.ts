import { afterEach, beforeEach, describe, expect, test, vi } from "vitest";

import { startCountdown } from "./countdown";

describe("the countdown before a recording", () => {
	beforeEach(() => {
		vi.useFakeTimers();
	});
	afterEach(() => {
		vi.useRealTimers();
	});

	test("counts every second and then lets the recording begin", async () => {
		const seen: (number | null)[] = [];
		const countdown = startCountdown(3, (left) => seen.push(left));
		vi.advanceTimersByTime(2999);
		expect(seen).toEqual([3, 2, 1]);
		vi.advanceTimersByTime(1);
		await expect(countdown.done).resolves.toBe(true);
		expect(seen).toEqual([3, 2, 1, null]);
	});

	test("a cancel ends it at once, for good", async () => {
		const seen: (number | null)[] = [];
		const countdown = startCountdown(3, (left) => seen.push(left));
		countdown.cancel();
		vi.advanceTimersByTime(5000);
		await expect(countdown.done).resolves.toBe(false);
		expect(seen).toEqual([3, null]);
		expect(vi.getTimerCount()).toBe(0);
	});

	test("zero seconds is no countdown", async () => {
		const tick = vi.fn();
		await expect(startCountdown(0, tick).done).resolves.toBe(true);
		expect(tick).not.toHaveBeenCalled();
	});
});
