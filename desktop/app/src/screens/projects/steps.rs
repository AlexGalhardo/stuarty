//! Where each step of a project is done.

use gpui_kit::{App, Window};

use super::focus;
use super::model::ProjectDetail;
use crate::app::navigate;
use crate::route::Route;

#[derive(Debug, PartialEq)]
enum Place {
	Screen(Route),
	Text { item: String },
}

fn place(step: &str, project: &ProjectDetail) -> Place {
	let trail = || Place::Screen(Route::Project(project.project_id.clone()));
	let timeline = project.items.iter().find(|i| i.kind == "timeline");

	match step {
		"script" | "writing" | "review" => {
			let wanted = if step == "script" { "script" } else { "post" };
			let texts = || project.items.iter().filter(|i| i.kind == "text");

			match texts().find(|i| i.text_kind == wanted).or_else(|| texts().next()) {
				Some(text) => Place::Text { item: text.id.clone() },
				None => trail(),
			}
		}
		"recording" => Place::Screen(Route::Record),
		"editing" if project.kind == "image" => Place::Screen(Route::Image(None)),
		"editing" | "finishing" => match timeline {
			Some(item) => Place::Screen(Route::Video(Some(item.timeline_id.clone()))),
			None => trail(),
		},
		"approval" => Place::Screen(Route::Approvals),
		"publication" => Place::Screen(Route::Publishing),
		_ => trail(),
	}
}

/// Whether [`open`] leads away from the trail of the project.
pub fn leads_elsewhere(step: &str, project: &ProjectDetail) -> bool {
	!matches!(place(step, project), Place::Screen(Route::Project(_)))
}

pub fn open(step: &str, project: &ProjectDetail, window: &mut Window, cx: &mut App) {
	match place(step, project) {
		Place::Screen(route) => navigate(route, window, cx),
		Place::Text { item } => focus::open_text(&project.project_id, &item, window, cx),
	}
}

#[cfg(test)]
mod tests {
	use super::*;
	use crate::screens::projects::model::Item;

	#[test]
	fn leads_each_step_to_its_place() {
		let item = |id: &str, kind: &str, text_kind: &str, timeline: &str| Item {
			id: id.to_owned(),
			kind: kind.to_owned(),
			text_kind: text_kind.to_owned(),
			timeline_id: timeline.to_owned(),
			..Item::default()
		};
		let project = ProjectDetail {
			project_id: "prj_1".to_owned(),
			kind: "video".to_owned(),
			items: vec![
				item("pit_c", "text", "caption", ""),
				item("pit_s", "text", "script", ""),
				item("pit_t", "timeline", "", "tml_1"),
			],
			..ProjectDetail::default()
		};

		assert_eq!(
			place("script", &project),
			Place::Text {
				item: "pit_s".to_owned()
			}
		);
		assert_eq!(
			place("finishing", &project),
			Place::Screen(Route::Video(Some("tml_1".to_owned())))
		);
		assert!(!leads_elsewhere("briefing", &project));
		assert!(!leads_elsewhere("editing", &ProjectDetail::default()));
	}
}
