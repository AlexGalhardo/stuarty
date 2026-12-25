//! What every view can read: the server connection and what the chrome (title bar and status bar) shows.

use std::sync::Arc;

use gpui_kit::{App, BorrowAppContext, Global, SharedString};

use crate::api::{ApiError, Client};
use crate::updater::{Progress, UpdatePlan};

/// State of the DoClip-style in-app auto-updater (`0%..100%`).
#[derive(Debug, Clone, Default)]
pub enum UpdatePhase {
	#[default]
	Idle,
	Checking,
	Available(UpdatePlan),
	Downloading {
		version: String,
		progress: Arc<Progress>,
	},
	Installing {
		version: String,
	},
	UpToDate,
	Failed(String),
}

#[derive(Debug, Clone, Default)]
pub struct UpdateState {
	pub phase: UpdatePhase,
}

/// The agent activity shown in the status bar. The product requirement is that the skill and the tool in use are
/// always visible while an agent works.
#[derive(Debug, Clone, PartialEq)]
pub struct AgentStatus {
	pub agent: SharedString,
	pub state: SharedString,
	pub skill: Option<SharedString>,
	pub tool: Option<SharedString>,
}

impl Default for AgentStatus {
	fn default() -> Self {
		Self {
			agent: "No agent".into(),
			state: "Idle".into(),
			skill: None,
			tool: None,
		}
	}
}

/// What the open document adds to the title bar.
#[derive(Debug, Clone, Default, PartialEq)]
pub struct DocumentHeader {
	pub title: SharedString,
	pub revision: Option<i64>,
}

#[derive(Default)]
pub struct AppState {
	client: Option<Client>,
	/// The person signed in.
	pub username: SharedString,
	pub agent: AgentStatus,
	/// The next thing the person can do, shown at the right of the status bar.
	pub next_step: Option<SharedString>,
	pub document: Option<DocumentHeader>,
	pub pending_approvals: usize,
	pub update: UpdateState,
}

impl Global for AppState {}

pub fn read(cx: &App) -> &AppState {
	cx.global::<AppState>()
}

pub fn update(cx: &mut App, change: impl FnOnce(&mut AppState)) {
	cx.update_global::<AppState, _>(|state, _| change(state));
	cx.refresh_windows();
}

pub fn client(cx: &App) -> Result<Client, ApiError> {
	read(cx)
		.client
		.clone()
		.ok_or_else(|| ApiError::Offline("not connected yet".to_owned()))
}

pub fn set_client(cx: &mut App, client: Option<Client>) {
	update(cx, |state| state.client = client);
}

/// Sets the title and revision of the document being edited. Editors call it after every load and edit.
pub fn set_document(cx: &mut App, document: Option<DocumentHeader>) {
	if read(cx).document != document {
		update(cx, |state| state.document = document);
	}
}

pub fn set_next_step(cx: &mut App, next_step: Option<SharedString>) {
	if read(cx).next_step != next_step {
		update(cx, |state| state.next_step = next_step);
	}
}
