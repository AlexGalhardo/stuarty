# Stuarty Screen Designs (`design/`)

## Mandatory Rule: Design-First in FigCraft (Designer First, Programmer Second)

Before creating any new screen or changing an existing desktop UI layout in `desktop/app/`:

1. Open or update the editable `.figcraft` file under `design/desktop/` (or `design/system/` for tokens/components) in **both** **Ink (Dark)** and **Paper (Light)** themes using Stuarty's design system tokens.
2. Export PNGs to `design/desktop/<screen>/<screen>-dark-theme.png` and `<screen>-light-theme.png`, save the `.figcraft` file, and visually inspect every exported PNG for WCAG 2.2 AA contrast, alignment, and zero clipping/overlap.
3. Update this `design/README.md` with the screen inventory before writing or modifying GPUI Rust code.

Layout (mirroring `AlexGalhardo/booby/design/`):

- `design/system/` — shared tokens, scales, component boards, and [`system/README.md`](./system/README.md)
- `design/desktop/<screen>/<screen>-<theme>-theme.png` — per-screen folders with Ink Dark and Paper Light renders + editable `.figcraft` sources under `design/desktop/`

## Design System (Follow It on Every Screen)

[`system/README.md`](./system/README.md) holds the single source of truth for colors, 4 px spacing grid, typography, control heights, radii, card anatomy, and review checklist. Editable file: [`system/stuarty-design-system.figcraft`](./system/stuarty-design-system.figcraft).

| Board | Dark (Ink) | Light (Paper) | Shows |
| --- | --- | --- | --- |
| `colors` | [`colors-dark-theme.png`](./system/colors/colors-dark-theme.png) | [`colors-light-theme.png`](./system/colors/colors-light-theme.png) | Color tokens, semantic accents, contrast |
| `scales` | [`scales-dark-theme.png`](./system/scales/scales-dark-theme.png) | [`scales-light-theme.png`](./system/scales/scales-light-theme.png) | 4 px spacing grid, radii, typography |
| `components` | [`components-dark-theme.png`](./system/components/components-dark-theme.png) | [`components-light-theme.png`](./system/components/components-light-theme.png) | Core GPUI Kit component gallery |

## Desktop Screens (GPUI Kit — 25 Screens, Ink Dark & Paper Light)

Editable sources under [`desktop/`](./desktop/):

- [`desktop/stuarty-desktop.figcraft`](./desktop/stuarty-desktop.figcraft) (master desktop suite)
- [`desktop/stuarty-desktop-dark.figcraft`](./desktop/stuarty-desktop-dark.figcraft) & [`desktop/stuarty-desktop-light.figcraft`](./desktop/stuarty-desktop-light.figcraft)
- [`desktop/stuarty-desktop-auth-diagnostics.figcraft`](./desktop/stuarty-desktop-auth-diagnostics.figcraft) (Account 2FA & Diagnostics)
- [`desktop/stuarty-desktop-auth-flat.figcraft`](./desktop/stuarty-desktop-auth-flat.figcraft) (Flat minimal Create Account, Backup Codes, Sign-In, Two-Factor, Recover)
- [`desktop/stuarty-desktop-structured-panels.figcraft`](./desktop/stuarty-desktop-structured-panels.figcraft) (Sidebar + 2-column flat Settings, Diagnostics, Updates & Account)
- [`desktop/stuarty-desktop-auto-update.figcraft`](./desktop/stuarty-desktop-auto-update.figcraft) (0%..100% Auto-Updater)

| Folder | Dark (Ink) | Light (Paper) | Shows |
| --- | --- | --- | --- |
| `home` | [`home-dark-theme.png`](./desktop/home/home-dark-theme.png) | [`home-light-theme.png`](./desktop/home/home-light-theme.png) | Studio dashboard, 7-step production trail, approvals summary |
| `projects` | [`projects-dark-theme.png`](./desktop/projects/projects-dark-theme.png) | [`projects-light-theme.png`](./desktop/projects/projects-light-theme.png) | Project grid, kind filters, templates, bundle import/export |
| `project-detail-chat` | [`project-detail-chat-dark-theme.png`](./desktop/project-detail-chat/project-detail-chat-dark-theme.png) | [`project-detail-chat-light-theme.png`](./desktop/project-detail-chat/project-detail-chat-light-theme.png) | Project trail + docked Agent Chat with inline approval |
| `writing` | [`writing-dark-theme.png`](./desktop/writing/writing-dark-theme.png) | [`writing-light-theme.png`](./desktop/writing/writing-light-theme.png) | 3-pane Markdown studio, revisions, diff, teleprompter |
| `record-studio` | [`record-studio-dark-theme.png`](./desktop/record-studio/record-studio-dark-theme.png) | [`record-studio-light-theme.png`](./desktop/record-studio/record-studio-light-theme.png) | Native DXGI screen/window capture, VU meters, teleprompter |
| `video-editor` | [`video-editor-dark-theme.png`](./desktop/video-editor/video-editor-dark-theme.png) | [`video-editor-light-theme.png`](./desktop/video-editor/video-editor-light-theme.png) | Tool rail, media bin, GPU preview, inspector, multi-track timeline |
| `image-editor` | [`image-editor-dark-theme.png`](./desktop/image-editor/image-editor-dark-theme.png) | [`image-editor-light-theme.png`](./desktop/image-editor/image-editor-light-theme.png) | Layers tree, canvas with smart guides, Magic Resize, inspector |
| `sound-editor` | [`sound-editor-dark-theme.png`](./desktop/sound-editor/sound-editor-dark-theme.png) | [`sound-editor-light-theme.png`](./desktop/sound-editor/sound-editor-light-theme.png) | Multi-track waveforms, markers, FX rack, EQ, -14 LUFS loudness |
| `assets-library` | [`assets-library-dark-theme.png`](./desktop/assets-library/assets-library-dark-theme.png) | [`assets-library-light-theme.png`](./desktop/assets-library/assets-library-light-theme.png) | Local media dropzone, kind tabs, tags, reuse & allocations |
| `brand-kit` | [`brand-kit-dark-theme.png`](./desktop/brand-kit/brand-kit-dark-theme.png) | [`brand-kit-light-theme.png`](./desktop/brand-kit/brand-kit-light-theme.png) | WCAG AA color palette, OFL fonts, logos, caption presets |
| `agent-studio` | [`agent-studio-dark-theme.png`](./desktop/agent-studio/agent-studio-dark-theme.png) | [`agent-studio-light-theme.png`](./desktop/agent-studio/agent-studio-light-theme.png) | Skills, prompts, local hosted agents, lint & memory |
| `approvals` | [`approvals-dark-theme.png`](./desktop/approvals/approvals-dark-theme.png) | [`approvals-light-theme.png`](./desktop/approvals/approvals-light-theme.png) | Human approval queue, cost ceilings & auto-approval rules |
| `publishing-calendar` | [`publishing-calendar-dark-theme.png`](./desktop/publishing-calendar/publishing-calendar-dark-theme.png) | [`publishing-calendar-light-theme.png`](./desktop/publishing-calendar/publishing-calendar-light-theme.png) | Month/week/day/list calendar, day notes, slots & scheduler |
| `connections-webhooks` | [`connections-webhooks-dark-theme.png`](./desktop/connections-webhooks/connections-webhooks-dark-theme.png) | [`connections-webhooks-light-theme.png`](./desktop/connections-webhooks/connections-webhooks-light-theme.png) | Encrypted vault, AI providers, social connectors, outbound webhooks |
| `activity-history` | [`activity-history-dark-theme.png`](./desktop/activity-history/activity-history-dark-theme.png) | [`activity-history-light-theme.png`](./desktop/activity-history/activity-history-light-theme.png) | Chronological audit log (You vs Agents), diff & revert |
| `settings` | [`settings-dark-theme.png`](./desktop/settings/settings-dark-theme.png) | [`settings-light-theme.png`](./desktop/settings/settings-light-theme.png) | Appearance (Ink/Paper), API keys, local tools, workspace, trash |
| `settings-diagnostics` | [`settings-diagnostics-dark-theme.png`](./desktop/settings-diagnostics/settings-diagnostics-dark-theme.png) | [`settings-diagnostics-light-theme.png`](./desktop/settings-diagnostics/settings-diagnostics-light-theme.png) | Local sanitized diagnostics log, copy report, GitHub issue & `gh` CLI |
| `settings-updates` | [`settings-updates-dark-theme.png`](./desktop/settings-updates/settings-updates-dark-theme.png) | [`settings-updates-light-theme.png`](./desktop/settings-updates/settings-updates-light-theme.png) | DoClip-style `0%..100%` GitHub Releases auto-updater + sidebar CTA |
| `command-palette-export` | [`command-palette-export-dark-theme.png`](./desktop/command-palette-export/command-palette-export-dark-theme.png) | [`command-palette-export-light-theme.png`](./desktop/command-palette-export/command-palette-export-light-theme.png) | `Ctrl+K` Command Palette & Export preflight dialog |
| `account` | [`account-dark-theme.png`](./desktop/account/account-dark-theme.png) | [`account-light-theme.png`](./desktop/account/account-light-theme.png) | Username, password, TOTP 2FA QR enrollment, backup codes & idle lock |
| `create-account` | [`create-account-dark-theme.png`](./desktop/create-account/create-account-dark-theme.png) | [`create-account-light-theme.png`](./desktop/create-account/create-account-light-theme.png) | First-launch local account creation with theme toggle & password checklist |
| `backup-codes` | [`backup-codes-dark-theme.png`](./desktop/backup-codes/backup-codes-dark-theme.png) | [`backup-codes-light-theme.png`](./desktop/backup-codes/backup-codes-light-theme.png) | 5 one-time backup codes, copy/save & direct studio entry |
| `sign-in` | [`sign-in-dark-theme.png`](./desktop/sign-in/sign-in-dark-theme.png) | [`sign-in-light-theme.png`](./desktop/sign-in/sign-in-light-theme.png) | Local sign-in with theme toggle, Stay signed in switch & recovery link |
| `two-factor` | [`two-factor-dark-theme.png`](./desktop/two-factor/two-factor-dark-theme.png) | [`two-factor-light-theme.png`](./desktop/two-factor/two-factor-light-theme.png) | 6-digit TOTP verification step with theme toggle & back to sign-in |
| `recover` | [`recover-dark-theme.png`](./desktop/recover/recover-dark-theme.png) | [`recover-light-theme.png`](./desktop/recover/recover-light-theme.png) | Password reset with one-time backup code |
