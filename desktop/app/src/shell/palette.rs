//! The command palette, Ctrl+K (design 17): every screen, every project and the window commands.

use gpui_kit::assets::IconName;
use gpui_kit::component::WindowExt;
use gpui_kit::component::command::{Command, CommandGroup, CommandItem, CommandState};
use gpui_kit::prelude::*;
use gpui_kit::{Context, Entity, Window, px};
use serde::Deserialize;

use crate::app::{self, ToggleTheme, navigate};
use crate::load;
use crate::route::{NAVIGATION, Route};

#[derive(Deserialize)]
struct Project {
	id: String,
	name: String,
}

#[derive(Deserialize)]
struct Projects {
	projects: Vec<Project>,
}

pub struct CommandPalette {
	state: Entity<CommandState>,
	projects: Vec<Project>,
}

impl CommandPalette {
	pub fn open(window: &mut Window, cx: &mut gpui_kit::App) {
		window.close_all_dialogs(cx);

		let view = cx.new(|cx| {
			load::call(
				cx,
				|client| client.get::<Projects>("/projects"),
				// Without the server the palette still offers the screens.
				|palette: &mut Self, result, _| palette.projects = result.map(|p| p.projects).unwrap_or_default(),
			);

			Self {
				state: cx.new(|cx| CommandState::new(window, cx)),
				projects: Vec::new(),
			}
		});
		let state = view.read(cx).state.clone();

		window.open_dialog(cx, move |dialog, _, _| dialog.w(px(560.)).child(view.clone()));
		window.defer(cx, move |window, cx| {
			state.update(cx, |state, cx| state.focus(window, cx))
		});
	}

	/// The commands in the order they are listed; the index of a choice points into the same order.
	fn targets(&self) -> (Vec<Target>, Vec<Target>) {
		let screens = NAVIGATION
			.iter()
			.flat_map(|(_, routes)| routes.iter())
			.chain([&Route::Settings, &Route::Account])
			.map(|route| Target::Go(route.clone(), format!("Go to {}", route.title())))
			.chain([Target::Theme, Target::Chat])
			.collect();
		let projects = self
			.projects
			.iter()
			.map(|project| Target::Go(Route::Project(project.id.clone()), project.name.clone()))
			.collect();

		(screens, projects)
	}
}

#[derive(Debug, Clone)]
enum Target {
	Go(Route, String),
	Theme,
	Chat,
}

impl Target {
	fn item(&self) -> CommandItem {
		match self {
			Self::Go(Route::Project(_), name) => CommandItem::new().label(name.clone()).icon(IconName::Folder),
			Self::Go(_, label) => CommandItem::new().label(label.clone()).icon(IconName::ArrowRight),
			Self::Theme => CommandItem::new()
				.label("Switch theme (Ink / Paper)")
				.icon(IconName::Sun),
			Self::Chat => CommandItem::new().label("Toggle agent chat").icon(IconName::Bot),
		}
	}

	fn run(&self, window: &mut Window, cx: &mut gpui_kit::App) {
		window.close_dialog(cx);

		match self {
			Self::Go(route, _) => navigate(route.clone(), window, cx),
			Self::Theme => window.dispatch_action(Box::new(ToggleTheme), cx),
			Self::Chat => app::toggle_chat(window, cx),
		}
	}
}

impl Render for CommandPalette {
	fn render(&mut self, _: &mut Window, _: &mut Context<Self>) -> impl IntoElement {
		let (screens, projects) = self.targets();
		let groups = [screens, projects];
		let chosen = groups.clone();

		Command::new(&self.state)
			.placeholder("Search commands and projects…")
			.group(
				CommandGroup::new()
					.label("Commands")
					.items(groups[0].iter().map(Target::item)),
			)
			.group(
				CommandGroup::new()
					.label("Projects")
					.items(groups[1].iter().map(Target::item)),
			)
			.on_confirm(move |index, window, cx| {
				if let Some(target) = chosen.get(index.section).and_then(|group| group.get(index.row)) {
					target.run(window, cx);
				}
			})
	}
}
