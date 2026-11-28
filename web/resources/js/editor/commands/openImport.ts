import type { EditorRuntime } from "../state/runtime";

// Asks the library to show its import controls (Mod+I and the menu): they are folded under the button of its header.
export const OPEN_IMPORT_EVENT = "stuarty:open-import";

// Mod+I and the menu: shows the library and goes to its import control, the
// native chooser of the desktop shell or else the button that chooses files.
export function openImport(runtime: EditorRuntime): void {
	runtime.uiWriter.showLeftTab("library");
	requestAnimationFrame(() => {
		window.dispatchEvent(new Event(OPEN_IMPORT_EVENT));
		requestAnimationFrame(focusImport);
	});
}

function focusImport(): void {
	const choose = document.querySelector<HTMLElement>("[data-import-choose]");
	if (choose === null) return;
	// The desktop shell opens its native chooser at once; a browser needs a click of the person to open its own, so
	// it gets the focus.
	if (typeof window.vukemDesktop?.pickFiles === "function") choose.click();
	else choose.focus();
}
