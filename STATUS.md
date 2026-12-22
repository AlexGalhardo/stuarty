# Stuarty — Status do Desenvolvimento (Desktop GPUI Kit)

> **Última atualização:** 2026-12-21  
> **Branch de release ativa:** `release/v0.66.0-gpui` (PR `v0.66.0` contra `main` — foco 100% desktop nativo com [`gpui-kit`](https://gpui-kit.com/))  
> **Branch de preservação legada:** `legacy-web` (snapshot exato da `main` v0.65.0 antes da remoção da versão web browser)

## Estado Atual

**Fase 2 em andamento: a fundação do app desktop GPUI Kit está pronta; as telas ainda não foram implementadas** (sessão de 2026-12-21 encerrada pelo autor).

O app está em [`desktop/app/`](desktop/app/) (crate `stuarty-desktop`, `gpui-kit` 1.1.0), como cliente fino da API HTTP local:

- **Conexão:** encontra ou inicia o servidor (`stuarty open`), valida o handshake HMAC, abre a sessão por launch code.
- **Conta:** criar, entrar e recuperar. Só o login por senha cria a sessão de uma pessoa (ADR-0052), então aprovar, publicar e conversar com agentes dependem dele. Essas telas não existem em `design/`.
- **Chrome:** `TitleBar`, `Sidebar`, `StatusBar` (agente, skill e tool), temas Ink e Paper, fontes Inter e JetBrains Mono.
- **Agent Chat** (`Ctrl+J`): perfis, projeto, transcrição, pedidos de permissão. **Paleta de comandos** (`Ctrl+K`).
- **17 telas:** cada rota existe e abre, mas mostra "Not built yet".

Commits **locais, ainda sem push** (a PR #211 não mudou): `78f69eec7` (fundação), `69f4facdf` (CI do desktop), `a62be840c` (atalho de debug para capturas) e o commit deste status.

### Verificação (Windows, 2026-12-21)

- `cargo fmt --check`, `cargo clippy --locked --all-targets -- -D warnings`, `cargo test --locked` (12 testes) e `cargo deny check` passam em `desktop/app`.
- Conferido em capturas do app real: criar conta e entrar, chrome nos temas escuro e claro, chat detectando Claude Code, OpenCode e Gemini CLI.
- **Não verificado:** a paleta de comandos na tela, uma conversa real com um agente, o bloqueio por inatividade, build em Linux e macOS, e o CI (nada foi enviado).

### Trabalho parcial dos agentes (não revisado, sem commit, nunca compilado)

Três agentes sênior foram interrompidos no começo. Os arquivos ficaram nas worktrees em `C:\dev\stuarty-worktrees\`; como nenhum `mod` os declara, não entram em build nenhum.

| Worktree (branch) | Telas do agente | O que ficou em `desktop/app/src/screens/` |
| --- | --- | --- |
| `desktop-content` (`epic/desktop-content`) | Home, Projects, Project, Writing, Assets, Brand Kit | `projects/` (model, form, format, thumbs, dialog) |
| `desktop-editors` (`epic/desktop-editors`) | Video, Image, Sound, Record | nada |
| `desktop-platform` (`epic/desktop-platform`) | Skills, Memory, Approvals, Publishing, Connections, Webhooks, History, Settings | `approvals/common.rs`, `history/clock.rs` |

As pastas `target-content`, `target-editors` e `target-platform` ao lado das worktrees são só cache de build e podem ser apagadas.

---

## Como rodar

```powershell
go build -o desktop/app/target/debug/stuarty.exe ./web/cmd/app   # o servidor, ao lado do app
$env:STUARTY_HOME = "$env:TEMP\stuarty-dev"                       # build de dev nao usa ~/.stuarty
cargo run --manifest-path desktop/app/Cargo.toml                  # opcoes: -- --route projects --light
```

Só em builds de debug: `STUARTY_DESKTOP_LOGIN=usuario:senha` (workspace descartável) entra sozinho e `STUARTY_DESKTOP_OPEN=chat|palette` abre o dock ou a paleta. `STUARTY_BIN` aponta para outro binário do servidor.

**Problema na máquina do autor:** o toolchain `go1.27.4` em `%USERPROFILE%\go\pkg\mod\golang.org\` está incompleto (só tem `bin/`), e o build falha com `package flag is not in std`. Apagar essa pasta faz o Go baixá-la de novo. Também foi preciso definir `GOPROXY=https://proxy.golang.org,direct`.

---

## Decisões e pendências do autor

- **Aprovado em 2026-12-21:** dependências `serde`, `serde_json` e `sha2`; até 3 agentes em paralelo com worktrees nesta tarefa.
- **A confirmar:** `gpui-kit` traz crates com MPL-2.0, Unicode-3.0, CC0-1.0 e BSL-1.0. Foram liberados um a um em `desktop/app/deny.toml`; `THIRD_PARTY_NOTICES.md` ainda não os cobre.
- **A decidir:** o GPUI não toca áudio. O playback nos editores de vídeo e som exige uma dependência nova (por exemplo `cpal`) ou fica de fora.
- **A UI nova está só em inglês** (a web antiga tinha `pt-BR`).
- **CI da PR #211 já falhava antes deste trabalho:** testes Go e de segurança, lint Go e Markdown, `Notices` (procura o `web/package.json` removido), testes de GPU do `renderer` no Ubuntu, entre outros. O `Workflow pins` tem correção no commit local do CI.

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

### Implementação GPUI Kit
- [x] Carregar `.agents/workflows/rust-session-start.md` (`rust-best-practices` + `rust-review`)
- [x] Criar crate desktop Rust com `gpui-kit` (`TitleBar`, `Sidebar`, `StatusBar`, `Theme` Ink/Paper) em `desktop/app/`
- [x] Conectar a UI GPUI à API local do servidor Go (login, sessão, chamadas em segundo plano)
- [x] Agent Chat acoplado e Command Palette (`Ctrl+K`)
- [ ] Implementar as telas de `design/` (pedido no `TODO.md`):
  - [ ] Home, Projects & Production Trail
  - [ ] Writing Studio, Brand Kit & Media Library
  - [ ] Video Editor (preview + Timeline multi-track + Inspector + diálogo de Export)
  - [ ] Image Editor (Canvas + Layers + Smart Guides + Inspector)
  - [ ] Sound Editor (Waveforms + FX Rack + EQ 6 bandas + Loudness)
  - [ ] Screen & Studio Recorder + Teleprompter nativo
  - [ ] Agent Studio (Skills, Prompts, Memory), Approvals, Publishing Calendar, Connections/Webhooks, Activity History, Settings
- [x] Atualizar `AGENTS.md` (mapa e comandos do `desktop/app/`)
- [x] Abrir só a janela do app, sem terminal, em qualquer build
- [ ] Depois de todas as telas prontas: trocar as imagens do site (`site/public/landing/`) e do `README.md` por capturas reais da UI nova
- [ ] Revisar o diff Rust com `rust-review`, fazer push e conferir o CI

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
