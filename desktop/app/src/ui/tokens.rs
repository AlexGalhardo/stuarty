//! Design system tokens shared across all Stuarty desktop screens (`design/system/README.md`).
//!
//! All spacing follows a 4 px base grid so padding, gaps, radii, control heights, and typography remain uniform
//! across every view in Ink (Dark) and Paper (Light) themes.

use gpui_kit::{Pixels, px};

// 4 px base spacing scale.
pub const SPACE_1: Pixels = px(4.);
pub const SPACE_2: Pixels = px(8.);
pub const SPACE_3: Pixels = px(12.);
pub const SPACE_4: Pixels = px(16.);
pub const SPACE_5: Pixels = px(20.);
pub const SPACE_6: Pixels = px(24.);
pub const SPACE_7: Pixels = px(28.);
pub const SPACE_8: Pixels = px(32.);

// Semantic layout spacing.
pub const PAGE_PADDING: Pixels = SPACE_7;
pub const PAGE_GAP: Pixels = SPACE_4;
pub const CARD_PADDING: Pixels = SPACE_4;
pub const CARD_INNER_GAP: Pixels = SPACE_3;
pub const CARD_GAP: Pixels = SPACE_4;
pub const AUTH_CARD_PADDING: Pixels = SPACE_5;
pub const AUTH_FOOTER_GAP: Pixels = SPACE_6;

// Radii.
pub const CARD_RADIUS: Pixels = px(10.);
pub const CONTROL_RADIUS: Pixels = px(6.);
pub const BADGE_HEIGHT: Pixels = px(26.);

// Shell & rail dimensions.
pub const TITLE_BAR_HEIGHT: Pixels = px(42.);
pub const SIDEBAR_WIDTH: Pixels = px(226.);
pub const STATUS_BAR_HEIGHT: Pixels = px(32.);
pub const SETTINGS_NAV_WIDTH: Pixels = px(264.);
pub const AUTH_CARD_WIDTH: Pixels = px(480.);
pub const AUTH_CREATE_WIDTH: Pixels = px(420.);

// Typography scale (+20% comfortable desktop default).
pub const TYPE_PAGE: Pixels = px(26.);
pub const TYPE_SECTION: Pixels = px(18.);
pub const TYPE_BODY: Pixels = px(15.5);
pub const TYPE_CAPTION: Pixels = px(14.);
pub const TYPE_OVERLINE: Pixels = px(13.);

/// Solid orange accent for the DoClip-style in-app auto-updater (`0%..100%`).
pub const UPDATE_ORANGE_DARK: u32 = 0x00F9_7316;
pub const UPDATE_ORANGE_LIGHT: u32 = 0x00EA_580C;
