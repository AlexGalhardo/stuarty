// The level tap of the Sound Editor (SDD-026 section 5.1, SDD-012 section 26.2). It hears the signal that is
// playing, or the microphone, and posts the highest absolute sample of every 1,024 frames. The page draws it as a
// bar. It is a picture of the signal, not a measurement: nothing here is stored, rounded to a figure or sent.
class MeterProcessor extends AudioWorkletProcessor {
	constructor() {
		super();
		this.peak = 0;
		this.frames = 0;
	}

	process(inputs) {
		const channels = inputs[0];
		for (const samples of channels) {
			for (let i = 0; i < samples.length; i++) {
				const level = Math.abs(samples[i]);
				if (level > this.peak) this.peak = level;
			}
		}
		this.frames += 128;
		if (this.frames >= 1024) {
			this.port.postMessage(this.peak);
			this.peak = 0;
			this.frames = 0;
		}
		return true;
	}
}

registerProcessor("stuarty-meter", MeterProcessor);
