//! Signed auto-updater controller and watchdog rollback state machine (epic 133, SDD-009 §10.5).

#[derive(Clone, Debug, PartialEq, Eq)]
pub enum UpdateStatus {
    Idle,
    Checking,
    UpToDate,
    NotConfigured,
    Available {
        version: String,
        notes: String,
    },
    Downloading {
        done_bytes: u64,
        total_bytes: u64,
    },
    ReadyToRestart {
        version: String,
    },
    RolledBack {
        previous_version: String,
        reason: String,
    },
    Failed(String),
}

#[derive(Clone, Debug)]
pub struct UpdaterController {
    pub current_version: String,
    pub previous_version: Option<String>,
    pub auto_check: bool,
    pub watchdog_pending: bool,
    pub status: UpdateStatus,
}

impl UpdaterController {
    pub fn new(current_version: &str) -> Self {
        Self {
            current_version: current_version.to_owned(),
            previous_version: None,
            // Off by default (ADR-0032 / SDD-009 §10.5: zero outbound connections by default).
            auto_check: false,
            watchdog_pending: false,
            status: UpdateStatus::Idle,
        }
    }

    pub fn should_auto_check_on_launch(&self) -> bool {
        self.auto_check
    }

    pub fn begin_check(&mut self) {
        self.status = UpdateStatus::Checking;
    }

    pub fn apply_check_result(&mut self, state: &str, available: &str, notes: &str) {
        self.status = match state {
            "available" if !available.is_empty() => UpdateStatus::Available {
                version: available.to_owned(),
                notes: notes.to_owned(),
            },
            "up_to_date" => UpdateStatus::UpToDate,
            "not_configured" => UpdateStatus::NotConfigured,
            other => UpdateStatus::Failed(other.to_owned()),
        };
    }

    pub fn update_download_progress(&mut self, done_bytes: u64, total_bytes: u64) {
        self.status = UpdateStatus::Downloading {
            done_bytes,
            total_bytes,
        };
    }

    pub fn mark_verified_and_staged(&mut self, next_version: &str) {
        self.previous_version = Some(self.current_version.clone());
        self.watchdog_pending = true;
        self.status = UpdateStatus::ReadyToRestart {
            version: next_version.to_owned(),
        };
    }

    /// Confirms the newly updated build started cleanly and clears the watchdog rollback latch.
    pub fn confirm_healthy_boot(&mut self) {
        self.watchdog_pending = false;
        self.previous_version = None;
        self.status = UpdateStatus::Idle;
    }

    /// Watchdog recovery when a staged update fails to reach healthy boot.
    pub fn trigger_watchdog_rollback(&mut self, reason: &str) -> Option<String> {
        if !self.watchdog_pending {
            return None;
        }
        let restore = self
            .previous_version
            .clone()
            .unwrap_or_else(|| self.current_version.clone());
        self.watchdog_pending = false;
        self.current_version = restore.clone();
        self.status = UpdateStatus::RolledBack {
            previous_version: restore.clone(),
            reason: reason.to_owned(),
        };
        Some(restore)
    }

    pub fn progress_percent(&self) -> u32 {
        match self.status {
            UpdateStatus::Downloading {
                done_bytes,
                total_bytes,
            } if total_bytes > 0 => {
                ((done_bytes.saturating_mul(100)) / total_bytes).min(100) as u32
            }
            UpdateStatus::ReadyToRestart { .. } => 100,
            _ => 0,
        }
    }
}

#[cfg(test)]
mod tests {
    use super::*;

    #[test]
    fn updater_defaults_to_zero_egress_tracks_progress_and_recovers_via_watchdog_rollback() {
        let mut up = UpdaterController::new("0.66.0");
        assert!(!up.should_auto_check_on_launch());
        assert_eq!(up.status, UpdateStatus::Idle);

        up.begin_check();
        assert_eq!(up.status, UpdateStatus::Checking);
        up.apply_check_result("available", "0.67.0", "Native desktop improvements");
        assert_eq!(
            up.status,
            UpdateStatus::Available {
                version: "0.67.0".into(),
                notes: "Native desktop improvements".into(),
            }
        );

        up.update_download_progress(500, 1000);
        assert_eq!(up.progress_percent(), 50);

        up.mark_verified_and_staged("0.67.0");
        assert_eq!(up.progress_percent(), 100);
        assert!(up.watchdog_pending);

        // Simulate failed launch after update -> watchdog rolls back cleanly to 0.66.0.
        let restored = up.trigger_watchdog_rollback("startup crash").unwrap();
        assert_eq!(restored, "0.66.0");
        assert!(!up.watchdog_pending);
        assert_eq!(
            up.status,
            UpdateStatus::RolledBack {
                previous_version: "0.66.0".into(),
                reason: "startup crash".into(),
            }
        );

        // Healthy boot clears watchdog cleanly.
        up.mark_verified_and_staged("0.67.1");
        up.confirm_healthy_boot();
        assert!(!up.watchdog_pending);
        assert_eq!(up.status, UpdateStatus::Idle);
    }
}
