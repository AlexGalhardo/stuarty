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
	// The node of each element in the graph, so that a render that is let go leaves it.
	private readonly sources = new Map<HTMLAudioElement, AudioNode>();
	private readonly listeners = new Set<() => void>();
	// The burst that sounds, and the time it goes back to when it ends: the one the playhead was put at.
	private burst: {
		el: HTMLAudioElement;
		at: number;
		timer: ReturnType<typeof setTimeout> | null;
	} | null = null;
	private retry: ReturnType<typeof setTimeout> | null = null;
	private attempts = 0;
	// The time that is kept while the current element has no render (it failed, and is asked for again or replaced);
	// an element that lost its source forgets its own.
	private lost: number | null = null;
	// A person pressed play: what plays when a render that is still to come is there.
	private wanted = false;
	// The last press of play or pause, or the last burst. Each waits for the graph, and gives up when it is not the
	// last one any more.
	private turn = 0;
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

	// A burst is not playing: the playhead stays where a person put it.
	get playing(): boolean {
		if (this.current === null || this.burst !== null) return false;
		if (this.lost !== null) return this.wanted && !this.failed;
		return !this.current.paused && !this.current.ended;
	}

	// Seconds, at the element that is playing or paused.
	get time(): number {
		return this.burst?.at ?? this.lost ?? this.current?.currentTime ?? 0;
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
		this.cancelRetry();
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

	// The sound has nothing to play: the render that was there is let go, and the next one is the source again.
	clear(): void {
		this.turn += 1;
		this.wanted = false;
		this.failed = false;
		this.endBurst();
		this.cancelRetry();
		if (this.current !== null) this.release(this.current);
		if (this.pending !== null) this.release(this.pending);
		this.current = null;
		this.pending = null;
		this.url = null;
		this.lost = null;
		this.notify();
	}

	private cancelRetry(): void {
		if (this.retry !== null) clearTimeout(this.retry);
		this.retry = null;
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
		el.addEventListener("pause", () => {
			// The browser or a media key paused it: a render that comes later does not start it again.
			const ours = this.burst !== null || this.lost !== null;
			if (el === this.current && el.paused && !ours) this.wanted = false;
			this.notify();
		});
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
		if (!isPending && this.current !== el) return;
		if (!isPending) {
			this.endBurst();
			this.lost = this.time;
		}
		this.release(el);
		// The render of an older revision is not asked for again: the one that takes its place is on its way.
		if (url !== this.url) {
			this.notify();
			return;
		}
		if (this.attempts >= MAX_ATTEMPTS) {
			this.failed = true;
			if (isPending) this.pending = null;
			this.notify();
			return;
		}
		this.attempts += 1;
		this.retry = setTimeout(() => {
			this.retry = null;
			const again = this.open(url);
			if (isPending) {
				this.pending = again;
			} else {
				this.replace(again);
				if (this.wanted) void this.play();
			}
			this.notify();
		}, RETRY_MS * this.attempts);
		this.notify();
	}

	// Puts an element in the place of the current one, at the same time, and lets the old one go.
	private replace(next: HTMLAudioElement): void {
		this.endBurst();
		const old = this.current;
		const time = this.time;
		this.current = next;
		this.lost = null;
		next.currentTime = time;
		this.attach(next);
		if (old !== null) this.release(old);
	}

	private handOver(next: HTMLAudioElement): void {
		const wasPlaying = this.playing;
		this.pending = null;
		this.attempts = 0;
		this.replace(next);
		if (wasPlaying) void next.play().catch(() => undefined);
		this.notify();
	}

	// A person asks to play after the render could not be loaded: ask for it again, from the start.
	private reopen(url: string): void {
		this.failed = false;
		this.attempts = 0;
		this.replace(this.open(url));
		this.notify();
	}

	private release(el: HTMLAudioElement): void {
		el.pause();
		el.removeAttribute("src");
		el.load();
		this.sources.get(el)?.disconnect();
		this.sources.delete(el);
	}

	private attach(el: HTMLAudioElement): void {
		if (this.context === null || this.gate === null || this.sources.has(el))
			return;
		const source = this.context.createMediaElementSource(el);
		this.sources.set(el, source);
		source.connect(this.gate);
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
					if (this.context !== context) return;
					this.meter = this.tap(context, gate);
					this.hasMeter = true;
				} catch {
					if (this.context !== context) return;
					this.hasMeter = false;
				}
				if (this.current !== null) this.attach(this.current);
			})();
		}
		await this.ready;
		// Not waited for: a browser that refuses to start the sound leaves the promise open, and a take whose
		// microphone is open must not wait for it.
		if (this.context !== null && this.context.state === "suspended") {
			void this.context.resume().catch(() => undefined);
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
		if (this.current === null) return false;
		this.turn += 1;
		const turn = this.turn;
		this.endBurst();
		this.wanted = true;
		if (fromSeconds !== undefined) this.seek(fromSeconds);
		// A browser with no Web Audio still plays the element: the graph is a gain in the immediacy, not a need.
		await this.start().catch(() => undefined);
		// A pause, another press or the end of the page came first; the render may have been replaced too.
		const el: HTMLAudioElement | null = this.current;
		if (turn !== this.turn || el === null) return false;
		this.wanted = true;
		if (this.lost !== null) return !this.failed;
		try {
			await el.play();
			return true;
		} catch {
			if (turn !== this.turn || el !== this.current) return this.playing;
			// The render is not there yet and is being asked for again: it plays when it comes.
			if (this.lost !== null || (el.error !== null && !this.failed))
				return true;
			this.wanted = false;
			return false;
		}
	}

	pause(): void {
		this.turn += 1;
		this.wanted = false;
		this.endBurst();
		this.current?.pause();
		this.notify();
	}

	seek(seconds: number): void {
		const time = Math.max(0, seconds);
		if (this.burst !== null) this.burst.at = time;
		if (this.lost !== null) this.lost = time;
		else if (this.current !== null) this.current.currentTime = time;
	}

	// A short burst of the render at `seconds`, for the drag of the playhead while it is stopped. A burst that is
	// still sounding is moved, not stacked. When it ends, the time is the one the playhead was put at.
	async scrub(seconds: number): Promise<void> {
		if (this.current === null || this.lost !== null || this.playing) return;
		this.turn += 1;
		const turn = this.turn;
		this.wanted = false;
		const at = Math.max(0, seconds);
		this.seek(at);
		try {
			await this.start();
		} catch {
			return;
		}
		const { gate, context } = this;
		const el: HTMLAudioElement | null = this.current;
		if (turn !== this.turn || el === null || this.lost !== null) return;
		if (gate === null || context === null) return;
		if (this.burst !== null && this.burst.timer !== null)
			clearTimeout(this.burst.timer);
		const burst: NonNullable<typeof this.burst> = { el, at, timer: null };
		this.burst = burst;
		el.currentTime = at;
		const now = context.currentTime;
		gate.gain.cancelScheduledValues(now);
		gate.gain.setValueAtTime(0, now);
		gate.gain.linearRampToValueAtTime(1, now + RAMP_S);
		await el.play().catch(() => undefined);
		if (this.burst !== burst) return;
		burst.timer = setTimeout(() => {
			const end = context.currentTime;
			gate.gain.setValueAtTime(1, end);
			gate.gain.linearRampToValueAtTime(0, end + RAMP_S);
			burst.timer = setTimeout(() => this.endBurst(), RAMP_S * 1000 * 2);
		}, BURST_MS);
	}

	// Stops the burst that sounds, puts its time back and opens the gate for what plays next.
	private endBurst(): void {
		const burst = this.burst;
		if (burst === null) return;
		if (burst.timer !== null) clearTimeout(burst.timer);
		burst.el.pause();
		burst.el.currentTime = burst.at;
		this.burst = null;
		this.gate?.gain.cancelScheduledValues(0);
		this.gate?.gain.setValueAtTime(1, this.context?.currentTime ?? 0);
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
		let open = true;
		return {
			level: () => tap.read(),
			hear: (on) => {
				route.gain.value = on ? 1 : 0;
			},
			close: () => {
				// A node that is disconnected twice throws.
				if (!open) return;
				open = false;
				tap.close();
				source.disconnect();
				route.disconnect();
			},
		};
	}

	// Lets everything go, the graph too. The engine can be used again after it, with a new graph.
	dispose(): void {
		this.clear();
		this.meter?.close();
		this.meter = null;
		this.hasMeter = false;
		this.gate = null;
		void this.context?.close().catch(() => undefined);
		this.context = null;
		this.ready = null;
	}
}
