# Stuarty Design System

One set of values for the native **Stuarty Desktop (GPUI Kit)** application (`desktop/app/src/theme.rs` and `desktop/app/src/ui/tokens.rs`). Every new or changed screen, in FigCraft or in Rust code, uses only the tokens listed here.

Editable file: [`stuarty-design-system.figcraft`](./stuarty-design-system.figcraft). Exported in both **Ink (Dark)** and **Paper (Light)** themes as `<board>/<board>-<theme>-theme.png`:

| Board | Dark (Ink) | Light (Paper) | Shows |
| --- | --- | --- | --- |
| `colors` | [`colors-dark-theme.png`](./colors/colors-dark-theme.png) | [`colors-light-theme.png`](./colors/colors-light-theme.png) | Surface hierarchy, borders, semantic accents, WCAG 2.2 AA contrast |
| `scales` | [`scales-dark-theme.png`](./scales/scales-dark-theme.png) | [`scales-light-theme.png`](./scales/scales-light-theme.png) | 4 px spacing grid, radii, typography scale, mono tokens |
| `components` | [`components-dark-theme.png`](./components/components-dark-theme.png) | [`components-light-theme.png`](./components/components-light-theme.png) | GPUI Kit buttons, inputs, switches, badges, cards, sliders, docks |

## 1. Color Tokens (WCAG 2.2 AA)

| Token | Ink (Dark) | Paper (Light) | Use |
| --- | --- | --- | --- |
| `sunken` | `#0F1015` | `#F3F1EA` | Sidebar, TitleBar, StatusBar, code blocks |
| `background` | `#15161C` | `#FAF9F5` | Page canvas behind cards |
| `surface` | `#1B1C24` | `#FFFFFF` | Cards, primary panels, auth card |
| `raised` | `#22242D` | `#F6F4EE` | Inset rows, inputs, secondary buttons, popovers |
| `hover` | `#2A2C37` | `#EAE7DD` | Interactive hover background |
| `selected` | `#1C1C45` | `#E9E8FC` | Selected sidebar nav item, active tab/card |
| `border` | `#2D3040` | `#DCD8CB` | Card borders, section dividers |
| `border_strong` | `#4C5166` | `#A5A08E` | Input outlines, switch tracks, scrollbars |
| `text` | `#EEEFF4` | `#1E1D18` | Primary body & heading copy |
| `muted` | `#9497A8` | `#6B675A` | Secondary copy, labels, timestamps |
| `accent` | `#5B5DEA` | `#4339CC` | Primary CTA, focus rings, active outline |
| `agent` | `#3DDCC8` | `#0F6F67` | Agent status, skills, tool attribution |
| `success` | `#35A85F` | `#166A38` | Completed steps, verified checks, valid rules |
| `warning` | `#E3A32B` | `#9A6500` | Human approvals pending, caution notices |
| `danger` | `#C9303E` | `#B12532` | Errors, destructive confirmations |
| `update` | `#F97316` | `#EA580C` | In-app auto-update CTA & `0%..100%` progress fill |

## 2. Spacing Scale (4 px Base Grid)

Mapped directly in `desktop/app/src/ui/tokens.rs`:

| Token | Value | Use |
| --- | --- | --- |
| `SPACE_1` | `4 px` | Label to input, icon to badge text, title to subtitle |
| `SPACE_2` | `8 px` | Controls side by side, button row gap, icon to label |
| `SPACE_3` | `12 px` | Card internal gap (`CARD_INNER_GAP`), row horizontal padding |
| `SPACE_4` | `16 px` | Card padding (`CARD_PADDING`), gap between cards (`CARD_GAP`) |
| `SPACE_5` | `20 px` | Auth card padding (`AUTH_CARD_PADDING`), modal padding |
| `SPACE_6` | `24 px` | Major section separation, auth CTA to footer links (`AUTH_FOOTER_GAP`) |
| `SPACE_7` | `28 px` | Standard scrolling page padding (`PAGE_PADDING`) |
| `SPACE_8` | `32 px` | Settings content padding, empty-state padding |

## 3. Radii, Shell & Control Dimensions

| Token | Value | Use |
| --- | --- | --- |
| `CARD_RADIUS` | `10 px` | Modals and legacy cards |
| `CONTROL_RADIUS` | `6 px` | Inputs, buttons, rows, sidebar items |
| `BADGE_HEIGHT` | `26 px` | Pill badges (`rounded_full`) |
| `CONTROL_HEIGHT` | `34 px` | Standard toolbar/form buttons & inputs (`2rem` @ `17px` root) |
| `TITLE_BAR_HEIGHT` | `42 px` | Top native window chrome |
| `SIDEBAR_WIDTH` | `226 px` | Main Studio navigation rail |
| `STATUS_BAR_HEIGHT` | `32 px` | Bottom live agent & status strip |
| `SETTINGS_NAV_WIDTH` | `264 px` | Inner Settings category rail |
| `AUTH_CARD_WIDTH` | `480 px` | Auth form wide width |
| `AUTH_CREATE_WIDTH` | `420 px` | Flat centered auth form width |

## 4. Typography (+20% Comfortable Desktop Default)

- **UI Font:** `Inter` (`renderer/fonts/Inter-Variable.ttf`), GPUI root `rem` / `font.size` = `17 px`
- **Monospace Font:** `JetBrains Mono` (`renderer/fonts/JetBrainsMono-Variable.ttf`), `mono_font.size` = `14.5 px`

| Role | Size | Weight | Token |
| --- | --- | --- | --- |
| Page Title | `26 px` | Bold | `TYPE_PAGE` |
| Section / Panel Title | `18 px` | SemiBold | `TYPE_SECTION` |
| Body / Nav / Button | `15.5 px` | Regular / Medium | `TYPE_BODY` |
| Caption / Form Label / Mono | `14 px` | Regular | `TYPE_CAPTION` |
| Overline / Micro Label | `13 px` | SemiBold | `TYPE_OVERLINE` |

## 5. Review Checklist (Before Any UI Commit)

- [ ] New or changed screen designed in FigCraft first (`design/desktop/<screen>/<screen>-{dark,light}-theme.png`) and inspected visually.
- [ ] Every color comes from `palette(cx)` — no arbitrary hex literals in screen code.
- [ ] Every padding, gap, radius, and font size uses `ui::tokens` constants (4 px grid).
- [ ] Every clickable control has an accessible name (`.named(...)`, button label, or `.tooltip(...)`) and unique element ID.
- [ ] Minimum window size (`1100×700`) tested with zero clipping or overlap.
