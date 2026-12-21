# Stuarty — Status do Desenvolvimento (Desktop GPUI Kit)

> **Última atualização:** 2026-12-21  
> **Branch de release ativa:** `release/v0.66.0-gpui` (PR `v0.66.0` contra `main` — foco 100% desktop nativo com [`gpui-kit`](https://gpui-kit.com/))  
> **Branch de preservação legada:** `legacy-web` (snapshot exato da `main` v0.65.0 antes da remoção da versão web browser)

## Estado Atual

**Fase 1 Concluída — Fundação Desktop-Only, Design GPUI Kit & Skills BeautifulRust (PR `v0.66.0` aberta para continuidade)**

A base da nova direção **desktop-only** em **GPUI Kit** foi preparada e enviada ao GitHub na PR da release `0.66.0`:
- Todas as 18 telas (Dark Ink & Light Paper) desenhadas via **FigCraft MCP** em [`design/`](design/README.md) (`.figcraft` editáveis + 36 PNGs revisados visualmente).
- Skills oficiais do [**BeautifulRust**](https://github.com/morganlinton/BeautifulRust) (`rust-best-practices` + referências e `rust-review`) instaladas em `.agents/skills/` e vinculadas obrigatoriamente ao início de cada sessão em [`GEMINI.md`](GEMINI.md), [`CLAUDE.md`](CLAUDE.md), [`AGENTS.md`](AGENTS.md), [`.agents/rules/rust.md`](.agents/rules/rust.md) e [`.agents/workflows/rust-session-start.md`](.agents/workflows/rust-session-start.md).
- Código e referências da versão web browser (React/Vite/Inertia SPA, E2E Playwright, Wails WebView shell, WebView detect e deploy Docker/VPS) removidos desta linha desktop-only — preservados integralmente na branch `legacy-web`.

---

## Checklist de Entregas

### Setup, Governança & Skills Rust
- [x] Repositório clonado diretamente na raiz (`origin/main` @ `1a86d5f17`, v0.65.0)
- [x] `TODO.md` mantido fora do versionamento no `.gitignore` (`/TODO.md`)
- [x] Branch `legacy-web` criada a partir do estado original da `main` (`1a86d5f17`) e enviada ao GitHub
- [x] `STATUS.md` criado e versionado na raiz do repositório
- [x] Skills **BeautifulRust** (`rust-best-practices` e `rust-review`) instaladas em `.agents/skills/`
- [x] Carregamento obrigatório das skills no início de cada sessão configurado em `GEMINI.md`, `CLAUDE.md`, `AGENTS.md`, `.agents/rules/rust.md` e `.agents/workflows/rust-session-start.md`

### Limpeza Desktop-Only (Remoção da Versão Web Browser)
- [x] Removidos frontend React/TypeScript/Vite/Inertia (`web/resources/js`, `css`, `views`, `vite`, `public`, `web/e2e`, `web/scripts`, `web/package.json`, `web/bun.lock`, configs TS/Biome/Vite/Vitest)
- [x] Removidas rotas HTML/Inertia de navegador (`web/routes/*pages*`, `dashboard.go`, testes de página) mantendo intactos o core Go (`core/`, `engine/`, `service/`), CLI, MCP, API JSON local e catálogos `skills/`, `templates/`, `lang/`
- [x] Removidos shell Wails v3 WebView (`desktop/shell/`), detector de WebView (`desktop/detect/`, `desktop/results/`), deploy Docker/VPS (`deploy/`, `.config/docker/`) e jobs CI de browser/Playwright/Docker
- [x] `go vet ./...`, `go build ./...` e testes Go validados após a limpeza

### Design Nativo Desktop (GPUI Kit · FigCraft MCP)
- [x] `design/stuarty-gpui-desktop.figcraft` (arquivo mestre com Design System + Dark + Light)
- [x] `design/stuarty-gpui-dark.figcraft` e `design/stuarty-gpui-light.figcraft`
- [x] 18 telas renderizadas em `1440×900` em [`design/dark/`](design/dark/) e [`design/light/`](design/light/) (36 PNGs no total)
- [x] Revisão visual completa de todas as telas (zero sobreposição, contraste WCAG 2.2 AA, tipografia Inter + Liberation Mono)
- [ ] **Feedback e aprovação do autor** sobre as telas em `design/` antes da implementação das views GPUI

### Próxima Sessão — Implementação GPUI Kit (após aprovação do design)
- [ ] Carregar `.agents/workflows/rust-session-start.md` (`rust-best-practices` + `rust-review`)
- [ ] Criar crate desktop Rust com `gpui-kit` (`TitleBar`, `Sidebar`, `StatusBar`, `Theme` Ink/Paper, `DockArea`)
- [ ] Conectar a UI GPUI ao `service.Service` / bridge local Go (mantendo paridade UI = CLI = MCP)
- [ ] Implementar as telas aprovadas em `design/`:
  - [ ] Home, Projects & Production Trail + Docked Agent Chat
  - [ ] Writing Studio, Brand Kit & Media Library
  - [ ] Video Editor (GPU preview + Timeline multi-track + Inspector)
  - [ ] Image Editor (Canvas + Layers + Smart Guides + Inspector)
  - [ ] Sound Editor (Waveforms + FX Rack + EQ 6 bandas + Loudness)
  - [ ] Screen & Studio Recorder + Teleprompter nativo
  - [ ] Agent Studio (Skills, Prompts, Memory), Approvals, Publishing Calendar, Connections/Webhooks, Activity History, Settings & Command Palette (`Ctrl+K`)

---

## Inventário das Telas Criadas (`design/`)

| ID | Tela | Dark PNG | Light PNG |
| --- | --- | --- | --- |
| 00 | Design System & GPUI Kit Components | `design/dark/00-design-system-dark.png` | `design/light/00-design-system-light.png` |
| 01 | Home (Studio Dashboard) | `design/dark/01-home-dark.png` | `design/light/01-home-light.png` |
| 02 | Projects & Templates | `design/dark/02-projects-dark.png` | `design/light/02-projects-light.png` |
| 03 | Project Production Trail + Agent Chat Dock | `design/dark/03-project-detail-chat-dark.png` | `design/light/03-project-detail-chat-light.png` |
| 04 | Writing Studio | `design/dark/04-writing-dark.png` | `design/light/04-writing-light.png` |
| 05 | Screen & Studio Recorder | `design/dark/05-record-studio-dark.png` | `design/light/05-record-studio-light.png` |
| 06 | Video Editor | `design/dark/06-video-editor-dark.png` | `design/light/06-video-editor-light.png` |
| 07 | Image Editor | `design/dark/07-image-editor-dark.png` | `design/light/07-image-editor-light.png` |
| 08 | Sound Editor | `design/dark/08-sound-editor-dark.png` | `design/light/08-sound-editor-light.png` |
| 09 | Media & Asset Library | `design/dark/09-assets-library-dark.png` | `design/light/09-assets-library-light.png` |
| 10 | Brand Kit | `design/dark/10-brand-kit-dark.png` | `design/light/10-brand-kit-light.png` |
| 11 | Agent Studio (Skills, Prompts & Memory) | `design/dark/11-agent-studio-dark.png` | `design/light/11-agent-studio-light.png` |
| 12 | Approvals & Cost Ceilings | `design/dark/12-approvals-dark.png` | `design/light/12-approvals-light.png` |
| 13 | Publishing Calendar | `design/dark/13-publishing-calendar-dark.png` | `design/light/13-publishing-calendar-light.png` |
| 14 | Connections & Webhooks | `design/dark/14-connections-webhooks-dark.png` | `design/light/14-connections-webhooks-light.png` |
| 15 | Activity History & Undo Audit | `design/dark/15-activity-history-dark.png` | `design/light/15-activity-history-light.png` |
| 16 | Desktop Settings | `design/dark/16-settings-dark.png` | `design/light/16-settings-light.png` |
| 17 | Command Palette (`Ctrl+K`) & Export Dialog | `design/dark/17-command-palette-export-dark.png` | `design/light/17-command-palette-export-light.png` |
