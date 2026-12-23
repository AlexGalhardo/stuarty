//! Planning a post and changing one.

use std::collections::BTreeMap;

use gpui_kit::assets::IconName;
use gpui_kit::component::button::{Button, ButtonVariants};
use gpui_kit::component::checkbox::Checkbox;
use gpui_kit::component::input::{Input, Textarea};
use gpui_kit::component::menu::{DropdownMenu, PopupMenuItem};
use gpui_kit::component::{Disableable, Sizable, StyledExt, h_flex, v_flex};
use gpui_kit::prelude::*;
use gpui_kit::{AnyElement, Context, Div, SharedString, Window, div, px};
use serde::Deserialize;
use serde_json::{Value, json};

use super::model::{Data, Destination, Publication, has_gone_out};
use super::{PublishingScreen, Side};
use crate::api::{ApiError, encode};
use crate::load::{self, Load};
use crate::screens::approvals::common::{body, done, failed, money, set_body, set_text, text};
use crate::screens::history::clock::Day;
use crate::theme::palette;
use crate::ui::{card, field, loading, muted};

#[derive(Debug, Clone, Deserialize)]
pub struct Project {
	pub id: String,
	pub name: String,
}

#[derive(Deserialize)]
struct Projects {
	#[serde(default)]
	projects: Vec<Project>,
}

#[derive(Debug, Clone, Default, Deserialize)]
#[serde(default)]
struct Item {
	id: String,
	kind: String,
	title: String,
	text_kind: String,
	job_id: String,
}

#[derive(Deserialize)]
struct ProjectItems {
	#[serde(default)]
	items: Vec<Item>,
}

/// What a publication carries: a blog post of the project, or an exported video.
#[derive(Debug, Clone, PartialEq)]
pub enum Content {
	Post { item: String, title: String },
	Video { export: String, title: String },
}

impl Content {
	fn label(&self) -> String {
		match self {
			Self::Post { title, .. } => format!("Post: {title}"),
			Self::Video { title, .. } => format!("Video: {title}"),
		}
	}

	fn goes_to(&self, destination: &Destination) -> bool {
		destination.takes_posts() == matches!(self, Self::Post { .. })
	}
}

/// What a network asks about one target.
#[derive(Debug, Clone, Default)]
pub struct Choice {
	pub visibility: String,
	pub made_for_kids: Option<bool>,
	/// The fields the target already has, which the form does not show and must not drop.
	pub kept: serde_json::Map<String, Value>,
}

impl Choice {
	/// Every field of the target, as an update replaces them all.
	fn fields(&self) -> serde_json::Map<String, Value> {
		let mut fields = self.kept.clone();

		if !self.visibility.is_empty() {
			fields.insert("visibility".to_owned(), self.visibility.clone().into());
		}

		if let Some(kids) = self.made_for_kids {
			fields.insert("made_for_kids".to_owned(), kids.into());
		}

		fields
	}
}

#[derive(Default)]
pub struct Form {
	/// The publication being changed; `None` plans a new one.
	pub existing: Option<Publication>,
	pub projects: Load<Vec<Project>>,
	pub project: Option<Project>,
	pub contents: Vec<Content>,
	pub content: Option<Content>,
	/// The chosen connections and what their network asks.
	pub chosen: BTreeMap<String, Choice>,
	/// The time the form opened with: left alone, each target keeps its own.
	pub opened_at: Option<String>,
	pub problem: Option<SharedString>,
}

impl PublishingScreen {
	fn form_mut(&mut self) -> Option<&mut Form> {
		match &mut self.side {
			Side::Post(form) => Some(form),
			Side::Day | Side::Slots => None,
		}
	}

	pub(super) fn start_post(&mut self, window: &mut Window, cx: &mut Context<Self>) {
		set_text(&self.title, "", window, cx);
		set_body(&self.caption, "", window, cx);
		let date = self.selected.iso();
		set_text(&self.when_date, &date, window, cx);
		self.side = Side::Post(Box::default());
		cx.notify();

		load::call_in(
			window,
			cx,
			|client| client.get::<Projects>("/projects"),
			|screen, result, window, cx| {
				let result = result.map(|found| found.projects);
				let first = result.as_ref().ok().and_then(|projects| projects.first().cloned());

				if let Some(form) = screen.form_mut() {
					form.projects = Load::from(result);
				}

				if let Some(project) = first {
					screen.choose_project(project, window, cx);
				}
			},
		);
	}

	pub(super) fn edit_post(&mut self, id: &str, window: &mut Window, cx: &mut Context<Self>) {
		let Some(publication) = self
			.data
			.ready()
			.and_then(|data| data.publications.iter().find(|p| p.id == id))
			.cloned()
		else {
			return;
		};

		set_text(&self.title, &publication.title, window, cx);
		set_body(&self.caption, &publication.text, window, cx);

		let first_time = publication.targets.iter().find_map(|t| t.at());
		let timed = first_time.is_some();

		if let Some(at) = first_time {
			let wall = self.clock.wall(at);
			set_text(&self.when_date, &wall.day.iso(), window, cx);
			set_text(&self.when_time, &wall.time(), window, cx);
		}

		let chosen = publication
			.targets
			.iter()
			.filter(|t| t.state != "cancelled")
			.map(|t| {
				let choice = Choice {
					visibility: t
						.fields
						.get("visibility")
						.and_then(Value::as_str)
						.unwrap_or_default()
						.to_owned(),
					made_for_kids: t.fields.get("made_for_kids").and_then(Value::as_bool),
					kept: t.fields.clone(),
				};

				(t.connection_id.clone(), choice)
			})
			.collect();
		let content = if publication.post.is_empty() {
			Content::Video {
				export: publication.export.clone(),
				title: publication.title.clone(),
			}
		} else {
			Content::Post {
				item: publication.post.clone(),
				title: publication.title.clone(),
			}
		};

		let opened_at = timed.then(|| self.typed_time(cx)).flatten();
		self.side = Side::Post(Box::new(Form {
			existing: Some(publication),
			content: Some(content),
			chosen,
			opened_at,
			..Form::default()
		}));
		cx.notify();
	}

	pub(super) fn choose_project(&mut self, project: Project, window: &mut Window, cx: &mut Context<Self>) {
		let path = format!("/projects/{}", encode(&project.id));
		let asked = project.id.clone();

		if let Some(form) = self.form_mut() {
			form.project = Some(project);
			form.contents.clear();
			form.content = None;
			form.chosen.clear();
		}

		cx.notify();

		load::call_in(
			window,
			cx,
			move |client| client.get::<ProjectItems>(&path),
			move |screen, result, window, cx| {
				let Some(form) = screen.form_mut() else { return };

				// Another project may have been chosen meanwhile.
				if form.project.as_ref().is_none_or(|p| p.id != asked) {
					return;
				}

				match result {
					Ok(found) => {
						form.contents = found
							.items
							.into_iter()
							.filter_map(|item| match item.kind.as_str() {
								"text" if item.text_kind == "post" => Some(Content::Post {
									item: item.id,
									title: item.title,
								}),
								"output" if !item.job_id.is_empty() => Some(Content::Video {
									export: item.job_id,
									title: item.title,
								}),
								_ => None,
							})
							.collect();

						if let Some(first) = form.contents.first().cloned() {
							screen.choose_content(first, window, cx);
						}
					}
					Err(error) => form.problem = Some(error.to_string().into()),
				}
			},
		);
	}

	fn choose_content(&mut self, content: Content, window: &mut Window, cx: &mut Context<Self>) {
		let title = match &content {
			Content::Post { title, .. } | Content::Video { title, .. } => title.clone(),
		};

		if text(&self.title, cx).is_empty() {
			set_text(&self.title, &title, window, cx);
		}

		if let Some(form) = self.form_mut() {
			form.content = Some(content);
			form.chosen.clear();
		}

		cx.notify();
	}

	pub(super) fn toggle_destination(&mut self, id: &str, cx: &mut Context<Self>) {
		let public = self.data.ready().and_then(|data| {
			let network = &data.destinations.iter().find(|d| d.connection_id == id)?.network;

			data.network(network)?.limits.visibilities.first().cloned()
		});

		if let Some(form) = self.form_mut()
			&& form.chosen.remove(id).is_none()
		{
			form.chosen.insert(
				id.to_owned(),
				Choice {
					visibility: public.unwrap_or_default(),
					..Choice::default()
				},
			);
		}

		cx.notify();
	}

	/// The body of the create or update call, or what is missing.
	fn request(&self, data: &Data, form: &Form, cx: &gpui_kit::App) -> Result<Value, &'static str> {
		let content = form.content.as_ref().ok_or("Choose what to publish.")?;
		let title = text(&self.title, cx);

		if title.is_empty() {
			return Err("Give the post a title.");
		}

		if form.chosen.is_empty() {
			return Err("Choose at least one account.");
		}

		let at = self
			.typed_time(cx)
			.ok_or("Write the day as YYYY-MM-DD and the time as HH:MM.")?;
		let existing: Vec<(&str, &str, &str)> = form
			.existing
			.iter()
			.flat_map(|p| p.targets.iter())
			.filter(|t| t.state != "cancelled")
			.map(|t| (t.connection_id.as_str(), t.id.as_str(), t.state.as_str()))
			.collect();
		let mut targets = Vec::new();

		for (connection, choice) in &form.chosen {
			let mut target = json!({"fields": choice.fields()});
			let known = existing.iter().any(|(c, _, _)| c == connection);

			if !known || form.opened_at.as_ref() != Some(&at) {
				target["at"] = at.clone().into();
				target["zone"] = self.clock.zone.clone().into();
			}

			match existing.iter().find(|(c, _, _)| c == connection) {
				// What went out is history; the server refuses to change it.
				Some((_, _, state)) if has_gone_out(state) => continue,
				Some((_, id, _)) => target["id"] = (*id).into(),
				None => target["connection_id"] = connection.clone().into(),
			}

			let network = data
				.destinations
				.iter()
				.find(|d| &d.connection_id == connection)
				.and_then(|d| data.network(&d.network));

			if network.is_some_and(|n| n.limits.needs_kids_declaration) && choice.made_for_kids.is_none() {
				return Err("Say whether the video is made for kids.");
			}

			targets.push(target);
		}

		for (connection, id, state) in existing {
			if !form.chosen.contains_key(connection) && !has_gone_out(state) {
				targets.push(json!({"id": id, "remove": true}));
			}
		}

		let mut request = json!({"title": title, "text": body(&self.caption, cx), "targets": targets});

		if let Some(project) = form.project.as_ref().filter(|_| form.existing.is_none()) {
			request["project_id"] = project.id.clone().into();
			match content {
				Content::Post { item, .. } => request["post"] = item.clone().into(),
				Content::Video { export, .. } => request["export"] = export.clone().into(),
			}
		}

		Ok(request)
	}

	/// Saves the post as a draft; `ask` then asks for approval of every target.
	pub(super) fn save_post(&mut self, ask: bool, window: &mut Window, cx: &mut Context<Self>) {
		let (Some(data), Side::Post(form)) = (self.data.ready(), &self.side) else {
			return;
		};
		let request = self.request(data, form, cx);
		let existing = form.existing.as_ref().map(|p| p.id.clone());
		let request = match request {
			Ok(request) => request,
			Err(problem) => {
				if let Some(form) = self.form_mut() {
					form.problem = Some(problem.into());
				}
				cx.notify();
				return;
			}
		};
		let zone = self.clock.zone.clone();

		// The day of the post is shown after saving, so that it is in front of the person.
		if let Some(day) = Day::parse(&text(&self.when_date, cx)) {
			self.selected = day;
		}

		self.busy = true;
		cx.notify();

		load::call_in(
			window,
			cx,
			move |client| match &existing {
				Some(id) => client.put::<Value>(&format!("/publications/{}", encode(id)), &request),
				None => client.post::<Value>("/publications", &request),
			},
			move |screen, result: Result<Value, ApiError>, window, cx| {
				screen.busy = false;

				match result {
					Ok(saved) => {
						// The form closes as soon as the post exists: a refused schedule must not leave it open to be
						// saved a second time.
						screen.side = Side::Day;

						if let (true, Some(id)) = (ask, saved["id"].as_str()) {
							screen.ask(id.to_owned(), "schedule", json!({"zone": zone}), window, cx);
							return;
						}

						done(window, cx, "Saved as a draft.");
					}
					Err(error) => failed(window, cx, &error),
				}

				screen.reload(window, cx);
			},
		);
	}

	fn destination_rows(&self, data: &Data, form: &Form, cx: &mut Context<Self>) -> Div {
		let mut rows = v_flex().gap_2();
		let Some(content) = &form.content else {
			return rows;
		};
		let destinations: Vec<&Destination> = data.destinations.iter().filter(|d| content.goes_to(d)).collect();

		if destinations.is_empty() {
			return rows.child(muted(
				match content {
					Content::Post { .. } => "Connect a blog destination in Connections first.",
					Content::Video { .. } => "Connect a social account in Connections first.",
				},
				cx,
			));
		}

		for destination in destinations {
			let id = destination.connection_id.clone();
			let choice = form.chosen.get(&id);
			let network = data.network(&destination.network);

			rows = rows.child(
				Checkbox::new(SharedString::from(format!("destination-{id}")))
					.label(format!(
						"{} · {}",
						data.network_name(&destination.network),
						destination.label
					))
					.checked(choice.is_some())
					.on_click(cx.listener({
						let id = id.clone();
						move |screen, _, _, cx| screen.toggle_destination(&id, cx)
					})),
			);

			let (Some(choice), Some(network)) = (choice, network) else {
				continue;
			};

			if network.limits.visibilities.len() > 1 {
				let view = cx.entity().downgrade();
				let visibilities = network.limits.visibilities.clone();
				let target = id.clone();

				rows = rows.child(
					Button::new(SharedString::from(format!("visibility-{id}")))
						.xsmall()
						.outline()
						.label(format!("Visibility: {}", choice.visibility))
						.dropdown_menu(move |mut menu, _, _| {
							for visibility in visibilities.clone() {
								let view = view.clone();
								let target = target.clone();

								menu = menu.item(PopupMenuItem::new(visibility.clone()).on_click(move |_, _, cx| {
									// The screen may be left with its menu open.
									let _ = view.update(cx, |screen, cx| {
										if let Some(choice) =
											screen.form_mut().and_then(|form| form.chosen.get_mut(&target))
										{
											choice.visibility = visibility.clone();
										}
										cx.notify();
									});
								}));
							}

							menu
						}),
				);
			}

			if network.limits.needs_kids_declaration {
				let answer = |name: &str, label: &'static str, value: bool, cx: &mut Context<Self>| {
					let target = id.clone();

					Checkbox::new(SharedString::from(format!("{name}-{id}")))
						.label(label)
						.checked(choice.made_for_kids == Some(value))
						.on_click(cx.listener(move |screen, _, _, cx| {
							if let Some(choice) = screen.form_mut().and_then(|f| f.chosen.get_mut(&target)) {
								choice.made_for_kids = Some(value);
							}
							cx.notify();
						}))
				};

				rows = rows.child(
					h_flex()
						.gap_3()
						.child(muted("Made for kids?", cx))
						.child(answer("kids-yes", "Yes", true, cx))
						.child(answer("kids-no", "No", false, cx)),
				);
			}

			if network.post_cost_micros > 0 {
				rows = rows.child(muted(
					format!(
						"This network charges {} a post.",
						money(network.post_cost_micros, &network.post_cost_currency)
					),
					cx,
				));
			}
		}

		rows
	}

	pub(super) fn post_panel(&self, data: &Data, form: &Form, cx: &mut Context<Self>) -> AnyElement {
		let p = palette(cx);
		let mut panel = card(cx).child(
			h_flex()
				.justify_between()
				.child(div().font_semibold().child(if form.existing.is_some() {
					"Edit post"
				} else {
					"New post"
				}))
				.child(
					Button::new("post-close")
						.tooltip("Close")
						.xsmall()
						.ghost()
						.icon(IconName::Close)
						.on_click(cx.listener(|screen, _, _, cx| {
							screen.side = Side::Day;
							cx.notify();
						})),
				),
		);

		if form.existing.is_none() {
			let projects = match &form.projects {
				Load::Loading => return panel.child(loading(cx)).into_any_element(),
				Load::Failed(error) => return panel.child(muted(error.to_string(), cx)).into_any_element(),
				Load::Ready(projects) if projects.is_empty() => {
					return panel
						.child(muted("Create a project first: a post belongs to one.", cx))
						.into_any_element();
				}
				Load::Ready(projects) => projects.clone(),
			};
			let view = cx.entity().downgrade();
			let contents_view = view.clone();
			let contents = form.contents.clone();

			panel = panel.child(field(
				"Project",
				Button::new("post-project")
					.small()
					.outline()
					.label(form.project.as_ref().map_or_else(String::new, |p| p.name.clone()))
					.dropdown_menu(move |mut menu, _, _| {
						for project in projects.clone() {
							let view = view.clone();

							menu =
								menu.item(PopupMenuItem::new(project.name.clone()).on_click(move |_, window, cx| {
									// The screen may be left with its menu open.
									let _ = view.update(cx, |screen, cx| {
										screen.choose_project(project.clone(), window, cx);
									});
								}));
						}

						menu
					}),
				cx,
			));

			panel = if contents.is_empty() {
				panel.child(muted("This project has no blog post and no exported video yet.", cx))
			} else {
				panel.child(field(
					"What goes out",
					Button::new("post-content")
						.small()
						.outline()
						.label(form.content.as_ref().map_or_else(String::new, Content::label))
						.dropdown_menu(move |mut menu, _, _| {
							for content in contents.clone() {
								let view = contents_view.clone();

								menu = menu.item(PopupMenuItem::new(content.label()).on_click(move |_, window, cx| {
									let _ = view.update(cx, |screen, cx| {
										screen.choose_content(content.clone(), window, cx);
									});
								}));
							}

							menu
						}),
					cx,
				))
			};
		}

		panel
			.child(field("Title", Input::new(&self.title), cx))
			.child(field("Caption", Textarea::new(&self.caption).h(px(70.)), cx))
			.child(field("Accounts", self.destination_rows(data, form, cx), cx))
			.child(
				h_flex()
					.gap_2()
					.child(field("Day", Input::new(&self.when_date), cx).flex_1())
					.child(field("Time", Input::new(&self.when_time), cx).w(px(80.))),
			)
			.child(muted(format!("Times are of {}.", self.clock.zone), cx))
			.children(
				form.problem
					.clone()
					.map(|problem| div().text_size(px(12.)).text_color(p.danger).child(problem)),
			)
			.child(
				h_flex()
					.gap_2()
					.justify_end()
					.child(
						Button::new("post-save")
							.small()
							.outline()
							.label("Save draft")
							.disabled(self.busy)
							.on_click(cx.listener(|screen, _, window, cx| screen.save_post(false, window, cx))),
					)
					.child(
						Button::new("post-schedule")
							.small()
							.primary()
							.label("Save and schedule")
							.tooltip("It still waits for your approval")
							.disabled(self.busy)
							.on_click(cx.listener(|screen, _, window, cx| screen.save_post(true, window, cx))),
					),
			)
			.into_any_element()
	}
}

#[cfg(test)]
mod tests {
	use super::*;

	/// The server replaces the fields of a target as a whole.
	#[test]
	fn an_edit_keeps_the_fields_the_form_does_not_show() {
		let kept = json!({"ai_disclosure": true, "tags": ["light"], "visibility": "public"});
		let choice = Choice {
			visibility: "private".to_owned(),
			made_for_kids: Some(false),
			kept: kept.as_object().cloned().unwrap_or_default(),
		};

		assert_eq!(
			Value::Object(choice.fields()),
			json!({"ai_disclosure": true, "tags": ["light"], "visibility": "private", "made_for_kids": false})
		);
	}
}
