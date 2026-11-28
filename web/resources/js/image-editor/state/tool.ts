import { useStore } from "zustand";
import { createStore } from "zustand/vanilla";

// The tool the pointer of the canvas has (epic 114): select and move layers, paint a brush mask, or stamp a spot
// heal. It is a setting of the screen, never a result of an edit: what a stroke or a stamp makes is sent as a
// command and the answer of the server is what is drawn next.

export type Tool = "select" | "brush" | "heal";

// How a brush stroke acts on the mask: it reveals the layer where it passes, or hides it.
export type BrushMode = "reveal" | "hide";

export interface ToolState {
	tool: Tool;
	// The brush, in thousandths of the shorter side of the layer, as layer.mask_set takes it.
	brushRadius: number;
	brushFeather: number;
	brushMode: BrushMode;
	// The spot heal: the radius and the feather in pixels of the source, and the disc to copy (in pixels of the
	// source) once the person has chosen it with Alt and a click.
	healRadius: number;
	healFeather: number;
	healSource: { layerId: string; x: number; y: number } | null;
	setTool(tool: Tool): void;
	setBrush(
		patch: Partial<
			Pick<ToolState, "brushRadius" | "brushFeather" | "brushMode">
		>,
	): void;
	setHeal(patch: Partial<Pick<ToolState, "healRadius" | "healFeather">>): void;
	setHealSource(source: ToolState["healSource"]): void;
}

export const toolStore = createStore<ToolState>((set) => ({
	tool: "select",
	brushRadius: 60,
	brushFeather: 20,
	brushMode: "reveal",
	healRadius: 24,
	healFeather: 8,
	healSource: null,
	setTool: (tool) => set({ tool, healSource: null }),
	setBrush: (patch) => set(patch),
	setHeal: (patch) => set(patch),
	setHealSource: (healSource) => set({ healSource }),
}));

export function useTool<T>(selector: (state: ToolState) => T): T {
	return useStore(toolStore, selector);
}
