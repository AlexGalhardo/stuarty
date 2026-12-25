# Stuarty QA robot (`rpa/`)

A Windows program that uses the Stuarty desktop app like a person doing QA: it finds buttons and fields by what they
say, clicks them with the real mouse, types with the real keyboard and checks that the app answered. It is run by hand;
CI never builds or runs it.

## Run

```powershell
.\rpa\run.ps1                          # the window: pick the screens and press EXECUTAR
.\rpa\run.ps1 run                      # every scenario + mini-projects from the terminal
.\rpa\run.ps1 run --only video,sound   # some of them (ids from `list`)
.\rpa\run.ps1 run --only mini-blog,mini-short,mini-long-video,mini-image,mini-sound,mini-record
.\rpa\run.ps1 run --background         # the mouse does not move; you can keep working
.\rpa\run.ps1 run --background --open-issues  # file deduplicated GitHub issues for failures via `gh`
.\rpa\run.ps1 report-issues rpa\logs\<run>    # file GitHub issues from an existing run's issues.json
.\rpa\run.ps1 list
```

`run.ps1` builds the server, a debug build of the app and the robot. You need Go, the Rust toolchain of the repository
and an LGPL FFmpeg on `PATH`.

**Stop at any time** with `PARAR`, `Ctrl+Shift+F`, or the mouse in the top-left corner of the screen.

While the real mouse is in use, leave the computer alone and the screen unlocked. The robot refuses to click or type
when another window is in front of the app or covers the point it is about to click.

## What it does to your machine

- Every run makes its own workspace, vault key and account under `%TEMP%\stuarty-rpa\`. `~/.stuarty` is never read
  or written.
- Nothing is published and no AI provider is called. The only destination of a publication is a folder of the run.
- It overwrites the clipboard (it copies the backup codes) and opens Windows file dialogs.
- Reports stay in `rpa/logs/<run>/`: `report.html`, `report.md`, `report.json` (with UIA control coverage), `issues.json` (sanitized, fingerprinted GitHub issue drafts), `server.log`, `app.log`, `diagnostics.jsonl`, and a picture of the window for each failure.
- Real video/audio fixtures downloaded via DoClip MCP (`C:\dev\doclip\exports\stuarty_qa\`, or `STUARTY_RPA_DOCLIP_DIR`) are picked up automatically for the mini-project workflows, with an FFmpeg fallback when DoClip is absent.
- `run.ps1` also builds `capture/` (`stuarty-capture.exe`) beside `stuarty.exe` so native Windows screen capture is available during QA.

## Scenarios

- **24 screen scenarios** in `src/scenarios/`: sign up (with theme toggle + backup codes + direct studio entry), sign in, recovery, account (with full TOTP 2FA QR/secret/verify/disable), home, projects, project trail, writing, record, video, image and sound editors, history, media library, brand kit, skills and prompts, memory, agent chat, publishing, approvals, connections, webhooks, settings (including Diagnostics & Reports), and the command palette.
- **6 end-to-end human-like mini-projects** in `src/scenarios/workflows.rs`: `mini-blog`, `mini-short` (75s 9:16 vertical Short), `mini-long-video` (5-minute 16:9 video edit), `mini-image`, `mini-sound`, and `mini-record`.

Not covered: recording the screen (needs the capture helper of `capture/`), paid AI calls, OAuth sign-ins and
publishing to real networks.

## When a screen changes

Print what the robot sees and repair the step:

```powershell
.\rpa\run.ps1 inspect route:projects "click:New project"
```

A control with no name cannot be found. In the app, give a clickable `div` a name with `.named(...)`
(`desktop/app/src/ui/mod.rs`) and an icon-only button a `.tooltip(...)`.

Debug builds of the app stop with `Duplicate a11y node id` when two elements share an id: that is a bug in the screen.
