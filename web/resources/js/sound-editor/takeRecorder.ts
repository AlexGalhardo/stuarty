import type { AudioEngine, InputTap } from "./audioEngine";

// The seconds counted before a take starts, so the person is ready when it does.
const COUNT_IN = 3;

// opening: the browser asks for the microphone; counting: it is open and the count-in runs.
export type TakePhase = "idle" | "opening" | "counting" | "recording";

export interface TakeHooks {
	// The take starts now: where the mix plays from under it, in seconds (null for no mix), and what gets its bytes.
	begin(): { mixFrom: number | null; done(take: Blob): void };
}

export interface TakeDeps {
	// The seconds counted before the take starts; 0 starts it at once.
	countIn?: number;
	openMicrophone?: () => Promise<MediaStream>;
	createRecorder?: (stream: MediaStream) => MediaRecorder;
}

type Player = Pick<AudioEngine, "openInput" | "play" | "pause">;

function stopTracks(stream: MediaStream): void {
	for (const track of stream.getTracks()) track.stop();
}

// One take at a time from the microphone (SDD-012 section 26.2). It owns the microphone from the moment the browser
// gives it: whatever ends the take (the button, the count-in that is stopped, a device that is unplugged, a recorder
// the browser refuses, the page that closes) lets the microphone and its graph go.
export class TakeRecorder {
	private readonly engine: Player | null;
	private readonly hooks: TakeHooks;
	private readonly deps: Required<TakeDeps>;
	private readonly listeners = new Set<() => void>();
	private stream: MediaStream | null = null;
	private input: InputTap | null = null;
	private recorder: MediaRecorder | null = null;
	private timer: ReturnType<typeof setInterval> | null = null;
	private mixStarted = false;
	private hearing = false;
	// Changes when a take ends: a microphone that opens for an older one is closed at once.
	private session = 0;
	phase: TakePhase = "idle";
	count = 0;
	denied = false;

	// With no engine (the launcher, which has no mix) the take has no bar, and nothing plays under it.
	constructor(engine: Player | null, hooks: TakeHooks, deps: TakeDeps = {}) {
		this.engine = engine;
		this.hooks = hooks;
		this.deps = {
			countIn: deps.countIn ?? COUNT_IN,
			openMicrophone:
				deps.openMicrophone ??
				(() => navigator.mediaDevices.getUserMedia({ audio: true })),
			createRecorder:
				deps.createRecorder ?? ((stream) => new MediaRecorder(stream)),
		};
	}

	// True while the bar of the microphone has something to show.
	get listening(): boolean {
		return this.input !== null;
	}

	level(): number {
		return this.input?.level() ?? 0;
	}

	subscribe(listener: () => void): () => void {
		this.listeners.add(listener);
		return () => this.listeners.delete(listener);
	}

	private set(phase: TakePhase): void {
		this.phase = phase;
		for (const listener of this.listeners) listener();
	}

	// Routes the microphone to the output, off until it is asked for.
	hear(on: boolean): void {
		this.hearing = on;
		this.input?.hear(on);
	}

	// The microphone is opened first, so a refusal is known before the count-in; the take starts when it ends.
	async start(): Promise<void> {
		if (this.phase !== "idle") return;
		const session = this.session;
		this.denied = false;
		this.set("opening");
		let stream: MediaStream;
		try {
			stream = await this.deps.openMicrophone();
		} catch {
			if (session === this.session) this.refuse();
			return;
		}
		if (session !== this.session) {
			stopTracks(stream);
			return;
		}
		this.stream = stream;
		const input =
			(await this.engine?.openInput(stream).catch(() => null)) ?? null;
		if (session !== this.session) {
			input?.close();
			return;
		}
		this.input = input;
		input?.hear(this.hearing);
		if (this.deps.countIn === 0) {
			this.record(stream);
			return;
		}
		this.count = this.deps.countIn;
		this.timer = setInterval(() => {
			this.count -= 1;
			if (this.count > 0) this.set("counting");
			else this.record(stream);
		}, 1000);
		this.set("counting");
	}

	private record(stream: MediaStream): void {
		this.stopCounting();
		const chunks: Blob[] = [];
		let recorder: MediaRecorder;
		try {
			recorder = this.deps.createRecorder(stream);
			recorder.start();
		} catch {
			this.refuse();
			return;
		}
		const { mixFrom, done } = this.hooks.begin();
		recorder.ondataavailable = (event) => chunks.push(event.data);
		recorder.onstop = () => {
			// It also stops by itself, when the microphone is unplugged or its permission is taken back.
			if (this.recorder === recorder) this.end();
			done(new Blob(chunks, { type: recorder.mimeType }));
		};
		this.recorder = recorder;
		this.set("recording");
		if (mixFrom !== null && this.engine !== null) {
			this.mixStarted = true;
			void this.engine.play(mixFrom);
		}
	}

	private refuse(): void {
		this.denied = true;
		this.end();
	}

	private stopCounting(): void {
		if (this.timer !== null) clearInterval(this.timer);
		this.timer = null;
	}

	// Ends the take and throws away what was recorded: the page that would use it is closed.
	discard(): void {
		if (this.recorder !== null) this.recorder.onstop = null;
		this.stop();
	}

	// Ends the take: what was recorded goes to `done`, and a count-in that is stopped leaves nothing.
	stop(): void {
		const recorder = this.recorder;
		this.recorder = null;
		// The tracks end after the recorder was told to stop, so it keeps what it heard.
		if (recorder !== null && recorder.state !== "inactive") recorder.stop();
		this.end();
	}

	private end(): void {
		this.session += 1;
		this.stopCounting();
		this.recorder = null;
		if (this.mixStarted) this.engine?.pause();
		this.mixStarted = false;
		this.input?.close();
		this.input = null;
		if (this.stream !== null) stopTracks(this.stream);
		this.stream = null;
		this.set("idle");
	}
}
