// Canonical editor shortcut table used by the documentation generator (site/scripts/shortcuts-reference.ts)
// and kept aligned with web/resources/lang/en.json (ui.editor.shortcuts.rows.<id>).

export type Scope = "global" | "timeline" | "preview" | "text";

export interface Shortcut {
	id: string;
	scope: Scope;
	keys: string;
	classic?: string;
	aliases?: string;
	action: string;
	fixed?: true;
}

export const SHORTCUTS: readonly Shortcut[] = [
	{ id: "play_pause", scope: "preview", keys: "Space", action: "surface.play_pause" },
	{ id: "shuttle_back", scope: "preview", keys: "J", action: "surface.shuttle" },
	{ id: "pause", scope: "preview", keys: "K", action: "surface.shuttle" },
	{ id: "shuttle_play", scope: "preview", keys: "L", action: "surface.shuttle" },
	{ id: "step_back", scope: "timeline", keys: "Left", action: "surface.step_frame" },
	{ id: "step_forward", scope: "timeline", keys: "Right", action: "surface.step_frame" },
	{ id: "step_second_back", scope: "timeline", keys: "Shift+Left", aliases: "PageDown", action: "surface.step_second" },
	{ id: "step_second_forward", scope: "timeline", keys: "Shift+Right", aliases: "PageUp", action: "surface.step_second" },
	{ id: "go_start", scope: "timeline", keys: "Home", action: "surface.go_to_edge" },
	{ id: "go_end", scope: "timeline", keys: "End", action: "surface.go_to_edge" },
	{ id: "prev_cut", scope: "timeline", keys: "Up", action: "surface.next_cut" },
	{ id: "next_cut", scope: "timeline", keys: "Down", action: "surface.next_cut" },
	{ id: "prev_marker", scope: "timeline", keys: "Alt+Shift+M, Mod+Shift+Left", action: "surface.next_marker" },
	{ id: "next_marker", scope: "timeline", keys: "Shift+M, Mod+Shift+Right", action: "surface.next_marker" },
	{ id: "marker", scope: "timeline", keys: "M", action: "toggleMarkerAtPlayhead" },
	{ id: "range_in", scope: "timeline", keys: "I", action: "surface.range" },
	{ id: "range_out", scope: "timeline", keys: "O", action: "surface.range" },
	{ id: "range_select", scope: "timeline", keys: "Shift+X", action: "surface.range" },
	{ id: "range_clear", scope: "timeline", keys: "Alt+X, Mod+Shift+X", action: "surface.range" },
	{ id: "tool_blade", scope: "timeline", keys: "B", classic: "C", action: "surface.tool" },
	{ id: "tool_select", scope: "timeline", keys: "A", classic: "V", action: "surface.tool" },
	{ id: "split", scope: "timeline", keys: "Mod+B", classic: "S", action: "splitAtPlayhead" },
	{ id: "split_all", scope: "timeline", keys: "Mod+Shift+B", classic: "Shift+S", action: "splitAllAtPlayhead" },
	{ id: "trim_start", scope: "timeline", keys: "Q", action: "trimToPlayhead" },
	{ id: "trim_end", scope: "timeline", keys: "W", action: "trimToPlayhead" },
	{ id: "slide_back", scope: "timeline", keys: "Mod+Alt+Left", action: "slideItems" },
	{ id: "slide_forward", scope: "timeline", keys: "Mod+Alt+Right", action: "slideItems" },
	{ id: "roll_back", scope: "timeline", keys: "Mod+Alt+Shift+Left", action: "rollItems" },
	{ id: "roll_forward", scope: "timeline", keys: "Mod+Alt+Shift+Right", action: "rollItems" },
	{ id: "slip_back", scope: "timeline", keys: "Alt+,", action: "slipItems" },
	{ id: "slip_forward", scope: "timeline", keys: "Alt+.", action: "slipItems" },
	{ id: "select_left", scope: "timeline", keys: "[", action: "surface.select_side" },
	{ id: "select_right", scope: "timeline", keys: "]", action: "surface.select_side" },
	{ id: "undo", scope: "global", keys: "Mod+Z", action: "undo" },
	{ id: "redo", scope: "global", keys: "Mod+Shift+Z, Mod+Y", action: "redo" },
	{ id: "zoom_in", scope: "timeline", keys: "Mod+=", aliases: "+, Mod++, =", action: "surface.zoom" },
	{ id: "zoom_out", scope: "timeline", keys: "Mod+-", aliases: "-", action: "surface.zoom" },
	{ id: "zoom_fit", scope: "timeline", keys: "Shift+Z", classic: "\\", action: "surface.zoom" },
	{ id: "zoom_wheel", scope: "timeline", keys: "Mod+Wheel", action: "surface.zoom", fixed: true },
	{ id: "delete", scope: "timeline", keys: "Delete, Backspace", action: "deleteSelection" },
	{ id: "ripple_delete", scope: "timeline", keys: "Shift+Delete", action: "deleteSelection" },
	{ id: "duplicate", scope: "timeline", keys: "Mod+D", action: "duplicateSelection" },
	{ id: "copy", scope: "timeline", keys: "Mod+C", action: "surface.clipboard" },
	{ id: "cut", scope: "timeline", keys: "Mod+X", action: "surface.clipboard" },
	{ id: "paste", scope: "timeline", keys: "Mod+V", action: "surface.clipboard" },
	{ id: "volume_up", scope: "timeline", keys: "Mod+.", action: "adjustVolume" },
	{ id: "volume_down", scope: "timeline", keys: "Mod+,", action: "adjustVolume" },
	{ id: "add_caption", scope: "timeline", keys: "C", classic: "Shift+C", action: "addCaption" },
	{ id: "add_text", scope: "timeline", keys: "T", classic: "Shift+T", action: "addText" },
	{ id: "rename", scope: "timeline", keys: "F2", action: "renameItem" },
	{ id: "toggle_enabled", scope: "timeline", keys: "V", classic: "Shift+E", action: "toggleEnabled" },
	{ id: "link", scope: "timeline", keys: "~", action: "toggleLink" },
	{ id: "extract_audio", scope: "timeline", keys: "Mod+Shift+S", action: "extractAudio" },
	{ id: "toggle_magnet", scope: "timeline", keys: "P", action: "toggleMagnet" },
	{ id: "copy_attributes", scope: "timeline", keys: "Mod+Shift+C", action: "copyAttributes" },
	{ id: "paste_attributes", scope: "timeline", keys: "Mod+Shift+V", action: "pasteAttributes" },
	{ id: "toggle_snap", scope: "timeline", keys: "N", action: "surface.toggle_snap" },
	{ id: "keyframe_panel", scope: "global", keys: "Alt+K", action: "surface.keyframe_panel" },
	{ id: "speed_curve", scope: "global", keys: "Shift+B", action: "surface.speed_curve" },
	{ id: "scroll", scope: "timeline", keys: "Wheel, Alt+Wheel", action: "surface.scroll", fixed: true },
	{ id: "preview_fit", scope: "global", keys: "Alt+Shift+Z", action: "surface.preview_zoom" },
	{ id: "preview_zoom_in", scope: "global", keys: "Alt+Shift+=", action: "surface.preview_zoom" },
	{ id: "preview_zoom_out", scope: "global", keys: "Alt+Shift+-", action: "surface.preview_zoom" },
	{ id: "import", scope: "global", keys: "Mod+I", action: "surface.import" },
	{ id: "export", scope: "global", keys: "Mod+E", action: "surface.export" },
	{ id: "save", scope: "global", keys: "Mod+S", action: "surface.saved" },
	{ id: "palette", scope: "text", keys: "Mod+K", action: "surface.palette" },
	{ id: "find", scope: "text", keys: "Mod+F", action: "surface.find" },
	{ id: "panel_library", scope: "global", keys: "Alt+1", action: "surface.toggle_panel" },
	{ id: "panel_inspector", scope: "global", keys: "Alt+2", action: "surface.toggle_panel" },
	{ id: "panel_history", scope: "global", keys: "Alt+3", action: "surface.toggle_panel" },
	{ id: "select_all", scope: "timeline", keys: "Mod+A", action: "surface.select_all" },
	{ id: "cancel", scope: "global", keys: "Esc", action: "surface.cancel", fixed: true },
	{ id: "next_landmark", scope: "global", keys: "F6", action: "surface.next_landmark" },
	{ id: "prev_landmark", scope: "global", keys: "Shift+F6", action: "surface.next_landmark" },
	{ id: "grid_keys", scope: "timeline", keys: "Timeline grid keys", action: "surface.grid_keys", fixed: true },
	{ id: "cheat_sheet", scope: "global", keys: "?", action: "surface.cheat_sheet" },
];

export const BINDING_IDS: readonly string[] = SHORTCUTS.filter((row) => row.fixed !== true).map((row) => row.id);

export function displayCombo(combo: string, mac: boolean): string {
	return combo.replace(/\bMod\b/g, mac ? "Cmd" : "Ctrl");
}
