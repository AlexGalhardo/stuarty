//! System tray state machine, recording indicator, close-to-tray and pending-posts quit warning (epic 133).

#[derive(Clone, Copy, Debug, PartialEq, Eq)]
pub enum TrayIconKind {
    Normal,
    Recording,
}

#[derive(Clone, Copy, Debug, PartialEq, Eq)]
pub enum CloseDecision {
    HideToTray,
    ExitNow,
}

#[derive(Clone, Copy, Debug, PartialEq, Eq)]
pub enum QuitDecision {
    ExitNow,
    WarnPendingPosts(usize),
}

#[derive(Clone, Debug, Default, PartialEq, Eq)]
pub struct TrayController {
    pub keep_running: bool,
    pub start_at_sign_in: bool,
    pub publishing_paused: bool,
    pub recording_active: bool,
    pub window_visible: bool,
    pub pending_scheduled_posts: usize,
}

impl TrayController {
    pub fn new() -> Self {
        Self {
            window_visible: true,
            ..Default::default()
        }
    }

    pub fn icon_kind(&self) -> TrayIconKind {
        if self.recording_active {
            TrayIconKind::Recording
        } else {
            TrayIconKind::Normal
        }
    }

    pub fn apply_settings(&mut self, keep_running: bool, start_at_sign_in: bool) {
        self.keep_running = keep_running;
        // Mirrors desktop/service.Settings.Normalize: start-at-sign-in requires keep-running.
        self.start_at_sign_in = keep_running && start_at_sign_in;
    }

    pub fn on_window_close_requested(&mut self) -> CloseDecision {
        if self.keep_running && (self.pending_scheduled_posts > 0 || self.recording_active) {
            self.window_visible = false;
            CloseDecision::HideToTray
        } else {
            CloseDecision::ExitNow
        }
    }

    pub fn on_tray_open_window(&mut self) {
        self.window_visible = true;
    }

    pub fn on_toggle_pause_publishing(&mut self) -> bool {
        self.publishing_paused = !self.publishing_paused;
        self.publishing_paused
    }

    pub fn on_tray_quit_requested(&self) -> QuitDecision {
        if self.pending_scheduled_posts > 0 && !self.publishing_paused {
            QuitDecision::WarnPendingPosts(self.pending_scheduled_posts)
        } else {
            QuitDecision::ExitNow
        }
    }
}

#[cfg(test)]
mod tests {
    use super::*;

    #[test]
    fn tray_handles_close_to_tray_recording_indicator_and_pending_post_warning() {
        let mut tray = TrayController::new();
        assert_eq!(tray.icon_kind(), TrayIconKind::Normal);
        assert_eq!(tray.on_window_close_requested(), CloseDecision::ExitNow);

        // Start-at-sign-in normalizes to false when keep_running is false.
        tray.apply_settings(false, true);
        assert!(!tray.start_at_sign_in);

        // With keep_running + pending scheduled post, closing hides to tray and quit warns.
        tray.apply_settings(true, true);
        assert!(tray.start_at_sign_in);
        tray.pending_scheduled_posts = 2;
        assert_eq!(tray.on_window_close_requested(), CloseDecision::HideToTray);
        assert!(!tray.window_visible);
        assert_eq!(
            tray.on_tray_quit_requested(),
            QuitDecision::WarnPendingPosts(2)
        );

        // Recording switches tray icon to red recording indicator.
        tray.recording_active = true;
        assert_eq!(tray.icon_kind(), TrayIconKind::Recording);

        // Opening from tray restores window; pausing publishing clears quit warning.
        tray.on_tray_open_window();
        assert!(tray.window_visible);
        assert!(tray.on_toggle_pause_publishing());
        assert_eq!(tray.on_tray_quit_requested(), QuitDecision::ExitNow);
    }
}
