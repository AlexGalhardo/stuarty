//! Single CapCut-compatible keymap and Command Palette table (SDD-012 §18.7).

use std::collections::BTreeMap;

#[derive(Clone, Copy, Debug, PartialEq, Eq, PartialOrd, Ord)]
pub enum VideoAction {
    PlayPause,
    SplitAtPlayhead,
    DeleteSelected,
    RippleDelete,
    Undo,
    Redo,
    CommandPalette,
    ShortcutCheatSheet,
    ShuttleReverse,
    ShuttlePause,
    ShuttleForward,
    StepPrevFrame,
    StepNextFrame,
    AddMarker,
    SelectTool,
    BladeTool,
    ToggleSafeArea,
    Export,
}

#[derive(Clone, Debug, PartialEq, Eq)]
pub struct ShortcutEntry {
    pub action: VideoAction,
    pub binding: String,
    pub label_en: &'static str,
    pub label_pt: &'static str,
}

/// Manages the CapCut default keymap with local user rebinding and command palette search.
#[derive(Clone, Debug)]
pub struct Keymap {
    bindings: BTreeMap<VideoAction, String>,
}

impl Default for Keymap {
    fn default() -> Self {
        let mut bindings = BTreeMap::new();
        for (action, key) in [
            (VideoAction::PlayPause, "Space"),
            (VideoAction::SplitAtPlayhead, "Ctrl+B"),
            (VideoAction::DeleteSelected, "Delete"),
            (VideoAction::RippleDelete, "Shift+Delete"),
            (VideoAction::Undo, "Ctrl+Z"),
            (VideoAction::Redo, "Ctrl+Shift+Z"),
            (VideoAction::CommandPalette, "Ctrl+K"),
            (VideoAction::ShortcutCheatSheet, "?"),
            (VideoAction::ShuttleReverse, "J"),
            (VideoAction::ShuttlePause, "K"),
            (VideoAction::ShuttleForward, "L"),
            (VideoAction::StepPrevFrame, "Left"),
            (VideoAction::StepNextFrame, "Right"),
            (VideoAction::AddMarker, "M"),
            (VideoAction::SelectTool, "V"),
            (VideoAction::BladeTool, "B"),
            (VideoAction::ToggleSafeArea, "Shift+G"),
            (VideoAction::Export, "Ctrl+E"),
        ] {
            bindings.insert(action, key.to_owned());
        }
        Self { bindings }
    }
}

impl Keymap {
    pub fn rebind(&mut self, action: VideoAction, new_binding: &str) {
        let trimmed = new_binding.trim();
        if !trimmed.is_empty() {
            self.bindings.insert(action, trimmed.to_owned());
        }
    }

    pub fn resolve(&self, chord: &str) -> Option<VideoAction> {
        let needle = chord.trim().to_ascii_lowercase();
        if needle == "ctrl+y" {
            return Some(VideoAction::Redo);
        }
        if needle == "backspace" {
            return Some(VideoAction::DeleteSelected);
        }
        self.bindings
            .iter()
            .find(|(_, key)| key.to_ascii_lowercase() == needle)
            .map(|(action, _)| *action)
    }

    pub fn entries(&self) -> Vec<ShortcutEntry> {
        self.bindings
            .iter()
            .map(|(action, binding)| {
                let (label_en, label_pt) = action_labels(*action);
                ShortcutEntry {
                    action: *action,
                    binding: binding.clone(),
                    label_en,
                    label_pt,
                }
            })
            .collect()
    }

    pub fn search_palette(&self, query: &str, portuguese: bool) -> Vec<ShortcutEntry> {
        let q = query.trim().to_ascii_lowercase();
        self.entries()
            .into_iter()
            .filter(|entry| {
                if q.is_empty() {
                    return true;
                }
                let label = if portuguese {
                    entry.label_pt
                } else {
                    entry.label_en
                };
                label.to_ascii_lowercase().contains(&q)
                    || entry.binding.to_ascii_lowercase().contains(&q)
            })
            .collect()
    }
}

fn action_labels(action: VideoAction) -> (&'static str, &'static str) {
    match action {
        VideoAction::PlayPause => ("Play / Pause", "Reproduzir / Pausar"),
        VideoAction::SplitAtPlayhead => ("Split clip at playhead", "Dividir clipe no cursor"),
        VideoAction::DeleteSelected => ("Delete selected item", "Remover item selecionado"),
        VideoAction::RippleDelete => ("Ripple delete", "Remover em cascata"),
        VideoAction::Undo => ("Undo", "Desfazer"),
        VideoAction::Redo => ("Redo", "Refazer"),
        VideoAction::CommandPalette => ("Open command palette", "Abrir paleta de comandos"),
        VideoAction::ShortcutCheatSheet => ("Show keyboard shortcuts", "Mostrar atalhos"),
        VideoAction::ShuttleReverse => ("Shuttle reverse", "Rebobinar"),
        VideoAction::ShuttlePause => ("Shuttle stop", "Parar"),
        VideoAction::ShuttleForward => ("Shuttle forward", "Avançar"),
        VideoAction::StepPrevFrame => ("Previous frame", "Quadro anterior"),
        VideoAction::StepNextFrame => ("Next frame", "Próximo quadro"),
        VideoAction::AddMarker => ("Add marker", "Adicionar marcador"),
        VideoAction::SelectTool => ("Select tool", "Ferramenta selecionar"),
        VideoAction::BladeTool => ("Blade / split tool", "Ferramenta corte"),
        VideoAction::ToggleSafeArea => ("Toggle safe-area guide", "Alternar área segura"),
        VideoAction::Export => ("Export video", "Exportar vídeo"),
    }
}
