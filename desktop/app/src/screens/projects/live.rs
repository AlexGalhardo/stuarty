//! Drives the project dialogs and list against a real server.

// A test stops at the first thing that is not there.
#![allow(clippy::expect_used)]

use gpui_kit::{AppContext, TestAppContext};

use super::form;
use super::model::{list_projects, project_detail};
use super::{ProjectsScreen, bundle};
use crate::testkit::{dialog_open, unique, window};

#[gpui_kit::test]
#[ignore = "needs a running server, see testkit"]
fn creates_refuses_exports_and_trashes_a_project(cx: &mut TestAppContext) {
	let (client, cx) = window(cx);
	let name = unique("Live");
	super::form::live::create(&name, cx);

	let made = list_projects(&client, "active")
		.expect("projects")
		.into_iter()
		.find(|p| p.name == name)
		.expect("the new project");
	assert_eq!(made.kind, "text");

	// The same form edits it.
	let detail = project_detail(&client, &made.id).expect("detail");
	cx.update(|window, cx| form::open_edit(&detail, window, cx, |_, _, _| {}));
	assert!(dialog_open(cx));
	cx.update(gpui_kit::component::WindowExt::close_dialog);

	let path = std::env::temp_dir().join(format!("{}.vvbundle", made.id));
	bundle::export_to(&client, &made.id, &path).expect("export");
	let copy = bundle::import_from(&client, &path.display().to_string()).expect("import");
	assert_ne!(copy, made.id);
	std::fs::remove_file(path).ok();

	let screen = cx.update(|window, cx| cx.new(|cx| ProjectsScreen::new(window, cx)));
	cx.run_until_parked();

	for id in [&made.id, &copy] {
		screen.update_in(cx, |screen, window, cx| screen.trash(id, window, cx));
		cx.run_until_parked();
	}

	screen.update_in(cx, |screen, window, cx| screen.restore(&made.id, window, cx));
	cx.run_until_parked();
	screen.update_in(cx, |screen, window, cx| screen.duplicate(&made.id, window, cx));
	cx.run_until_parked();

	let active = list_projects(&client, "active").expect("projects");
	assert!(active.iter().any(|p| p.id == made.id));
	assert!(active.iter().all(|p| p.id != copy));
}

#[gpui_kit::test]
#[ignore = "needs a running server, see testkit"]
fn makes_a_project_from_a_template(cx: &mut TestAppContext) {
	let (client, cx) = window(cx);
	let template = super::templates::list_templates(&client)
		.expect("templates")
		.into_iter()
		.find(|t| t.slots.iter().any(|s| s.kind == "text"))
		.expect("a template with text");

	super::templates::live::instantiate(template, cx);
}
