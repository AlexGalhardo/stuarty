import { afterEach, beforeEach, describe, expect, test, vi } from "vitest";

import { AudioEngine, METER_MODULE } from "./audioEngine";

// A stand-in for an `audio` element: it keeps a time, plays and pauses, and says when it can play.
class FakeElement extends EventTarget {
	paused = true;
	error: unknown = null;
	ended = false;
	currentTime = 0;
	preload = "";
	src: string;
	released = false;

	constructor(url: string) {
		super();
		this.src = url;
	}

	play(): Promise<void> {
		this.paused = false;
		this.dispatchEvent(new Event("play"));
		return Promise.resolve();
	}

	pause(): void {
		this.paused = true;
		this.dispatchEvent(new Event("pause"));
	}

	removeAttribute(): void {
		this.released = true;
	}

	load(): void {}

	canPlay(): void {
		this.dispatchEvent(new Event("canplay"));
	}
}

class FakeParam {
	calls: string[] = [];
	value = 1;
	cancelScheduledValues(): void {
		this.calls.push("cancel");
	}
	setValueAtTime(v: number): void {
		this.calls.push(`set ${v}`);
	}
	linearRampToValueAtTime(v: number): void {
		this.calls.push(`ramp ${v}`);
	}
}

class FakeNode {
	gain = new FakeParam();
	connections: unknown[] = [];
	connect(to: FakeNode): FakeNode {
		this.connections.push(to);
		return to;
	}
	disconnect(): void {}
}

interface Built {
	engine: AudioEngine;
	elements: FakeElement[];
	context: {
		modules: string[];
		sources: FakeElement[];
		state: string;
		currentTime: number;
	};
}

function build(
	options: { worklet?: "ok" | "refused"; context?: "ok" | "throws" } = {},
): Built {
	const elements: FakeElement[] = [];
	const context = {
		modules: [] as string[],
		sources: [] as FakeElement[],
		state: "suspended",
		currentTime: 0,
		destination: new FakeNode(),
		createGain: () => new FakeNode(),
		createMediaElementSource: (el: FakeElement) => {
			context.sources.push(el);
			return new FakeNode();
		},
		audioWorklet: {
			addModule: (url: string) => {
				context.modules.push(url);
				return options.worklet === "refused"
					? Promise.reject(new Error("refused"))
					: Promise.resolve();
			},
		},
		resume: () => {
			context.state = "running";
			return Promise.resolve();
		},
		close: () => Promise.resolve(),
	};
	class FakeWorkletNode extends FakeNode {
		port: { onmessage: ((e: { data: number }) => void) | null } = {
			onmessage: null,
		};
		constructor() {
			super();
			workletNodes.push(this);
		}
	}
	const workletNodes: FakeWorkletNode[] = [];
	vi.stubGlobal("AudioWorkletNode", FakeWorkletNode);
	lastWorklets = workletNodes;
	const engine = new AudioEngine({
		createContext: () => {
			if (options.context === "throws") throw new Error("no audio");
			return context as unknown as AudioContext;
		},
		createElement: (url) => {
			const el = new FakeElement(url);
			elements.push(el);
			return el as unknown as HTMLAudioElement;
		},
	});
	return { engine, elements, context };
}

let lastWorklets: {
	port: { onmessage: ((e: { data: number }) => void) | null };
}[] = [];

beforeEach(() => {
	vi.useFakeTimers();
});

afterEach(() => {
	vi.useRealTimers();
	vi.unstubAllGlobals();
});

describe("the engine of the transport", () => {
	test("plays the render of the revision through one graph source, with the level module loaded", async () => {
		const { engine, elements, context } = build();
		engine.load("/preview?rev=1");
		expect(elements).toHaveLength(1);
		expect(await engine.play(2.5)).toBe(true);
		expect(context.modules).toEqual([METER_MODULE]);
		expect(context.sources).toEqual([elements[0]]);
		expect(context.state).toBe("running");
		expect(elements[0].currentTime).toBe(2.5);
		expect(engine.playing).toBe(true);
		engine.pause();
		expect(engine.playing).toBe(false);
	});

	test("an edit loads the new render next to the old one and takes over at its time without stopping", async () => {
		const { engine, elements } = build();
		engine.load("/preview?rev=1");
		await engine.play(0);
		elements[0].currentTime = 4.2;
		let updates = 0;
		engine.subscribe(() => updates++);

		engine.load("/preview?rev=2");
		expect(engine.updating).toBe(true);
		expect(elements).toHaveLength(2);
		// While the new render loads, the old one still plays.
		expect(engine.playing).toBe(true);
		expect(elements[0].released).toBe(false);

		elements[1].canPlay();
		expect(engine.updating).toBe(false);
		expect(elements[1].currentTime).toBe(4.2);
		expect(elements[1].paused).toBe(false);
		expect(elements[0].paused).toBe(true);
		expect(elements[0].released).toBe(true);
		expect(engine.playing).toBe(true);
		expect(updates).toBeGreaterThan(0);
	});

	test("a render that is replaced before it is ready is dropped, and the same url is not loaded twice", async () => {
		const { engine, elements } = build();
		engine.load("/preview?rev=1");
		await engine.play(0);
		engine.load("/preview?rev=2");
		engine.load("/preview?rev=2");
		expect(elements).toHaveLength(2);
		engine.load("/preview?rev=3");
		expect(elements[1].released).toBe(true);
		elements[1].canPlay();
		expect(engine.updating).toBe(true);
		elements[2].canPlay();
		expect(engine.updating).toBe(false);
		expect(elements[2].paused).toBe(false);
	});

	test("a paused player takes the new render over paused, at the same time", async () => {
		const { engine, elements } = build();
		engine.load("/preview?rev=1");
		elements[0].currentTime = 1.5;
		engine.load("/preview?rev=2");
		elements[1].canPlay();
		expect(elements[1].currentTime).toBe(1.5);
		expect(elements[1].paused).toBe(true);
		expect(engine.time).toBe(1.5);
	});

	test("a browser that refuses the level module still plays, with a bar of zero", async () => {
		const { engine, elements } = build({ worklet: "refused" });
		engine.load("/preview?rev=1");
		expect(await engine.play(0)).toBe(true);
		expect(elements[0].paused).toBe(false);
		expect(engine.level()).toBe(0);
	});

	test("a browser with no audio context still plays the element", async () => {
		const { engine, elements } = build({ context: "throws" });
		engine.load("/preview?rev=1");
		expect(await engine.play(0)).toBe(true);
		expect(elements[0].paused).toBe(false);
	});

	test("the level is the highest peak heard, falls on every reading and never passes one", async () => {
		const { engine } = build();
		engine.load("/preview?rev=1");
		await engine.play(0);
		const node = lastWorklets[0];
		node.port.onmessage?.({ data: 0.5 });
		expect(engine.level()).toBe(0.5);
		const second = engine.level();
		expect(second).toBeLessThan(0.5);
		expect(second).toBeGreaterThan(0);
		node.port.onmessage?.({ data: 4 });
		expect(engine.level()).toBe(1);
	});

	test("a scrub is a burst of the render at the point, with ramps, that stops by itself", async () => {
		const { engine, elements } = build();
		engine.load("/preview?rev=1");
		await engine.scrub(7);
		expect(elements[0].currentTime).toBe(7);
		expect(elements[0].paused).toBe(false);
		await vi.advanceTimersByTimeAsync(200);
		expect(elements[0].paused).toBe(true);
	});

	test("a scrub does not cut a player that is playing", async () => {
		const { engine, elements } = build();
		engine.load("/preview?rev=1");
		await engine.play(1);
		elements[0].currentTime = 3;
		await engine.scrub(9);
		expect(elements[0].currentTime).toBe(3);
		expect(elements[0].paused).toBe(false);
	});

	test("seek moves the time and never below zero", () => {
		const { engine } = build();
		engine.load("/preview?rev=1");
		engine.seek(12);
		expect(engine.time).toBe(12);
		engine.seek(-3);
		expect(engine.time).toBe(0);
	});

	test("dispose releases the elements and lets the same url load again", () => {
		const { engine, elements } = build();
		engine.load("/preview?rev=1");
		engine.dispose();
		expect(elements[0].released).toBe(true);
		engine.load("/preview?rev=1");
		expect(elements).toHaveLength(2);
	});
});

describe("the microphone of a take", () => {
	function stream(): MediaStream {
		return {} as MediaStream;
	}

	test("opens a level tap and a route to the output that is closed until it is asked for", async () => {
		const built = build();
		const routes: FakeNode[] = [];
		const context = built.context as unknown as {
			createMediaStreamSource: () => FakeNode;
			createGain: () => FakeNode;
		};
		const made = context.createGain;
		context.createGain = () => {
			const node = made();
			routes.push(node);
			return node;
		};
		context.createMediaStreamSource = () => new FakeNode();
		built.engine.load("/preview?rev=1");

		const input = await built.engine.openInput(stream());
		expect(input).not.toBeNull();
		const route = routes[routes.length - 1];
		expect(route.gain.value).toBe(0);
		input?.hear(true);
		expect(route.gain.value).toBe(1);
		input?.hear(false);
		expect(route.gain.value).toBe(0);

		const tap = lastWorklets[lastWorklets.length - 1];
		tap.port.onmessage?.({ data: 0.25 });
		expect(input?.level()).toBe(0.25);
		input?.close();
		expect(tap.port.onmessage).toBeNull();
	});

	test("gives no input when the level module is not there", async () => {
		const built = build({ worklet: "refused" });
		(
			built.context as unknown as { createMediaStreamSource: () => FakeNode }
		).createMediaStreamSource = () => new FakeNode();
		expect(await built.engine.openInput(stream())).toBeNull();
	});
});

describe("a render the server refuses", () => {
	test("a new render that fails is asked for again, and the old one keeps playing meanwhile", async () => {
		const { engine, elements } = build();
		engine.load("/preview?rev=1");
		await engine.play(0);
		engine.load("/preview?rev=2");
		elements[1].dispatchEvent(new Event("error"));
		expect(elements[1].released).toBe(true);
		expect(engine.playing).toBe(true);
		expect(engine.failed).toBe(false);

		await vi.advanceTimersByTimeAsync(800);
		expect(elements).toHaveLength(3);
		expect(engine.updating).toBe(true);
		elements[2].canPlay();
		expect(engine.updating).toBe(false);
		expect(engine.playing).toBe(true);
		expect(elements[0].released).toBe(true);
	});

	test("after three tries it says so, and a press of play asks for the render again", async () => {
		const { engine, elements } = build();
		engine.load("/preview?rev=1");
		engine.load("/preview?rev=2");
		for (let i = 1; i <= 4; i++) {
			elements[i].dispatchEvent(new Event("error"));
			await vi.advanceTimersByTimeAsync(800 * i);
		}
		expect(engine.failed).toBe(true);
		expect(engine.updating).toBe(false);
		expect(elements).toHaveLength(5);

		expect(await engine.play(0)).toBe(true);
		expect(engine.failed).toBe(false);
		expect(elements).toHaveLength(6);
		expect(elements[5].paused).toBe(false);
	});

	test("the first render that fails is made again, and plays if a person had pressed play", async () => {
		const { engine, elements } = build();
		engine.load("/preview?rev=1");
		await engine.play(1.5);
		elements[0].dispatchEvent(new Event("error"));
		await vi.advanceTimersByTimeAsync(800);
		expect(elements).toHaveLength(2);
		expect(elements[1].currentTime).toBe(1.5);
		expect(elements[1].paused).toBe(false);
	});

	test("a render that was replaced does not come back from its own failure", async () => {
		const { engine, elements } = build();
		engine.load("/preview?rev=1");
		engine.load("/preview?rev=2");
		engine.load("/preview?rev=3");
		elements[1].dispatchEvent(new Event("error"));
		await vi.advanceTimersByTimeAsync(5000);
		expect(elements).toHaveLength(3);
	});
});

describe("play pressed while the render fails", () => {
	test("it is playing as far as the page is concerned, and starts when the render comes", async () => {
		const { engine, elements } = build();
		engine.load("/preview?rev=1");
		elements[0].error = { code: 4 };
		elements[0].play = () => Promise.reject(new Error("NotSupportedError"));
		expect(await engine.play(2)).toBe(true);
		elements[0].dispatchEvent(new Event("error"));
		expect(engine.playing).toBe(true);

		await vi.advanceTimersByTimeAsync(800);
		await vi.advanceTimersByTimeAsync(0);
		expect(elements).toHaveLength(2);
		expect(elements[1].currentTime).toBe(2);
		expect(elements[1].paused).toBe(false);
	});

	test("a pause cancels what was wanted", async () => {
		const { engine, elements } = build();
		engine.load("/preview?rev=1");
		elements[0].error = { code: 4 };
		elements[0].play = () => Promise.reject(new Error("NotSupportedError"));
		await engine.play(0);
		elements[0].dispatchEvent(new Event("error"));
		engine.pause();
		expect(engine.playing).toBe(false);
		await vi.advanceTimersByTimeAsync(800);
		expect(elements[1].paused).toBe(true);
	});

	test("the render of an edit that comes instead plays from the same time", async () => {
		const { engine, elements } = build();
		engine.load("/preview?rev=1");
		await engine.play(0);
		elements[0].currentTime = 4;
		// As a browser does: an element with no source forgets its time.
		elements[0].load = () => {
			elements[0].currentTime = 0;
		};
		elements[0].dispatchEvent(new Event("error"));
		expect(engine.time).toBe(4);

		engine.load("/preview?rev=2");
		expect(engine.playing).toBe(true);
		elements[1].canPlay();
		expect(elements[1].currentTime).toBe(4);
		expect(elements[1].paused).toBe(false);

		await vi.advanceTimersByTimeAsync(5000);
		expect(elements).toHaveLength(2);
	});

	test("a player that the browser paused is not started by a render that comes later", async () => {
		const { engine, elements } = build();
		engine.load("/preview?rev=1");
		await engine.play(0);
		elements[0].pause();
		elements[0].dispatchEvent(new Event("error"));
		expect(engine.playing).toBe(false);
		await vi.advanceTimersByTimeAsync(800);
		expect(elements[1].paused).toBe(true);
	});

	test("the old render that stops loading while the new one comes does not lose the place", async () => {
		const { engine, elements } = build();
		engine.load("/preview?rev=1");
		await engine.play(0);
		elements[0].currentTime = 6;
		elements[0].load = () => {
			elements[0].currentTime = 0;
		};
		engine.load("/preview?rev=2");
		elements[0].dispatchEvent(new Event("error"));
		expect(engine.playing).toBe(true);
		expect(engine.time).toBe(6);
		elements[1].canPlay();
		expect(elements[1].currentTime).toBe(6);
		expect(elements[1].paused).toBe(false);
	});
});

describe("a burst of the playhead, and what happens next to it", () => {
	test("is not playing for the page, moves with the playhead and leaves the time where it was put", async () => {
		const { engine, elements } = build();
		engine.load("/preview?rev=1");
		let heard = false;
		engine.subscribe(() => {
			heard = heard || engine.playing;
		});
		await engine.scrub(7);
		expect(elements[0].paused).toBe(false);
		elements[0].currentTime = 7.05;
		await engine.scrub(8);
		expect(elements[0].currentTime).toBe(8);
		elements[0].currentTime = 8.09;
		await vi.advanceTimersByTimeAsync(200);
		expect(elements[0].paused).toBe(true);
		expect(engine.time).toBe(8);
		expect(heard).toBe(false);
	});

	test("a press of play at any moment of it plays and is not stopped by it", async () => {
		for (const after of [0, 79, 81, 85]) {
			const { engine, elements } = build();
			engine.load("/preview?rev=1");
			await engine.scrub(7);
			await vi.advanceTimersByTimeAsync(after);
			expect(await engine.play(2)).toBe(true);
			await vi.advanceTimersByTimeAsync(500);
			expect(elements[0].paused, `${after} ms after the burst`).toBe(false);
			expect(elements[0].currentTime).toBe(2);
		}
	});

	test("a press of play right after it was asked for wins, and so does a pause", async () => {
		const { engine, elements } = build();
		engine.load("/preview?rev=1");
		const scrub = engine.scrub(7);
		await engine.play(2);
		await scrub;
		await vi.advanceTimersByTimeAsync(500);
		expect(elements[0].paused).toBe(false);
		expect(elements[0].currentTime).toBe(2);

		const again = engine.play();
		engine.pause();
		expect(await again).toBe(false);
		expect(elements[0].paused).toBe(true);
	});

	test("the render of an edit that is ready during it does not start to play", async () => {
		const { engine, elements } = build();
		engine.load("/preview?rev=1");
		await engine.scrub(7);
		engine.load("/preview?rev=2");
		elements[1].canPlay();
		await vi.advanceTimersByTimeAsync(500);
		expect(elements[1].paused).toBe(true);
		expect(engine.time).toBe(7);
	});
});

describe("what the engine holds and lets go", () => {
	test("the render that takes over while play waits for the graph is the one that plays", async () => {
		const { engine, elements } = build();
		engine.load("/preview?rev=1");
		engine.load("/preview?rev=2");
		const played = engine.play(3);
		elements[1].canPlay();
		expect(await played).toBe(true);
		expect(elements[1].paused).toBe(false);
		expect(elements[1].currentTime).toBe(3);
		expect(elements[0].paused).toBe(true);
	});

	test("the source of a render that was replaced leaves the graph", async () => {
		const { engine, elements, context } = build();
		const cut: FakeNode[] = [];
		(
			context as unknown as { createMediaElementSource: () => FakeNode }
		).createMediaElementSource = () => {
			const node = new FakeNode();
			node.disconnect = () => {
				cut.push(node);
			};
			return node;
		};
		engine.load("/preview?rev=1");
		await engine.play(0);
		engine.load("/preview?rev=2");
		expect(cut).toHaveLength(0);
		elements[1].canPlay();
		expect(cut).toHaveLength(1);
		engine.dispose();
		expect(cut).toHaveLength(2);
	});

	test("a sound with nothing to play has no render, and the next one is the source again", async () => {
		const { engine, elements } = build();
		engine.load("/preview?rev=1");
		await engine.play(5);
		engine.clear();
		expect(elements[0].released).toBe(true);
		expect(engine.playing).toBe(false);
		expect(engine.time).toBe(0);
		expect(await engine.play(0)).toBe(false);
		engine.load("/preview?rev=3");
		expect(engine.updating).toBe(false);
		expect(await engine.play(0)).toBe(true);
	});

	test("a context that never starts does not hold the player or a take", async () => {
		const { engine, context } = build();
		const suspended = context as unknown as {
			resume: () => Promise<void>;
			createMediaStreamSource: () => FakeNode;
		};
		suspended.resume = () => new Promise(() => {});
		suspended.createMediaStreamSource = () => new FakeNode();
		engine.load("/preview?rev=1");
		expect(await engine.play(0)).toBe(true);
		expect(await engine.openInput({} as MediaStream)).not.toBeNull();
	});

	test("an engine that is disposed of while its graph is made makes nothing more, and can be used again", async () => {
		const { engine, context } = build();
		const closed = vi.fn(() => Promise.resolve());
		(context as unknown as { close: () => Promise<void> }).close = closed;
		const opened = engine.openInput({} as MediaStream);
		engine.dispose();
		expect(await opened).toBeNull();
		expect(closed).toHaveBeenCalledTimes(1);
		expect(lastWorklets).toHaveLength(0);
		engine.dispose();

		engine.load("/preview?rev=1");
		expect(await engine.play(0)).toBe(true);
		expect(lastWorklets).toHaveLength(1);
	});

	test("an input that is closed twice is closed once", async () => {
		const built = build();
		const cut = vi.fn();
		(
			built.context as unknown as { createMediaStreamSource: () => FakeNode }
		).createMediaStreamSource = () => {
			const node = new FakeNode();
			node.disconnect = cut;
			return node;
		};
		const input = await built.engine.openInput({} as MediaStream);
		input?.close();
		const once = cut.mock.calls.length;
		input?.close();
		expect(cut).toHaveBeenCalledTimes(once);
	});
});
