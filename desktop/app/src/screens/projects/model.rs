//! What the content screens read about projects, and the words they use for the answers of the server.

use serde::Deserialize;

use crate::api::{ApiError, Client, encode};
use crate::ui::Tone;

/// Pages a list is followed for, so that a broken cursor cannot loop for ever.
const MAX_PAGES: usize = 20;

#[derive(Debug, Clone, Default, Deserialize)]
#[serde(default)]
pub struct TimeValue {
	pub seconds: f64,
}

#[derive(Debug, Clone, Default, Deserialize)]
#[serde(default)]
pub struct TextSummary {
	pub item_id: String,
	pub text_kind: String,
	pub words: usize,
	pub reading_minutes: usize,
	pub excerpt: String,
}

#[derive(Debug, Clone, Default, Deserialize)]
#[serde(default)]
pub struct ProjectSummary {
	pub id: String,
	pub name: String,
	pub kind: String,
	pub width: u32,
	pub height: u32,
	pub fps: String,
	pub duration: TimeValue,
	pub text_summary: Option<TextSummary>,
	pub current_step: String,
	pub next_post_at: Option<String>,
	pub timelines: usize,
	pub timeline_id: String,
	pub updated_at: String,
}

#[derive(Deserialize)]
struct ProjectPage {
	#[serde(default)]
	projects: Vec<ProjectSummary>,
	#[serde(default)]
	next_cursor: Option<String>,
}

/// Every project in `state` (`active` or `trashed`), newest first as the server lists them.
pub fn list_projects(client: &Client, state: &str) -> Result<Vec<ProjectSummary>, ApiError> {
	let mut all = Vec::new();
	let mut cursor: Option<String> = None;

	for _ in 0..MAX_PAGES {
		let after = cursor.map(|c| format!("&cursor={}", encode(&c))).unwrap_or_default();
		let page: ProjectPage = client.get(&format!("/projects?state={state}&limit=100{after}"))?;
		all.extend(page.projects);
		cursor = page.next_cursor;

		if cursor.is_none() {
			break;
		}
	}

	Ok(all)
}

#[derive(Debug, Clone, Default, PartialEq, Deserialize, serde::Serialize)]
#[serde(default)]
pub struct Goal {
	pub specific: String,
	pub measurable: String,
	pub achievable: String,
	pub relevant: String,
	pub time_bound: String,
	pub due: String,
}

#[derive(Debug, Clone, Default, Deserialize)]
#[serde(default)]
pub struct Item {
	pub id: String,
	pub kind: String,
	pub title: String,
	pub text_kind: String,
	pub timeline_id: String,
	pub job_id: String,
	pub format: String,
	pub updated_at: String,
}

#[derive(Debug, Clone, Default, Deserialize)]
#[serde(default)]
pub struct Cost {
	pub micros: i64,
	pub currency: String,
}

#[derive(Debug, Clone, Default, Deserialize)]
#[serde(default)]
pub struct Step {
	pub id: String,
	pub state: String,
	pub optional: bool,
	pub actor: String,
	pub tool: String,
	pub skill: String,
	pub cost: Vec<Cost>,
	pub spent: Vec<Cost>,
}

#[derive(Debug, Clone, Default, Deserialize)]
#[serde(default)]
pub struct Workflow {
	pub steps: Vec<Step>,
	pub current: String,
}

impl Workflow {
	/// The position of the current step among the steps, starting at 1.
	pub fn current_position(&self) -> Option<usize> {
		self.steps.iter().position(|s| s.id == self.current).map(|i| i + 1)
	}

	pub fn done(&self) -> usize {
		self.steps.iter().filter(|s| s.state == "done").count()
	}

	pub fn current_step(&self) -> Option<&Step> {
		self.steps.iter().find(|s| s.id == self.current)
	}

	/// Estimated (pending or approved) cost of the steps, one total per currency.
	pub fn estimated(&self) -> Vec<Cost> {
		let mut totals: Vec<Cost> = Vec::new();

		for cost in self.steps.iter().flat_map(|s| &s.cost) {
			match totals.iter_mut().find(|t| t.currency == cost.currency) {
				Some(total) => total.micros = total.micros.saturating_add(cost.micros),
				None => totals.push(cost.clone()),
			}
		}

		totals
	}
}

#[derive(Debug, Clone, Default, Deserialize)]
#[serde(default)]
pub struct ProjectDetail {
	pub project_id: String,
	pub name: String,
	pub description: String,
	pub goal: Goal,
	pub complete: bool,
	pub kind: String,
	pub state: String,
	pub width: u32,
	pub height: u32,
	pub fps: String,
	pub duration: TimeValue,
	pub items: Vec<Item>,
	pub workflow: Workflow,
	pub text_summary: Option<TextSummary>,
}

pub fn project_detail(client: &Client, id: &str) -> Result<ProjectDetail, ApiError> {
	client.get(&format!("/projects/{}", encode(id)))
}

pub fn kind_label(kind: &str) -> &'static str {
	match kind {
		"video" => "Video",
		"image" => "Image",
		"text" => "Text",
		_ => "Undecided",
	}
}

pub fn text_kind_label(kind: &str) -> &'static str {
	match kind {
		"script" => "Script",
		"post" => "Blog post",
		"caption" => "Caption",
		_ => "Copy",
	}
}

pub fn step_title(id: &str) -> &'static str {
	match id {
		"briefing" => "Briefing",
		"choice" => "Choice",
		"script" => "Script",
		"writing" => "Writing",
		"recording" => "Footage",
		"editing" => "Edit",
		"finishing" => "Finishing",
		"review" => "Review",
		"approval" => "Approval",
		"publication" => "Publishing",
		_ => "Step",
	}
}

pub fn step_about(id: &str, kind: &str) -> &'static str {
	match id {
		"briefing" => "What to make, for whom and by when.",
		"choice" => "Decide what the project becomes: text, video or image.",
		"script" => "Hook, beats and call to action.",
		"writing" => "Draft the text of this project.",
		"recording" => "Record or import camera takes.",
		"editing" if kind == "image" => "Compose the picture and its text.",
		"editing" => "Cut the timeline, captions and sound.",
		"finishing" => "Color grade, loudness and the final file.",
		"review" => "Read it once more before it goes out.",
		"approval" => "A person checks before paid generation or posting.",
		"publication" => "Schedule it to the connected networks.",
		_ => "",
	}
}

pub fn actor_label(actor: &str) -> &'static str {
	match actor {
		"person" => "You",
		"agent" => "Agent",
		_ => "You + Agent",
	}
}

pub fn step_state(state: &str) -> (Tone, &'static str) {
	match state {
		"done" => (Tone::Success, "Done"),
		"current" => (Tone::Accent, "Current"),
		"waiting" => (Tone::Warning, "Waiting"),
		"upcoming" => (Tone::Neutral, "Upcoming"),
		"skipped" => (Tone::Neutral, "Skipped"),
		_ => (Tone::Neutral, "Unknown"),
	}
}

/// The trail of the design, drawn from the workflow of the server.
pub fn trail_steps(workflow: &Workflow) -> Vec<crate::ui::Step> {
	use crate::ui::StepState;

	workflow
		.steps
		.iter()
		.map(|step| {
			let state = match step.state.as_str() {
				"done" => StepState::Done,
				"current" | "waiting" => StepState::Current,
				"skipped" => StepState::Skipped,
				_ => StepState::Upcoming,
			};
			let (_, mut note) = step_state(&step.state);

			if step.state == "current" {
				note = "Current step";
			} else if step.state == "upcoming" && step.id == "approval" {
				note = "You decide";
			} else if step.state == "upcoming" && step.optional {
				note = "Optional";
			}

			crate::ui::Step {
				title: step_title(&step.id).into(),
				note: note.into(),
				state,
			}
		})
		.collect()
}

#[cfg(test)]
mod tests {
	use super::*;

	fn step(id: &str, state: &str, cost: i64) -> Step {
		Step {
			id: id.to_owned(),
			state: state.to_owned(),
			cost: (cost > 0)
				.then(|| Cost {
					micros: cost,
					currency: "USD".to_owned(),
				})
				.into_iter()
				.collect(),
			..Step::default()
		}
	}

	#[test]
	fn reads_the_position_and_the_costs_of_a_workflow() {
		let workflow = Workflow {
			steps: vec![
				step("briefing", "done", 0),
				step("script", "current", 1_000),
				step("approval", "upcoming", 2_000),
			],
			current: "script".to_owned(),
		};

		assert_eq!(workflow.current_position(), Some(2));
		assert_eq!(workflow.done(), 1);
		assert_eq!(workflow.estimated().first().map(|c| c.micros), Some(3_000));
		assert_eq!(Workflow::default().current_position(), None);
	}

	#[test]
	fn decodes_a_project_with_absent_members() -> Result<(), serde_json::Error> {
		let detail: ProjectDetail = serde_json::from_str(r#"{"project_id":"prj_1","name":"A","kind":"text"}"#)?;

		assert_eq!(detail.kind, "text");
		assert!(detail.items.is_empty() && detail.workflow.steps.is_empty());

		Ok(())
	}
}
