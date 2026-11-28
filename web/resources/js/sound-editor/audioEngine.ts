// The live side of the transport (SDD-026 section 5.1, SDD-012 section 26.2): a Web Audio graph whose only source is
// the render of the revision on screen. It mixes nothing, filters nothing and computes no loudness: the samples that
// reach the speakers are the ones the service rendered. What it adds is a seek that answers at once, a short burst
// of the render while the playhead is dragged, a hand-over to the render of a new revision without stopping, and a
// tap for the level bars (a picture of the signal, never a measurement).

// The file of the level tap, in the public folder, served from the same origin (script-src 'self').
export const METER_MODULE = "/audio-meter-worklet.js";
const METER_NAME = "stuarty-meter";
// How long a scrub burst sounds, and the ramps that keep its edges from clicking.
const BURST_MS = 80;
const RAMP_S = 0.005;
// How much of a bar is left by the next reading: a bar falls, it does not flicker.
const FALL = 0.85;
// How many times a render that failed to load is asked for again, and how long to wait before the first of them.
const MAX_ATTEMPTS = 3;
const RETRY_MS = 800;

export interface EngineDeps {
	createContext?: () => AudioContext;
	createElement?: (url: string) => HTMLAudioElement;
}

// A level tap on one node: the highest peak heard since the last reading, falling slowly.
interface Tap {
	read(): number;
	close(): void;
}

// What the microphone is connected to while a take is made.
export interface InputTap {
	// The bar of the microphone, between 0 and 1.
	level(): number;
	// Routes the microphone to the output (off by default: the speakers into the microphone make a feedback).
	hear(on: boolean): void;
	close(): void;
}

function defaultElement(url: string): HTMLAudioElement {
	const el = new Audio();
	el.preload = "auto";
	el.src = url;
	return el;
}

export class AudioEngine {
	private readonly deps: Required<EngineDeps>;
	private context: AudioContext | null = null;
	private ready: Promise<void> | null = null;
	private gate: GainNode | null = null;
	private hasMeter = false;
	private meter: Tap | null = null;
	private current: HTMLAudioElement | null = null;
	private pending: HTMLAudioElement | null = null;
	private url: string | null = null;
	private readonly sources = new WeakSet<HTMLAudioElement>();
	private readonly listeners = new Set<() => void>();
	private burst: ReturnType<typeof setTimeout> | null = null;
	private retry: ReturnType<typeof setTimeout> | null = null;
	private attempts = 0;
	// A person pressed play and the render is still to come (it is being asked for again): play as soon as it is there.
	private wanted = false;
	failed = false;

	constructor(deps: EngineDeps = {}) {
		this.deps = {
			createContext: deps.createContext ?? (() => new AudioContext()),
			createElement: deps.createElement ?? defaultElement,
		};
	}

	// True while the render of a newer revision loads and the older one still plays.
	get updating(): boolean {
		return this.pending !== null;
	}

	get playing(): boolean {
		if (this.current === null) return false;
		if (!this.current.paused && !this.current.ended) return true;
		return this.wanted && this.retry !== null;
	}

	// Seconds, at the element that is playing or paused.
	get time(): number {
		return this.current?.currentTime ?? 0;
	}

	subscribe(listener: () => void): () => void {
		this.listeners.add(listener);
		return () => this.listeners.delete(listener);
	}

	private notify(): void {
		for (const listener of this.listeners) listener();
	}

	// Sets the render to play. The first one is the source; a later one loads next to it, and takes over at the
	// time of the one that plays when it is ready, so an edit is heard at the playhead without stopping.
	load(url: string): void {
		if (url === this.url) return;
		this.url = url;
		this.attempts = 0;
		this.failed = false;
		if (this.pending !== null) this.release(this.pending);
		this.pending = null;

		if (this.current === null) {
			this.current = this.open(url);
			this.attach(this.current);
		} else {
			this.pending = this.open(url);
		}
		this.notify();
	}

	// A new element for a render. When it can play it is the one that plays (or takes over); when the server
	// refuses or fails the request (a render is a heavy call, and a caller has only two at once), it is made again
	// a few times, each a little later, and then the page says the preview is not there.
	private open(url: string): HTMLAudioElement {
		const el = this.deps.createElement(url);
		el.addEventListener("ended", () => {
			this.wanted = false;
			this.notify();
		});
		el.addEventListener("pause", () => this.notify());
		el.addEventListener("play", () => this.notify());
		el.addEventListener(
			"canplay",
			() => {
				if (this.pending === el) this.handOver(el);
				if (this.current === el) this.attempts = 0;
			},
			{ once: true },
		);
		el.addEventListener("error", () => this.broke(el, url), { once: true });
		return el;
	}

	private broke(el: HTMLAudioElement, url: string): void {
		const isPending = this.pending === el;
		if ((!isPending && this.current !== el) || url !== this.url) return;
		const time = el.currentTime;
		this.release(el);
		if (this.attempts >= MAX_ATTEMPTS) {
			this.failed = true;
			if (isPending) this.pending = null;
			this.notify();
			return;
		}
		this.attempts += 1;
		this.retry = setTimeout(() => {
			this.retry = null;
			if (url !== this.url) return;
			const again = this.open(url);
			again.currentTime = time;
			if (isPending) {
				this.pending = again;
			} else {
				this.current = again;
				this.attach(again);
				if (this.wanted) void this.play();
			}
			this.notify();
		}, RETRY_MS * this.attempts);
	}

	private handOver(next: HTMLAudioElement): void {
		const old = this.current;
		this.pending = null;
		this.current = next;
		this.attempts = 0;
		if (old !== null) {
			const wasPlaying = !old.paused && !old.ended;
			next.currentTime = old.currentTime;
			this.attach(next);
			if (wasPlaying) void next.play().catch(() => undefined);
			this.release(old);
		}
		this.notify();
	}

	// A person asks to play after the render could not be loaded: ask for it again, from the start.
	private reopen(url: string): void {
		this.failed = false;
		this.attempts = 0;
		if (this.current !== null) this.release(this.current);
		this.current = this.open(url);
		this.attach(this.current);
		this.notify();
	}

	private release(el: HTMLAudioElement): void {
		el.pause();
		el.removeAttribute("src");
		el.load();
	}

	private attach(el: HTMLAudioElement): void {
		if (this.context === null || this.gate === null || this.sources.has(el))
			return;
		this.sources.add(el);
		this.context.createMediaElementSource(el).connect(this.gate);
	}

	// The context is made on the first gesture of a person (play, a drag on the ruler, a take): a browser refuses
	// one that starts earlier. A browser with no worklet, or one that refuses the module, plays with no level bar.
	private async start(): Promise<void> {
		if (this.ready === null) {
			this.ready = (async () => {
				const context = this.deps.createContext();
				this.context = context;
				const gate = context.createGain();
				gate.connect(context.destination);
				this.gate = gate;
				try {
					await context.audioWorklet.addModule(METER_MODULE);
					this.meter = this.tap(context, gate);
					this.hasMeter = true;
				} catch {
					this.hasMeter = false;
				}
				if (this.current !== null) this.attach(this.current);
			})();
		}
		await this.ready;
		if (this.context !== null && this.context.state === "suspended") {
			await this.context.resume();
		}
	}

	// A node that hears `from` and posts its peaks; it is joined to the output through a gain of zero, which a
	// browser needs to keep calling it, and which lets none of it through.
	private tap(context: AudioContext, from: AudioNode): Tap {
		const node = new AudioWorkletNode(context, METER_NAME);
		const mute = context.createGain();
		mute.gain.value = 0;
		let peak = 0;
		node.port.onmessage = (event: MessageEvent<number>) => {
			peak = Math.max(peak, event.data);
		};
		from.connect(node);
		node.connect(mute).connect(context.destination);
		return {
			read: () => {
				const seen = peak;
				peak *= FALL;
				return Math.min(1, seen);
			},
			close: () => {
				node.port.onmessage = null;
				from.disconnect(node);
				node.disconnect();
				mute.disconnect();
			},
		};
	}

	async play(fromSeconds?: number): Promise<boolean> {
		if (this.failed && this.url !== null) this.reopen(this.url);
		const el = this.current;
		if (el === null) return false;
		this.cancelBurst();
		this.wanted = true;
		// A browser with no Web Audio still plays the element: the graph is a gain in the immediacy, not a need.
		await this.start().catch(() => undefined);
		try {
			this.gate?.gain.cancelScheduledValues(0);
			this.gate?.gain.setValueAtTime(1, this.context?.currentTime ?? 0);
			if (fromSeconds !== undefined) el.currentTime = fromSeconds;
			await el.play();
			return true;
		} catch {
			// The render is not there yet and is being asked for again: it plays when it comes.
			if (this.retry !== null || (el.error !== null && !this.failed))
				return true;
			this.wanted = false;
			return false;
		}
	}

	pause(): void {
		this.wanted = false;
		this.cancelBurst();
		this.current?.pause();
	}

	seek(seconds: number): void {
		if (this.current !== null) this.current.currentTime = Math.max(0, seconds);
	}

	// A short burst of the render at `seconds`, for the drag of the playhead while it is stopped. A burst that is
	// still sounding is moved, not stacked.
	async scrub(seconds: number): Promise<void> {
		const el = this.current;
		if (el === null || (this.playing && this.burst === null)) return;
		try {
			await this.start();
		} catch {
			return;
		}
		const gate = this.gate;
		const context = this.context;
		if (gate === null || context === null) return;
		this.cancelBurst();
		el.currentTime = Math.max(0, seconds);
		const now = context.currentTime;
		gate.gain.cancelScheduledValues(now);
		gate.gain.setValueAtTime(0, now);
		gate.gain.linearRampToValueAtTime(1, now + RAMP_S);
		await el.play().catch(() => undefined);
		this.burst = setTimeout(() => {
			this.burst = null;
			const end = context.currentTime;
			gate.gain.setValueAtTime(1, end);
			gate.gain.linearRampToValueAtTime(0, end + RAMP_S);
			setTimeout(
				() => {
					if (this.burst === null) {
						el.pause();
						gate.gain.setValueAtTime(1, context.currentTime);
					}
				},
				RAMP_S * 1000 * 2,
			);
		}, BURST_MS);
	}

	private cancelBurst(): void {
		if (this.burst !== null) {
			clearTimeout(this.burst);
			this.burst = null;
		}
	}

	// The bar of the signal that plays, between 0 and 1; 0 when there is no level tap.
	level(): number {
		return this.hasMeter && this.meter !== null ? this.meter.read() : 0;
	}

	// Opens the microphone's graph: the bar, and the route to the output, closed until `hear(true)`.
	async openInput(stream: MediaStream): Promise<InputTap | null> {
		await this.start();
		const context = this.context;
		if (context === null || !this.hasMeter) return null;
		const source = context.createMediaStreamSource(stream);
		const tap = this.tap(context, source);
		const route = context.createGain();
		route.gain.value = 0;
		source.connect(route).connect(context.destination);
		return {
			level: () => tap.read(),
			hear: (on) => {
				route.gain.value = on ? 1 : 0;
			},
			close: () => {
				tap.close();
				source.disconnect();
				route.disconnect();
			},
		};
	}

	dispose(): void {
		this.cancelBurst();
		if (this.retry !== null) clearTimeout(this.retry);
		this.retry = null;
		this.meter?.close();
		if (this.current !== null) this.release(this.current);
		if (this.pending !== null) this.release(this.pending);
		this.current = null;
		this.pending = null;
		this.url = null;
		void this.context?.close().catch(() => undefined);
		this.context = null;
		this.ready = null;
	}
}
