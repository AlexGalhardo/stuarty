// The keyboard of the Sound Editor (SDD-012 section 26.2): which command a key stands for. The page sends the
// command; nothing here changes the document.

export type Shortcut =
	| "play"
	| "split"
	| "undo"
	| "redo"
	| "marker"
	| "back"
	| "forward"
	| "back_far"
	| "forward_far";

export interface KeyLike {
	key: string;
	ctrlKey: boolean;
	metaKey: boolean;
	shiftKey: boolean;
	altKey: boolean;
}

export function shortcutOf(event: KeyLike): Shortcut | null {
	const mod = event.ctrlKey || event.metaKey;
	if (event.altKey) return null;
	if (mod) {
		if (event.key.toLowerCase() === "z")
			return event.shiftKey ? "redo" : "undo";
		return null;
	}
	switch (event.key) {
		case " ":
			return event.shiftKey ? null : "play";
		case "s":
		case "S":
			return event.shiftKey ? null : "split";
		case "m":
		case "M":
			return event.shiftKey ? null : "marker";
		case "ArrowLeft":
			return event.shiftKey ? "back_far" : "back";
		case "ArrowRight":
			return event.shiftKey ? "forward_far" : "forward";
	}
	return null;
}

// A key typed into a field, a menu or a dialog belongs to it, not to the editor; Space and the arrows also belong
// to a focused button, slider or clip, which use them.
export function belongsToAControl(
	target: EventTarget | null,
	shortcut: Shortcut,
): boolean {
	if (!(target instanceof Element)) return false;
	const typing =
		'input, textarea, select, [contenteditable="true"], [role="dialog"], [role="menu"]';
	const pressing = `${typing}, button, [role="slider"]`;
	const own =
		shortcut === "play" ||
		shortcut.startsWith("back") ||
		shortcut.startsWith("forward");
	return target.closest(own ? pressing : typing) !== null;
}

// How far an arrow moves the playhead: one pixel of the time line at the zoom, ten with Shift; in samples.
export function nudgeSamples(rate: number, zoom: number, far: boolean): number {
	return Math.max(1, Math.round(((far ? 10 : 1) / zoom) * rate));
}
