<div align="center">

<a href="https://github.com/AlexGalhardo/stuarty" target="_blank" rel="noopener noreferrer">
  <picture>
    <source media="(prefers-color-scheme: dark)" srcset="site/public/logo-wordmark-dark.png">
    <img src="site/public/logo-wordmark-light.png" alt="Stuarty" height="72">
  </picture>
</a>

<br/>

<br/>

<a href="https://github.com/AlexGalhardo/stuarty/actions/workflows/ci.yml"><img src="https://img.shields.io/github/actions/workflow/status/AlexGalhardo/stuarty/ci.yml?branch=main&label=tests" alt="Tests"></a>
<a href="https://github.com/AlexGalhardo/stuarty/actions/workflows/release.yml"><img src="https://img.shields.io/github/actions/workflow/status/AlexGalhardo/stuarty/release.yml?label=ci%2Fcd" alt="CI/CD"></a>
<a href="https://github.com/AlexGalhardo/stuarty/releases"><img src="https://img.shields.io/github/v/release/AlexGalhardo/stuarty?include_prereleases&label=version" alt="Version"></a>
<a href="go.mod"><img src="https://img.shields.io/badge/go-1.27.5-00ADD8?logo=go&logoColor=white" alt="Go 1.27.5"></a>
<a href="LICENSE.md"><img src="https://img.shields.io/github/license/AlexGalhardo/stuarty" alt="License"></a>
<a href="https://scorecard.dev/viewer/?uri=github.com/AlexGalhardo/stuarty"><img src="https://img.shields.io/ossf-scorecard/github.com/AlexGalhardo/stuarty?label=openssf%20scorecard" alt="OpenSSF Scorecard"></a>

### Create, edit, manage and publish your audiovisual and text content in one place

<br/>

</div>

<br/>

## Introduction

**Why use so many tools to create your content, when you can focus on one tool and connect to other tools and services when needed? This is why Stuarty exists.**

Stuarty is an open source (MIT), local-first **native desktop studio** for video, images, audio, and text, powered by **[GPUI Kit](https://gpui-kit.com/)** (Rust GPU-accelerated UI) over a Go command core and Rust media engine. Your AI agent works beside you, and nothing is published until you say yes. Files, tokens and credentials stay on your machine.

> **Desktop-only focus (v0.66.0+):** Stuarty is focused exclusively on the native desktop experience using **GPUI Kit**. The legacy web-browser UI and Wails shell are preserved on the [`legacy-web`](https://github.com/AlexGalhardo/stuarty/tree/legacy-web) branch. See [`design/`](design/README.md) for the Light & Dark desktop screen designs and [`STATUS.md`](STATUS.md) for current progress.

## How it works

Every project follows one path, from the idea to the post, and the home shows which step is done and which is next.

### 1. Open the home

The home shows the project to continue, the step it is on, what waits for you and all your projects, each with its kind.

<p align="center">
  <picture>
    <source media="(prefers-color-scheme: dark)" srcset="site/public/landing/dashboard-960.webp">
    <img src="site/public/landing/dashboard-light-960.webp" alt="The Stuarty home: the project to continue with its steps, what waits for you and your projects." width="860">
  </picture>
</p>

Read more: [dashboard and projects](https://stuarty.com/docs/guide/dashboard/).

### 2. Start a project

A project is one production. Name it and pick what it is: a text, a video, an image, or decide later. It keeps its brief, its media, its texts and its exports together.

<p align="center">
  <picture>
    <source media="(prefers-color-scheme: dark)" srcset="site/public/landing/projects-960.webp">
    <img src="site/public/landing/projects-light-960.webp" alt="The projects page: a text, a video, an image and a project not decided yet, each as a card." width="860">
  </picture>
</p>

Read more: [dashboard and projects](https://stuarty.com/docs/guide/dashboard/).

### 3. Answer the brief

Describe the project and set its goal and due date. The guided briefing asks who it is for, where it goes, how long and in which tone, and your answers become the brief your agent reads.

<p align="center">
  <picture>
    <source media="(prefers-color-scheme: dark)" srcset="site/public/landing/project-brief-960.webp">
    <img src="site/public/landing/project-brief-light-960.webp" alt="The briefing of a new project: its name, description and goal." width="860">
  </picture>
</p>

Read more: [quick start](https://stuarty.com/docs/quick-start/).

### 4. Write the script

Scripts, copy, captions and blog posts. Every save is a revision you can compare or restore, and a script shows how long it takes read aloud. A text is a complete project on its own: no footage needed.

<p align="center">
  <picture>
    <source media="(prefers-color-scheme: dark)" srcset="site/public/landing/writing-960.webp">
    <img src="site/public/landing/writing-light-960.webp" alt="The Writing section: a voice-over script in Markdown, with its revision and its estimated reading time." width="860">
  </picture>
</p>

Read more: [writing](https://stuarty.com/docs/guide/writing/), [blog posts](https://stuarty.com/docs/guide/blog-posts/).

### 5. Bring in your media

Import footage, music and voice-overs once and reuse them in any project. The library records where each file came from, its rights and where it is used, so you find it again in seconds.

<p align="center">
  <picture>
    <source media="(prefers-color-scheme: dark)" srcset="site/public/landing/video-assets-960.webp">
    <img src="site/public/landing/video-assets-light-960.webp" alt="The Media Library: the footage, pictures, music and voice-overs of the workspace, ready to reuse in any project." width="860">
  </picture>
</p>

Read more: [media library](https://stuarty.com/docs/guide/media-library/), [asset library](https://stuarty.com/docs/guide/asset-library/).

### 6. Cut and caption

A multi-track timeline with transitions, colour and keyframes. Transcribe, cut by editing the transcript, remove silences and filler words, style the captions, blur what must stay private and clean the voice. Export a checked MP4, vertical or not.

<p align="center">
  <picture>
    <source media="(prefers-color-scheme: dark)" srcset="site/public/landing/video-editor-960.webp">
    <img src="site/public/landing/video-editor-light-960.webp" alt="The Stuarty video editor on a demo project: a vertical clip with captions, the media bin, the clip inspector and a timeline of captions, video, voice and music." width="860">
  </picture>
</p>

Read more: [timeline](https://stuarty.com/docs/guide/timeline/), [text and captions](https://stuarty.com/docs/guide/text-and-captions/), [transcription](https://stuarty.com/docs/guide/transcription/), [silence removal](https://stuarty.com/docs/guide/silence-removal/), [exporting](https://stuarty.com/docs/guide/exporting/), and the tutorial [your first vertical short](https://stuarty.com/docs/guide/tutorial-vertical-short/).

### 7. Make the thumbnail

Layers, text, masks, looks and templates for thumbnails, covers and posters, with the same undo and history as the video editor. The brand kit keeps your colours, fonts and logos in every project.

<p align="center">
  <picture>
    <source media="(prefers-color-scheme: dark)" srcset="site/public/landing/image-editor-960.webp">
    <img src="site/public/landing/image-editor-light-960.webp" alt="The Stuarty image editor: a 1280 by 720 thumbnail, the layers panel, the inspector of the selected title layer and the history of the image." width="860">
  </picture>
</p>

Read more: [image editor](https://stuarty.com/docs/guide/image-editor/), [brand kit](https://stuarty.com/docs/guide/brand-kit/), [templates](https://stuarty.com/docs/guide/templates/).

### 8. Work with your agent

Claude Code, Codex, OpenCode or Gemini CLI, signed in with your own account, or your own API key, work in the chat beside the project. You see the skill it loaded and the tool it is using, and every change it makes is signed in the history and can be undone.

<p align="center">
  <picture>
    <source media="(prefers-color-scheme: dark)" srcset="site/public/landing/agent-chat-960.webp">
    <img src="site/public/landing/agent-chat-light-960.webp" alt="The agent chat docked beside a project: no agent connected yet, and how to add one found on this computer." width="860">
  </picture>
</p>

Read more: [agent chat](https://stuarty.com/docs/guide/agent-chat/), [AI providers](https://stuarty.com/docs/guide/ai-providers/), [undo and history](https://stuarty.com/docs/guide/undo-and-history/), and the tutorial [edit a video with an agent](https://stuarty.com/docs/guide/tutorial-agent-edit/).

### 9. Teach it how you work

Skills are procedures you review, prompts are texts with variables, and memory holds the facts your agents read. All of them stay as plain files you own.

<p align="center">
  <picture>
    <source media="(prefers-color-scheme: dark)" srcset="site/public/landing/skills-960.webp">
    <img src="site/public/landing/skills-light-960.webp" alt="Skills: reviewed procedures an agent follows, such as captions for shorts, with their full text and lint." width="860">
  </picture>
</p>

Read more: [memory, skills and prompts](https://stuarty.com/docs/guide/memory-skills-prompts/).

### 10. Approve

A publication or a paid generation waits in one queue until a person approves it. An agent can prepare it, but it cannot approve its own request or raise a cost ceiling; only you, or a rule you wrote, can.

<p align="center">
  <picture>
    <source media="(prefers-color-scheme: dark)" srcset="site/public/landing/approvals-960.webp">
    <img src="site/public/landing/approvals-light-960.webp" alt="Approvals: what waits for your yes, the rules that approve without asking and the cost ceilings." width="860">
  </picture>
</p>

Read more: [approvals](https://stuarty.com/docs/guide/approvals/), [agent safety](https://stuarty.com/docs/agents/safety/).

### 11. Publish

Plan each post on a calendar for YouTube, Instagram, Facebook, X, TikTok or your own blog, through your own developer apps. It goes out only after you approve it.

<p align="center">
  <picture>
    <source media="(prefers-color-scheme: dark)" srcset="site/public/landing/publish-calendar-960.webp">
    <img src="site/public/landing/publish-calendar-light-960.webp" alt="The Publish section: the month view of the publishing calendar, where every post waits for your approval." width="860">
  </picture>
</p>

Read more: [publishing calendar](https://stuarty.com/docs/guide/publishing-calendar/).

### 12. Connect only what you choose

With nothing connected, Stuarty opens no outbound connection and sends no telemetry. Each AI provider or account you add uses your own key, kept in a local encrypted vault.

<p align="center">
  <picture>
    <source media="(prefers-color-scheme: dark)" srcset="site/public/landing/connections-960.webp">
    <img src="site/public/landing/connections-light-960.webp" alt="Connections: the AI providers and social accounts Stuarty may reach, each connected with your own key." width="860">
  </picture>
</p>

Read more: [what leaves your machine](https://stuarty.com/docs/what-leaves-your-machine/), [security](https://stuarty.com/docs/self-hosting/security/), [privacy](https://stuarty.com/docs/self-hosting/privacy/).

### Everything an agent can do too

Everything you do in the UI, an agent can do through the [CLI](https://stuarty.com/docs/agents/cli/), the [HTTP API](https://stuarty.com/docs/api/overview/) or the [MCP server](https://stuarty.com/docs/mcp/overview/). They are thin adapters over one command core, and a parity test keeps them equal. See the [agents overview](https://stuarty.com/docs/agents/overview/).

## Install

Stuarty is in alpha: expect rough edges. The native desktop app has no installer yet. To run it from source you need Go (see `go.mod`), the Rust toolchain pinned in `rust-toolchain.toml` and an LGPL FFmpeg on your `PATH`. In a POSIX shell (Git Bash on Windows):

```sh
go build -o "stuarty$(go env GOEXE)" ./web/cmd/app
export STUARTY_BIN="$PWD/stuarty$(go env GOEXE)"
export STUARTY_HOME="$HOME/.stuarty-dev"
cargo run --manifest-path desktop/app/Cargo.toml
```

The app starts the server by itself and asks you to create a local account. Follow progress in [`STATUS.md`](STATUS.md).

## Stability

Versions follow SemVer. Stuarty is in `0.x`: a minor release may break. A project or a workspace saved by a released version opens in every later one. See the [changelog](CHANGELOG.md).

## Contributing

To build from source you need Go (see `go.mod`) and the stable Rust toolchain pinned in `rust-toolchain.toml`. The task runner is [Task](https://taskfile.dev): `task lint` and `task test`. Read the [contribution guide](.github/CONTRIBUTING.md), [`AGENTS.md`](AGENTS.md), and [`.agents/rules/rust.md`](.agents/rules/rust.md) (which enforces the installed `BeautifulRust` skills: `rust-best-practices` and `rust-review`). The planning documents live in [docs/](docs/README.md).

## Code of conduct

To keep the community welcoming to everyone, please review and follow the [Code of Conduct](.github/CODE_OF_CONDUCT.md).

## Security vulnerabilities

If you discover a security vulnerability, please follow the [security policy](.github/SECURITY.md) instead of opening a public issue.

## License

Stuarty is open-source software licensed under the [MIT license](LICENSE.md).
