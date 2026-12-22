/// Every screen of the studio. An editor route without an id opens its picker.
#[derive(Debug, Clone, PartialEq, Eq)]
pub enum Route {
	Home,
	Projects,
	Project(String),
	Writing,
	Record,
	Video(Option<String>),
	Image(Option<String>),
	Sound(Option<String>),
	History,
	Assets,
	BrandKit,
	Skills,
	Memory,
	Approvals,
	Publishing,
	Connections,
	Webhooks,
	Settings,
	Account,
}

/// The groups of the sidebar, in the order of the design.
pub const NAVIGATION: &[(Option<&str>, &[Route])] = &[
	(None, &[Route::Home]),
	(
		Some("CREATE"),
		&[
			Route::Projects,
			Route::Writing,
			Route::Record,
			Route::Video(None),
			Route::Image(None),
			Route::Sound(None),
			Route::History,
		],
	),
	(Some("ASSETS"), &[Route::Assets, Route::BrandKit]),
	(Some("AGENT"), &[Route::Skills, Route::Memory]),
	(Some("PUBLISH"), &[Route::Approvals, Route::Publishing]),
	(Some("CONNECT"), &[Route::Connections, Route::Webhooks]),
];

impl Route {
	pub fn title(&self) -> &'static str {
		match self {
			Self::Home => "Home",
			Self::Projects | Self::Project(_) => "Projects",
			Self::Writing => "Writing",
			Self::Record => "Record",
			Self::Video(_) => "Video Editor",
			Self::Image(_) => "Image Editor",
			Self::Sound(_) => "Sound Editor",
			Self::History => "History",
			Self::Assets => "Media Library",
			Self::BrandKit => "Brand Kit",
			Self::Skills => "Skills & Prompts",
			Self::Memory => "Memory",
			Self::Approvals => "Approvals",
			Self::Publishing => "Publishing",
			Self::Connections => "Connections",
			Self::Webhooks => "Webhooks",
			Self::Settings => "Settings",
			Self::Account => "Account",
		}
	}

	/// The editors take the whole window: the sidebar gives way to their own tool rail.
	pub fn is_editor(&self) -> bool {
		matches!(self, Self::Video(Some(_)) | Self::Image(Some(_)) | Self::Sound(Some(_)))
	}

	/// The name accepted by `--route`, used to open a screen directly.
	pub fn parse(name: &str) -> Option<Self> {
		let (name, id) = match name.split_once(':') {
			Some((name, id)) => (name, Some(id.to_owned())),
			None => (name, None),
		};

		Some(match name {
			"home" => Self::Home,
			"projects" => match id {
				Some(id) => Self::Project(id),
				None => Self::Projects,
			},
			"writing" => Self::Writing,
			"record" => Self::Record,
			"video" => Self::Video(id),
			"image" => Self::Image(id),
			"sound" => Self::Sound(id),
			"history" => Self::History,
			"assets" => Self::Assets,
			"brand" => Self::BrandKit,
			"skills" => Self::Skills,
			"memory" => Self::Memory,
			"approvals" => Self::Approvals,
			"publishing" => Self::Publishing,
			"connections" => Self::Connections,
			"webhooks" => Self::Webhooks,
			"settings" => Self::Settings,
			"account" => Self::Account,
			_ => return None,
		})
	}
}

#[cfg(test)]
mod tests {
	use super::*;

	#[test]
	fn parses_names_and_ids() {
		assert_eq!(Route::parse("home"), Some(Route::Home));
		assert_eq!(Route::parse("video:abc"), Some(Route::Video(Some("abc".to_owned()))));
		assert_eq!(Route::parse("projects:p1"), Some(Route::Project("p1".to_owned())));
		assert_eq!(Route::parse("nope"), None);
	}
}
