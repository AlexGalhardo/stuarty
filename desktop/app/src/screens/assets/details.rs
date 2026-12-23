//! The drawer of one file: what it is, its tags, where it is used and what can be done with it.

use gpui_kit::assets::IconName;
use gpui_kit::component::button::{Button, ButtonVariants};
use gpui_kit::component::input::Input;
use gpui_kit::component::switch::Switch;
use gpui_kit::component::{Icon, Sizable, StyledExt, h_flex, v_flex};
use gpui_kit::prelude::*;
use gpui_kit::{Context, Div, ObjectFit, SharedString, Stateful, div, img, px};
use serde_json::json;

use super::AssetsScreen;
use super::dialogs;
use super::model::{Asset, asset_path};
use crate::app::navigate;
use crate::route::Route;
use crate::theme::palette;
use crate::ui::Named as _;
use crate::ui::{Tone, badge, card, muted};

impl AssetsScreen {
	fn facts(asset: &Asset, cx: &Context<Self>) -> Div {
		let p = palette(cx);
		let mut rows = vec![("Kind", asset.kind_label().to_owned())];

		if asset.width > 0 {
			rows.push(("Resolution", format!("{} \u{d7} {}", asset.width, asset.height)));
		}

		if asset.duration_ms > 0 {
			let seconds = asset.duration_ms as f64 / 1000.;
			rows.push(("Duration", format!("{seconds:.1} s")));
		}

		if let Some(size) = asset.bytes {
			rows.push(("Size", crate::screens::projects::format::bytes(size)));
		}

		rows.push(("Origin", asset.origin_label().to_owned()));

		for (label, value) in [
			("Provider", &asset.origin.provider),
			("Model", &asset.origin.model),
			("Source", &asset.origin.source),
		] {
			if !value.is_empty() {
				rows.push((label, value.clone()));
			}
		}

		let rights = if asset.origin.rights_note.is_empty() {
			"Not stated".to_owned()
		} else {
			asset.origin.rights_note.clone()
		};
		rows.push(("Rights", rights));

		card(cx)
			.bg(p.background)
			.gap_1()
			.children(rows.into_iter().map(|(label, value)| {
				h_flex()
					.justify_between()
					.items_start()
					.gap_2()
					.child(muted(label, cx).flex_shrink_0())
					.child(crate::ui::mono(value).min_w_0().text_right())
			}))
	}

	fn tags(&self, asset: &Asset, cx: &mut Context<Self>) -> Div {
		let chips: Vec<Stateful<Div>> = asset
			.tags
			.iter()
			.map(|tag| {
				let (hash, removed) = (asset.hash.clone(), tag.clone());

				badge(Tone::Neutral, tag.clone(), cx)
					.child(Icon::new(IconName::Close).size_3())
					.id(SharedString::from(format!("tag-{tag}")))
					.named(format!("Remove tag {tag}"))
					.cursor_pointer()
					.on_click(cx.listener(move |screen, _, window, cx| {
						let path = format!("{}/tags", asset_path(&hash));
						screen.send(path, json!({"remove": [removed]}), window, cx);
					}))
			})
			.collect();

		v_flex()
			.gap_2()
			.child(div().font_semibold().child("Tags"))
			.when(!chips.is_empty(), |this| {
				this.child(h_flex().gap_1().flex_wrap().children(chips))
			})
			.child(
				h_flex()
					.gap_2()
					.child(div().flex_1().child(Input::new(&self.tag_input).small()))
					.child(
						Button::new("add-tag")
							.outline()
							.small()
							.label("Add")
							.on_click(cx.listener(|screen, _, window, cx| screen.add_tag(window, cx))),
					),
			)
	}

	fn uses(asset: &Asset, cx: &mut Context<Self>) -> Div {
		let p = palette(cx);
		let rows: Vec<Stateful<Div>> = asset
			.allocations
			.iter()
			.enumerate()
			.map(|(index, use_)| {
				let project = use_.project_id.clone();
				let title = if use_.project_name.is_empty() {
					use_.target_title.clone()
				} else {
					use_.project_name.clone()
				};

				crate::ui::row(cx)
					.id(SharedString::from(format!("use-{index}")))
					.named(format!("Used in {title}"))
					.cursor_pointer()
					.child(Icon::new(IconName::Folder).size_4().text_color(p.accent_text))
					.child(
						v_flex()
							.min_w_0()
							.child(div().truncate().child(title))
							.child(muted(format!("{} \u{b7} {}", use_.target_kind, use_.target_title), cx)),
					)
					.on_click(move |_, window, cx| {
						if !project.is_empty() {
							navigate(Route::Project(project.clone()), window, cx);
						}
					})
			})
			.collect();

		v_flex()
			.gap_2()
			.child(div().font_semibold().child(format!("Used in ({})", rows.len())))
			.when(rows.is_empty(), |this| this.child(muted("No project uses it yet.", cx)))
			.children(rows)
	}

	pub(super) fn drawer(&self, asset: &Asset, cx: &mut Context<Self>) -> Stateful<Div> {
		let p = palette(cx);
		let preview = div()
			.h(px(150.))
			.flex_shrink_0()
			.rounded(px(8.))
			.overflow_hidden()
			.bg(p.sunken)
			.flex()
			.items_center()
			.justify_center()
			.map(|this| match self.thumbs.get(&asset.hash) {
				Some(image) => this.child(img(image).size_full().object_fit(ObjectFit::Contain)),
				None => this.child(Icon::new(super::icon_of(asset)).size_8().text_color(p.muted)),
			});
		let (state_tone, state) = match asset.state.as_str() {
			"ready" => (Tone::Success, "Ready"),
			"failed" => (Tone::Danger, "Failed"),
			_ => (Tone::Warning, "Importing"),
		};
		let hash = asset.hash.clone();
		let reusable = asset.reusable;
		let (rename, details) = (asset.clone(), asset.clone());
		let reveal = asset.hash.clone();

		v_flex()
			.id("asset-details")
			.w(px(300.))
			.flex_shrink_0()
			.h_full()
			.overflow_y_scroll()
			.p_4()
			.gap_3()
			.bg(p.surface)
			.border_l_1()
			.border_color(p.border)
			.child(
				h_flex()
					.justify_between()
					.child(div().font_semibold().child("Asset Details"))
					.child(badge(state_tone, state, cx)),
			)
			.child(preview)
			.child(div().font_semibold().child(asset.name.clone()))
			.children((!asset.description.is_empty()).then(|| muted(asset.description.clone(), cx)))
			.children((!asset.origin.prompt.is_empty()).then(|| muted(format!("Prompt: {}", asset.origin.prompt), cx)))
			.child(Self::facts(asset, cx))
			.child(
				h_flex()
					.justify_between()
					.child(muted("Reuse in other projects", cx))
					.child(
						Switch::new("reusable")
							.accessibility_label("Reuse in other projects")
							.checked(reusable)
							.on_click(cx.listener(move |screen, checked: &bool, window, cx| {
								screen.put(asset_path(&hash), json!({"reusable": checked}), window, cx);
							})),
					),
			)
			.child(self.tags(asset, cx))
			.child(Self::uses(asset, cx))
			.child(
				h_flex()
					.gap_2()
					.child(
						Button::new("reveal")
							.outline()
							.small()
							.flex_1()
							.icon(IconName::FolderOpen)
							.label("Reveal on disk")
							.on_click(cx.listener(move |screen, _, window, cx| screen.reveal(&reveal, window, cx))),
					)
					.child(
						Button::new("rename")
							.outline()
							.small()
							.icon(IconName::PenLine)
							.label("Rename")
							.on_click(cx.listener(move |_, _, window, cx| {
								let refresh = AssetsScreen::refresher(cx);
								dialogs::rename(&rename, window, cx, refresh);
							})),
					),
			)
			.child(
				Button::new("edit-details")
					.ghost()
					.small()
					.label("Edit description and rights")
					.on_click(cx.listener(move |_, _, window, cx| {
						let refresh = AssetsScreen::refresher(cx);
						dialogs::describe(&details, window, cx, refresh);
					})),
			)
	}
}
