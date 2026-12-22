//! A paid generation asked by the person: a text draft or images. The estimate of the server is shown first, and
//! the job it starts waits in the approval queue.

use gpui_kit::assets::IconName;
use gpui_kit::component::button::Button;
use gpui_kit::component::input::{Textarea, TextareaState};
use gpui_kit::component::menu::{DropdownMenu, PopupMenuItem};
use gpui_kit::component::notification::Notification;
use gpui_kit::component::{WindowExt, h_flex, v_flex};
use gpui_kit::prelude::*;
use gpui_kit::{App, Context, Div, Entity, SharedString, Window, div, px};
use serde::Deserialize;
use serde_json::{Value, json};

use super::dialog::{self, Submit};
use super::format::{explain, money};
use super::model::{Cost, ProjectSummary, list_projects};
use crate::api::{ApiError, Client, encode};
use crate::app::navigate;
use crate::load::{self, Load};
use crate::route::Route;
use crate::theme::palette;
use crate::ui::{Tone, badge, field, loading, muted};

#[derive(Debug, Clone, PartialEq)]
pub enum Target {
	/// A new revision of one text.
	Draft { project: String, item: String },
	/// Images stored in the library, on a project the person picks.
	Image,
}

impl Target {
	fn capability(&self) -> &'static str {
		match self {
			Self::Draft { .. } => "text",
			Self::Image => "image",
		}
	}

	/// The operation the server runs, shown so that the person knows what acts (and with what).
	fn tool(&self) -> &'static str {
		match self {
			Self::Draft { .. } => "TextDraft",
			Self::Image => "ImageGenerate",
		}
	}
}

#[derive(Debug, Clone, Default)]
struct Choice {
	id: String,
	label: String,
}

struct Sources {
	connections: Vec<Choice>,
	projects: Vec<ProjectSummary>,
}

fn sources(client: &Client, capability: &str) -> Result<Sources, ApiError> {
	#[derive(Deserialize, Default)]
	#[serde(default)]
	struct Provider {
		name: String,
		capabilities: Vec<String>,
		connections: Vec<String>,
	}
	#[derive(Deserialize)]
	struct Providers {
		#[serde(default)]
		providers: Vec<Provider>,
	}
	#[derive(Deserialize, Default)]
	#[serde(default)]
	struct Connection {
		id: String,
		label: String,
	}
	#[derive(Deserialize)]
	struct Connections {
		#[serde(default)]
		connections: Vec<Connection>,
	}

	let providers: Providers = client.get("/providers")?;
	let known: Connections = client.get("/connections")?;
	let connections = providers
		.providers
		.iter()
		.filter(|p| p.capabilities.iter().any(|c| c == capability))
		.flat_map(|p| p.connections.iter().map(move |id| (p, id)))
		.map(|(provider, id)| {
			let label = known
				.connections
				.iter()
				.find(|c| &c.id == id)
				.map_or(id.as_str(), |c| c.label.as_str());

			Choice {
				id: id.clone(),
				label: format!("{} \u{b7} {label}", provider.name),
			}
		})
		.collect();

	Ok(Sources {
		connections,
		projects: list_projects(client, "active")?,
	})
}

fn models(client: &Client, connection: &str, capability: &str) -> Result<Vec<Choice>, ApiError> {
	#[derive(Deserialize, Default)]
	#[serde(default)]
	struct Model {
		id: String,
		name: String,
		capability: String,
	}
	#[derive(Deserialize)]
	struct Models {
		#[serde(default)]
		models: Vec<Model>,
	}

	let found: Models = client.get(&format!("/connections/{}/models", encode(connection)))?;

	Ok(found
		.models
		.into_iter()
		.filter(|m| m.capability.is_empty() || m.capability == capability)
		.map(|m| Choice {
			label: if m.name.is_empty() { m.id.clone() } else { m.name },
			id: m.id,
		})
		.collect())
}

struct Generate {
	target: Target,
	sources: Load<Sources>,
	models: Load<Vec<Choice>>,
	connection: usize,
	model: usize,
	project: usize,
	prompt: Entity<TextareaState>,
	/// The estimate of the request as it is now; any change of the form drops it.
	estimate: Option<(Value, Option<Cost>)>,
	error: Option<String>,
	busy: bool,
}

pub fn open(target: Target, window: &mut Window, cx: &mut App) {
	let title = match target {
		Target::Draft { .. } => "Draft with a model",
		Target::Image => "Generate images with a model",
	};
	let view = cx.new(|cx| {
		let capability = target.capability();

		load::call(
			cx,
			move |client| sources(client, capability),
			|view: &mut Generate, result, cx| {
				view.sources = result.into();
				view.load_models(cx);
			},
		);

		let hint = match target {
			Target::Draft { .. } => "What should the draft do? For example: tighten the hook for a 15 second cut.",
			Target::Image => "Describe the picture you want.",
		};

		Generate {
			target,
			sources: Load::Loading,
			models: Load::Loading,
			connection: 0,
			model: 0,
			project: 0,
			prompt: cx.new(|cx| TextareaState::new(window, cx).placeholder(hint).auto_grow(3, 6)),
			estimate: None,
			error: None,
			busy: false,
		}
	});

	dialog::open(window, cx, title, 560., view);
}

impl Generate {
	fn load_models(&mut self, cx: &mut Context<Self>) {
		let Some(connection) = self
			.sources
			.ready()
			.and_then(|s| s.connections.get(self.connection))
			.map(|c| c.id.clone())
		else {
			return;
		};
		let capability = self.target.capability();
		self.models = Load::Loading;
		self.model = 0;

		load::call(
			cx,
			move |client| models(client, &connection, capability),
			|view, result, _| view.models = result.into(),
		);
	}

	/// The path and body of the job, `None` while something is not chosen.
	fn request(&self, cx: &Context<Self>) -> Option<(String, Value)> {
		let sources = self.sources.ready()?;
		let connection = &sources.connections.get(self.connection)?.id;
		let model = &self.models.ready()?.get(self.model)?.id;
		let prompt = self.prompt.read(cx).value().trim().to_owned();

		if prompt.is_empty() {
			return None;
		}

		Some(match &self.target {
			Target::Draft { project, item } => (
				format!("/projects/{}/texts/{}/draft", encode(project), encode(item)),
				json!({"connection_id": connection, "model": model, "instruction": prompt}),
			),
			Target::Image => (
				"/image/generate".to_owned(),
				json!({
					"connection_id": connection,
					"model": model,
					"prompt": prompt,
					"project_id": sources.projects.get(self.project)?.id,
				}),
			),
		})
	}

	fn picker(
		&self,
		id: &'static str,
		names: Vec<String>,
		chosen: usize,
		pick: fn(&mut Self, usize, &mut Context<Self>),
		cx: &mut Context<Self>,
	) -> Div {
		let view = cx.entity().downgrade();
		let label = names.get(chosen).cloned().unwrap_or_else(|| "Choose".to_owned());

		h_flex().child(
			Button::new(id)
				.outline()
				.icon(IconName::ChevronDown)
				.label(SharedString::from(label))
				.dropdown_menu(move |mut menu, _, _| {
					for (index, name) in names.iter().enumerate() {
						let view = view.clone();

						menu = menu.item(PopupMenuItem::new(name.clone()).on_click(move |_, _, cx| {
							// The dialog may have been closed with its menu open.
							let _ = view.update(cx, |view, cx| {
								pick(view, index, cx);
								view.estimate = None;
								cx.notify();
							});
						}));
					}

					menu.scrollable(true).max_h(px(280.))
				}),
		)
	}
}

impl Submit for Generate {
	fn submit(&mut self, window: &mut Window, cx: &mut Context<Self>) {
		let Some((path, mut body)) = self.request(cx) else {
			self.error = Some("Choose a connection and a model, and write what you want.".to_owned());
			cx.notify();
			return;
		};

		if self.busy {
			return;
		}

		self.busy = true;
		self.error = None;

		// The first press asks the price of exactly this request; the second one sends it.
		let asking = self.estimate.as_ref().is_none_or(|(asked, _)| asked != &body);
		let asked = body.clone();

		if asking && let Some(object) = body.as_object_mut() {
			object.insert("dry_run".to_owned(), Value::Bool(true));
		}

		load::call_in(
			window,
			cx,
			move |client| client.post::<Value>(&path, &body),
			move |view, result, window, cx| {
				view.busy = false;

				match result {
					Ok(job) if asking => {
						let cost = job
							.get("estimate")
							.and_then(|e| serde_json::from_value::<Cost>(e.clone()).ok());
						view.estimate = Some((asked, cost));
					}
					Ok(_) => {
						window.close_dialog(cx);
						window.push_notification(
							Notification::warning("The request waits for your approval.").title("Queued"),
							cx,
						);
						navigate(Route::Approvals, window, cx);
					}
					Err(error) => view.error = Some(explain(&error)),
				}
			},
		);
		cx.notify();
	}
}

impl Render for Generate {
	fn render(&mut self, window: &mut Window, cx: &mut Context<Self>) -> impl IntoElement {
		let p = palette(cx);
		let current = self.request(cx).map(|(_, body)| body);
		let estimate = self
			.estimate
			.as_ref()
			.filter(|(asked, _)| Some(asked) == current.as_ref());
		let fields = dialog::body(window);
		let mut ready = false;

		let fields = match &self.sources {
			Load::Loading => fields.child(loading(cx)),
			Load::Failed(error) => fields.child(div().text_color(p.danger).child(explain(error))),
			Load::Ready(sources) if sources.connections.is_empty() => fields
				.child(muted(
					format!(
						"No connection can make {} yet. Add your own key in Connections.",
						self.target.capability()
					),
					cx,
				))
				.child(
					h_flex().child(
						Button::new("to-connections")
							.outline()
							.label("Open Connections")
							.on_click(|_, window, cx| navigate(Route::Connections, window, cx)),
					),
				),
			Load::Ready(sources) => {
				ready = true;
				let connections = sources.connections.iter().map(|c| c.label.clone()).collect();
				let picker = self.picker(
					"connection",
					connections,
					self.connection,
					|view, index, cx| {
						view.connection = index;
						view.load_models(cx);
					},
					cx,
				);
				let fields = fields.child(field("Connection", picker, cx));
				let fields = match &self.models {
					Load::Loading => fields.child(loading(cx)),
					Load::Failed(error) => fields.child(div().text_color(p.danger).child(explain(error))),
					Load::Ready(found) => {
						let names = found.iter().map(|m| m.label.clone()).collect();
						let picker = self.picker("model", names, self.model, |view, i, _| view.model = i, cx);
						fields.child(field("Model", picker, cx))
					}
				};
				let fields = if self.target == Target::Image {
					let names = sources.projects.iter().map(|p| p.name.clone()).collect();
					let picker = self.picker("project", names, self.project, |view, i, _| view.project = i, cx);
					fields.child(field("Project", picker, cx))
				} else {
					fields
				};

				fields
					.child(field("Request", Textarea::new(&self.prompt), cx))
					.child(
						h_flex()
							.gap_2()
							.child(badge(Tone::Agent, format!("Tool: {}", self.target.tool()), cx))
							.children(estimate.map(|(_, cost)| {
								let text = match cost {
									Some(cost) => format!("Est. cost: {}", money(cost.micros, &cost.currency)),
									None => "The provider gives no estimate".to_owned(),
								};
								badge(Tone::Warning, text, cx)
							})),
					)
					.child(muted(
						"Nothing is sent to the provider until you approve the request.",
						cx,
					))
			}
		};

		let label = if estimate.is_some() {
			"Request (needs approval)"
		} else {
			"See the cost"
		};
		let submit = ready.then(|| (dialog::submit_button(label, cx), self.busy));
		let error = self.error.clone().map(|text| {
			div()
				.text_size(px(12.))
				.text_color(p.danger)
				.child(text)
				.into_any_element()
		});

		v_flex().gap_2().child(fields).child(dialog::footer(submit, error))
	}
}
