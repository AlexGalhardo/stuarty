// The stream of one microphone or camera that a person looks at or listens to before recording. It is asked for
// only on a click, is never stored, and its tracks stop on every way out: a second click, a new device, the start
// of a recording, leaving the page, and an answer of the browser that arrives after any of them.

export interface DeviceState {
	stream: MediaStream | null;
	// the browser was asked and has not answered
	asking: boolean;
	denied: boolean;
}

export const DEVICE_OFF: DeviceState = {
	stream: null,
	asking: false,
	denied: false,
};

function stopTracks(stream: MediaStream | null): void {
	for (const track of stream?.getTracks() ?? []) track.stop();
}

export class DeviceCheck {
	private state: DeviceState = DEVICE_OFF;
	// each request has a number, and a release moves it on, so a late answer is known to be late
	private request = 0;

	constructor(
		private readonly ask: () => Promise<MediaStream>,
		private readonly onChange: (state: DeviceState) => void,
	) {}

	private set(state: DeviceState): void {
		this.state = state;
		this.onChange(state);
	}

	async start(): Promise<void> {
		this.release();
		const request = this.request;
		this.set({ stream: null, asking: true, denied: false });
		try {
			const stream = await this.ask();
			if (request !== this.request) {
				stopTracks(stream);
				return;
			}
			// the device was unplugged, or the person took the permission back
			for (const track of stream.getTracks()) {
				track.addEventListener("ended", () => {
					if (request === this.request) this.release();
				});
			}
			this.set({ stream, asking: false, denied: false });
		} catch {
			if (request === this.request) {
				this.set({ stream: null, asking: false, denied: true });
			}
		}
	}

	release(): void {
		this.request += 1;
		stopTracks(this.state.stream);
		if (this.state !== DEVICE_OFF) this.set(DEVICE_OFF);
	}
}
