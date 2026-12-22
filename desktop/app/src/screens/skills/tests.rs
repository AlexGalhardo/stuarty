use gpui_kit::TestAppContext;
use serde_json::Value;

use super::*;
use crate::screens::approvals::common::{set_body, set_text};
use crate::screens::approvals::testing::{click, open, type_into};

#[gpui_kit::test]
#[ignore = "drives a real server"]
fn a_person_writes_reviews_and_exports_a_skill(cx: &mut TestAppContext) {
	let (screen, client, cx) = open(cx, SkillsScreen::new);
	let name = format!("e2e-{}", crate::screens::history::clock::now());

	click(cx, "studio-new");
	let (field, description, source) = screen.read_with(cx, |screen, _| {
		(
			screen.editor.name.clone(),
			screen.editor.description.clone(),
			screen.editor.body.clone(),
		)
	});
	type_into(cx, &field, &name);
	type_into(cx, &description, "Written by the end to end test of the desktop app.");
	screen.update_in(cx, |_, window, cx| {
		set_body(&source, "# Test\n\nUse {{topic}}.\n", window, cx)
	});
	click(cx, "entry-save");
	let skill: Value = client.get(&format!("/library/skills/{name}")).unwrap_or_default();
	assert!(
		skill["body"].as_str().unwrap_or_default().contains("{{topic}}"),
		"{skill}"
	);

	click(cx, "skill-lint");
	click(cx, "skill-export");
	let exported = screen.read_with(cx, |screen, _| screen.editor.exported.clone());
	assert!(exported.is_some_and(|path| path.exists()));

	if skill["entry"]["reviewed"] == false {
		click(cx, "skill-review");
		let skill: Value = client.get(&format!("/library/skills/{name}")).unwrap_or_default();
		assert_eq!(skill["entry"]["reviewed"], true, "{skill}");
	}
}

#[gpui_kit::test]
#[ignore = "drives a real server"]
fn a_person_writes_and_renders_a_prompt_and_an_agent(cx: &mut TestAppContext) {
	let (screen, client, cx) = open(cx, SkillsScreen::new);
	let name = format!("e2e-{}", crate::screens::history::clock::now());

	click(cx, "studio-tab-1");
	click(cx, "studio-new");
	let (field, description, source) = screen.read_with(cx, |screen, _| {
		(
			screen.editor.name.clone(),
			screen.editor.description.clone(),
			screen.editor.body.clone(),
		)
	});
	type_into(cx, &field, &name);
	type_into(cx, &description, "A test prompt");
	screen.update_in(cx, |_, window, cx| set_body(&source, "About {{topic}}.", window, cx));
	click(cx, "entry-save");

	let value = screen.read_with(cx, |screen, _| screen.editor.values.first().map(|(_, v)| v.clone()));
	let Some(value) = value else {
		panic!("the saved prompt offers no variable");
	};
	type_into(cx, &value, "light");
	click(cx, "prompt-render");
	let rendered = screen.read_with(cx, |screen, _| screen.editor.rendered.clone());
	assert_eq!(rendered.as_deref(), Some("About light."));

	click(cx, "studio-tab-2");
	click(cx, "studio-new");
	screen.update_in(cx, |screen, window, cx| {
		set_text(&screen.agents.name, &name, window, cx);
		set_text(&screen.agents.command, "git", window, cx);
	});
	click(cx, "agent-save");
	let profiles: Value = client.get("/agents/profiles").unwrap_or_default();
	assert!(profiles.to_string().contains(&name), "{profiles}");

	screen.update_in(cx, |screen, window, cx| screen.remove_agent(&name, window, cx));
	cx.run_until_parked();
	let profiles: Value = client.get("/agents/profiles").unwrap_or_default();
	assert!(!profiles.to_string().contains(&format!("\"{name}\"")), "{profiles}");
}

#[gpui_kit::test]
#[ignore = "drives a real server"]
fn a_person_imports_a_skill_and_is_asked_before_replacing_one(cx: &mut TestAppContext) {
	use gpui_kit::component::WindowExt;

	let (screen, client, cx) = open(cx, SkillsScreen::new);
	let name = format!("e2e-import-{}", crate::screens::history::clock::now());
	let folder = std::env::temp_dir().join(&name);
	let text = format!("---\nname: {name}\ndescription: Imported by the end to end test.\n---\n\n# Imported\n");

	assert!(std::fs::create_dir_all(&folder).is_ok());
	assert!(std::fs::write(folder.join("SKILL.md"), text).is_ok());
	let path = folder.display().to_string();

	screen.update_in(cx, |screen, window, cx| {
		screen.import_path(path.clone(), false, window, cx)
	});
	cx.run_until_parked();
	let skill: Value = client.get(&format!("/library/skills/{name}")).unwrap_or_default();
	assert_eq!(skill["entry"]["reviewed"], false, "{skill}");

	screen.update_in(cx, |screen, window, cx| {
		screen.import_path(path.clone(), false, window, cx)
	});
	cx.run_until_parked();
	cx.update(|window, cx| assert!(window.has_active_dialog(cx), "no question before replacing"));

	// A test leaves nothing behind; a folder that stays is harmless.
	let _ = std::fs::remove_dir_all(folder);
}
