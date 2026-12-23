//! The layer list with its actions, and the quick actions under it.

use gpui_kit::assets::IconName;
use gpui_kit::component::button::{Button, ButtonVariants};
use gpui_kit::component::menu::{DropdownMenu, PopupMenuItem};
use gpui_kit::component::{Disableable, Icon, Sizable, h_flex, v_flex};
use gpui_kit::prelude::*;
use gpui_kit::{Context, Div, Entity, SharedString, Window, div, px};
use serde_json::{Value, json};

use super::editor::Editor;
use super::model::Row;
use crate::screens::video::shared::widgets::{divider, panel};
use crate::theme::palette;
use crate::ui::Named as _;
use crate::ui::{Tone, badge, muted, overline, section_title};

const WIDTH: f32 = 236.;

/// The sizes a design is commonly reflowed to.
const SIZES: [(&str, i64, i64); 4] = [
	("YouTube thumbnail 1280×720", 1280, 720),
	("Vertical 1080×1920", 1080, 1920),
	("Square 1080×1080", 1080, 1080),
	("Portrait 1080×1350", 1080, 1350),
];

fn icon_of(kind: &str) -> IconName {
	match kind {
		"text" => IconName::Type,
		"shape" => IconName::Square,
		"fill" => IconName::PaintBucket,
		"group" => IconName::Folder,
		_ => IconName::Image,
	}
}

type MenuAction = fn(&mut Editor, &mut Window, &mut Context<Editor>);

fn menu_item(entity: &Entity<Editor>, label: &'static str, action: MenuAction) -> PopupMenuItem {
	let entity = entity.clone();

	PopupMenuItem::new(label).on_click(move |_, window, cx| {
		entity.update(cx, |editor, cx| action(editor, window, cx));
	})
}

impl Editor {
	fn layer_row(&self, index: usize, row: &Row<'_>, cx: &mut Context<Self>) -> impl IntoElement + use<> {
		let p = palette(cx);
		let layer = row.layer;
		let id = layer.id.clone();
		let selected = self.selected.as_deref() == Some(id.as_str());
		let toggle = |key: &'static str, icon, tooltip, field: &'static str, value: bool, cx: &mut Context<Self>| {
			let id = id.clone();

			Button::new((key, index))
				.ghost()
				.xsmall()
				.icon(icon)
				.tooltip(tooltip)
				.on_click(cx.listener(move |editor, _, window, cx| {
					cx.stop_propagation();
					let mut args = json!({"layer_id": id});
					args[field] = value.into();
					editor.op("layer.set", args, window, cx);
				}))
		};
		let eye = toggle(
			"eye",
			if layer.visible { IconName::Eye } else { IconName::EyeOff },
			"Show or hide",
			"visible",
			!layer.visible,
			cx,
		);
		let lock = toggle(
			"lock",
			if layer.locked {
				IconName::Lock
			} else {
				IconName::LockOpen
			},
			"Lock or unlock",
			"locked",
			!layer.locked,
			cx,
		);
		let target = id.clone();

		h_flex()
			.id(("layer", index))
			.named(format!("Layer {}", layer.title()))
			.flex_shrink_0()
			.cursor_pointer()
			.ml(px(row.depth as f32 * 12.))
			.h(px(34.))
			.px_1()
			.gap_1()
			.justify_between()
			.rounded(px(6.))
			.border_1()
			.border_color(if selected { p.accent } else { p.border })
			.bg(if selected { p.selected } else { p.raised })
			.child(
				h_flex()
					.gap_2()
					.min_w_0()
					.child(eye)
					.child(Icon::new(icon_of(&layer.kind)).size_3p5())
					.child(div().truncate().child(layer.title())),
			)
			.child(lock)
			.on_click(cx.listener(move |editor, _, window, cx| {
				window.focus(&editor.focus, cx);
				editor.select(Some(target.clone()), window, cx);
			}))
	}

	/// Moves the selected layer among its siblings.
	fn restack(&mut self, up: bool, window: &mut Window, cx: &mut Context<Self>) {
		let Some(index) = self.restacked(up) else { return };
		self.layer_op("layer.move", json!({"index": index}), window, cx);
	}

	fn restacked(&self, up: bool) -> Option<usize> {
		let rows = self.document.as_ref()?.rows();
		let row = rows
			.iter()
			.find(|row| Some(row.layer.id.as_str()) == self.selected.as_deref())?;

		if up {
			Some(row.index + 1).filter(|index| *index < row.siblings)
		} else {
			row.index.checked_sub(1)
		}
	}

	pub(super) fn layers_panel(&self, cx: &mut Context<Self>) -> Div {
		let Some(document) = &self.document else { return div() };
		let rows = document.rows();
		let count = rows.len();
		let entity = cx.entity();
		let add = Button::new("add-layer")
			.small()
			.outline()
			.icon(IconName::Plus)
			.label("Add")
			.dropdown_menu(move |menu, _, _| {
				menu.item(menu_item(&entity, "Text", |e, w, cx| e.add_text(w, cx)))
					.item(menu_item(&entity, "Picture from a file…", |e, w, cx| {
						e.add_picture(false, w, cx)
					}))
					.item(menu_item(&entity, "Rectangle", |e, w, cx| e.add_shape("rect", w, cx)))
					.item(menu_item(&entity, "Rounded rectangle", |e, w, cx| {
						e.add_shape("rounded_rect", w, cx);
					}))
					.item(menu_item(&entity, "Ellipse", |e, w, cx| e.add_shape("ellipse", w, cx)))
					.item(menu_item(&entity, "Star", |e, w, cx| e.add_shape("star", w, cx)))
					.item(menu_item(&entity, "Arrow", |e, w, cx| e.add_shape("arrow", w, cx)))
					.item(menu_item(&entity, "Colour fill", |e, w, cx| e.add_fill(w, cx)))
			});
		let selection = self.selected_layer();
		let action = |id: &'static str, icon, tooltip, enabled: bool| {
			Button::new(id)
				.small()
				.outline()
				.icon(icon)
				.tooltip(tooltip)
				.disabled(!enabled)
		};
		let group = selection.map(|layer| (layer.id.clone(), layer.kind == "group"));
		let actions = h_flex()
			.gap_1()
			.child(
				action("up", IconName::ArrowUp, "Bring forward", self.restacked(true).is_some())
					.on_click(cx.listener(|editor, _, window, cx| editor.restack(true, window, cx))),
			)
			.child(
				action(
					"down",
					IconName::ArrowDown,
					"Send backward",
					self.restacked(false).is_some(),
				)
				.on_click(cx.listener(|editor, _, window, cx| editor.restack(false, window, cx))),
			)
			.child(
				action("duplicate", IconName::Copy, "Duplicate (Ctrl+D)", selection.is_some()).on_click(
					cx.listener(|editor, _, window, cx| editor.layer_op("layer.duplicate", json!({}), window, cx)),
				),
			)
			.child(
				action("group", IconName::Group, "Group or ungroup", selection.is_some()).on_click(cx.listener(
					move |editor, _, window, cx| {
						let Some((id, grouped)) = group.clone() else { return };

						if grouped {
							editor.layer_op("layer.ungroup", json!({}), window, cx);
						} else {
							editor.op("layer.group", json!({"layer_ids": [id]}), window, cx);
						}
					},
				)),
			)
			.child(
				action("remove", IconName::Trash, "Delete (Del)", selection.is_some()).on_click(
					cx.listener(|editor, _, window, cx| editor.layer_op("layer.remove", json!({}), window, cx)),
				),
			);
		let entity = cx.entity();
		let resize = Button::new("resize")
			.small()
			.outline()
			.icon(IconName::Crop)
			.label("Magic Resize")
			.tooltip("Reflows the layers to another size")
			.dropdown_menu(move |mut menu, _, _| {
				for (label, width, height) in SIZES {
					let entity = entity.clone();
					menu = menu.item(PopupMenuItem::new(label).on_click(move |_, window, cx| {
						let args: Value = json!({"width": width, "height": height});
						entity.update(cx, |editor, cx| editor.op("canvas.smart_resize", args, window, cx));
					}));
				}

				menu
			});

		panel(WIDTH, cx)
			.border_r_1()
			.p_3()
			.gap_2()
			.child(
				h_flex()
					.justify_between()
					.child(h_flex().gap_2().child(section_title("Layers")).child(badge(
						Tone::Neutral,
						SharedString::from(count.to_string()),
						cx,
					)))
					.child(add),
			)
			.child(
				v_flex()
					.id("layer-list")
					.flex_1()
					.min_h_0()
					.overflow_y_scroll()
					.gap(px(6.))
					.when(rows.is_empty(), |this| {
						this.child(muted("Nothing on the canvas yet.", cx))
					})
					.children(
						rows.iter()
							.enumerate()
							.map(|(index, row)| self.layer_row(index, row, cx)),
					),
			)
			.child(actions)
			.child(divider(cx))
			.child(overline("QUICK ACTIONS", cx))
			.child(resize)
	}
}
