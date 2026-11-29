// The seconds between the press of the person and the first recorded frame. Nothing is captured while it runs, and
// the person can cancel it.

export interface Countdown {
	// true when it reached zero, false when it was cancelled
	done: Promise<boolean>;
	cancel(): void;
}

export function startCountdown(
	seconds: number,
	onTick: (left: number | null) => void,
): Countdown {
	if (seconds <= 0) return { done: Promise.resolve(true), cancel: () => {} };
	let left = seconds;
	let finish: (reached: boolean) => void = () => {};
	const done = new Promise<boolean>((resolve) => {
		const timer = setInterval(() => {
			left -= 1;
			if (left > 0) onTick(left);
			else finish(true);
		}, 1000);
		finish = (reached) => {
			clearInterval(timer);
			onTick(null);
			resolve(reached);
		};
	});
	onTick(left);
	return { done, cancel: () => finish(false) };
}
