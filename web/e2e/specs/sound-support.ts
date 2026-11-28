import { expect, type Page } from "@playwright/test";

// What the specs of the Sound Editor share: a real tone, a studio opened on it, and the time on the transport.

// A mono 16-bit WAV of a tone with a slow beat, so it has loudness and a spectrum worth measuring.
export function tone(seconds: number, rate = 48000): Buffer {
	const frames = seconds * rate;
	const data = Buffer.alloc(frames * 2);
	for (let i = 0; i < frames; i++) {
		const envelope = 0.5 + 0.5 * Math.sin((2 * Math.PI * 2 * i) / rate);
		const sample = Math.sin((2 * Math.PI * 440 * i) / rate) * 0.4 * envelope;
		data.writeInt16LE(Math.round(sample * 32767), i * 2);
	}
	const header = Buffer.alloc(44);
	header.write("RIFF", 0);
	header.writeUInt32LE(36 + data.length, 4);
	header.write("WAVEfmt ", 8);
	header.writeUInt32LE(16, 16);
	header.writeUInt16LE(1, 20);
	header.writeUInt16LE(1, 22);
	header.writeUInt32LE(rate, 24);
	header.writeUInt32LE(rate * 2, 28);
	header.writeUInt16LE(2, 32);
	header.writeUInt16LE(16, 34);
	header.write("data", 36);
	header.writeUInt32LE(data.length, 40);
	return Buffer.concat([header, data]);
}

// A sound with one clip, opened in the studio.
export async function openTone(page: Page): Promise<void> {
	await page.goto("/edit-sound");
	await page.getByTestId("edit-sound-file-input").setInputFiles({
		name: "voice.wav",
		mimeType: "audio/wav",
		buffer: tone(6),
	});
	await page.waitForURL(/\/edit-sound\/aud_/, { timeout: 60_000 });
	await expect(page.getByTestId("sound-clip").first()).toBeVisible();
}

export const seconds = async (page: Page): Promise<number> => {
	const text = (await page.getByTestId("sound-time").textContent()) ?? "0:00";
	const [minutes, rest] = text.split(":");
	return Number(minutes) * 60 + Number(rest);
};
