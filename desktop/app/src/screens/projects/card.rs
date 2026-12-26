//! What a project looks like in a list: its picture, its measures and where it opens.

use std::sync::Arc;

use gpui_kit::assets::IconName;
use gpui_kit::component::{Icon, StyledExt, h_flex, v_flex};
use gpui_kit::prelude::*;
use gpui_kit::{App, Div, Image, ObjectFit, div, img, px};

use super::model::{ProjectSummary, kind_label, step_title, text_kind_label};
use crate::format::{ago, clock, plural, short_date};
use crate::theme::palette;
use crate::ui::{Tone, badge};

pub fn kind_icon(kind: &str) -> IconName {
	match kind {
		"video" => IconName::Clapperboard,
		"image" => IconName::Image,
		"text" => IconName::PenLine,
		_ => IconName::Folder,
	}
}

/// The measures line of a card, only from what the project holds.
pub fn measures(project: &ProjectSummary) -> String {
	let mut parts = Vec::new();

	if project.width > 0 && project.height > 0 {
		parts.push(format!("{}\u{d7}{}", project.width, project.height));

		if !project.fps.is_empty() {
			parts.push(format!("{} fps", project.fps));
		}

		if project.duration.seconds > 0. {
			parts.push(clock(project.duration.seconds));
		}
	} else if let Some(text) = &project.text_summary {
		parts.push(text_kind_label(&text.text_kind).to_owned());
		parts.push(plural(text.words, "word"));
		parts.push(format!("{} min read", text.reading_minutes));
	} else {
		parts.push(format!("{} project", kind_label(&project.kind)));
	}

	parts.join(" \u{b7} ")
}

pub fn freshness(project: &ProjectSummary, now: i64) -> String {
	let mut text = format!("Updated {}", ago(&project.updated_at, now));

	if let Some(next) = &project.next_post_at {
		text.push_str(&format!(" \u{b7} Scheduled {}", short_date(next)));
	} else if project.timelines > 0 {
		text.push_str(&format!(" \u{b7} {}", plural(project.timelines, "timeline")));
	}

	text
}

fn excerpt(project: &ProjectSummary) -> Option<String> {
	let text = project.text_summary.as_ref()?;
	let flat = text
		.excerpt
		.split_whitespace()
		.filter(|word| !word.chars().all(|c| c == '#'))
		.collect::<Vec<_>>()
		.join(" ");

	(!flat.is_empty()).then(|| flat.chars().take(110).collect())
}

/// The top of a card: the rendered frame of a video, or the opening words of a text.
pub fn cover(project: &ProjectSummary, picture: Option<Arc<Image>>, cx: &App) -> Div {
	let p = palette(cx);
	let tone = match project.kind.as_str() {
		"video" => Tone::Accent,
		"image" => Tone::Agent,
		_ => Tone::Neutral,
	};
	let (_, soft) = tone.colors(&p);
	let pictured = picture.is_some();

	div()
		.relative()
		.h(px(142.))
		.w_full()
		.rounded(px(6.))
		.overflow_hidden()
		.bg(if project.kind == "text" { p.sunken } else { soft })
		.children(picture.map(|image| img(image).size_full().object_fit(ObjectFit::Contain)))
		.when(!pictured && excerpt(project).is_none(), |this| {
			this.child(
				div()
					.size_full()
					.flex()
					.items_center()
					.justify_center()
					.child(Icon::new(kind_icon(&project.kind)).size_8().text_color(p.muted)),
			)
		})
		.children(excerpt(project).filter(|_| !pictured).map(|text| {
			div()
				.absolute()
				.left(px(12.))
				.right(px(12.))
				.bottom(px(10.))
				.text_size(px(13.))
				.text_color(p.muted)
				.font_semibold()
				.child(text)
		}))
		.child(
			h_flex()
				.absolute()
				.top(px(10.))
				.left(px(10.))
				.right(px(10.))
				.justify_between()
				.child(
					badge(Tone::Neutral, "", cx)
						.child(Icon::new(kind_icon(&project.kind)).size_3())
						.child(kind_label(&project.kind)),
				)
				.children(
					(!project.current_step.is_empty())
						.then(|| badge(Tone::Accent, step_title(&project.current_step), cx)),
				),
		)
}

pub fn title_block(project: &ProjectSummary, now: i64, cx: &App) -> Div {
	let p = palette(cx);

	v_flex()
		.gap_1()
		.child(div().font_semibold().truncate().child(project.name.clone()))
		.child(crate::ui::mono(measures(project)).text_color(p.muted).truncate())
		.child(
			div()
				.text_size(px(12.))
				.text_color(p.muted)
				.truncate()
				.child(freshness(project, now)),
		)
}

#[cfg(test)]
mod tests {
	use super::*;
	use crate::screens::projects::model::{TextSummary, TimeValue};

	#[test]
	fn measures_a_video_and_a_text() {
		let video = ProjectSummary {
			width: 1080,
			height: 1920,
			fps: "30".to_owned(),
			duration: TimeValue { seconds: 15. },
			..ProjectSummary::default()
		};
		assert_eq!(measures(&video), "1080\u{d7}1920 \u{b7} 30 fps \u{b7} 00:15");

		let text = ProjectSummary {
			kind: "text".to_owned(),
			text_summary: Some(TextSummary {
				text_kind: "post".to_owned(),
				words: 420,
				reading_minutes: 2,
				excerpt: "# Title\n\nStand with your back".to_owned(),
				..TextSummary::default()
			}),
			..ProjectSummary::default()
		};
		assert_eq!(measures(&text), "Blog post \u{b7} 420 words \u{b7} 2 min read");
		assert_eq!(excerpt(&text).as_deref(), Some("Title Stand with your back"));
	}
}
