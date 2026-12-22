# Stuarty — Status do Desenvolvimento (Desktop GPUI Kit)

> **Última atualização:** 2026-12-22  
> **Branch de release ativa:** `release/v0.66.0-gpui` (PR `v0.66.0` contra `main` — foco 100% desktop nativo com [`gpui-kit`](https://gpui-kit.com/))  
> **Branch de preservação legada:** `legacy-web` (snapshot exato da `main` v0.65.0 antes da remoção da versão web browser)

## Estado Atual

**Fase 2: telas integradas na PR #211, com pendências** (2026-12-22).

Prontas em `desktop/app/`: Home, Projects, Project trail, Writing, Media Library, Brand Kit, editores de vídeo, imagem e som, Agent Studio, Memory, Approvals, Publishing, Connections, Webhooks, History, Settings, Account (nome, senha, 5 backup codes, bloqueio), Agent Chat e paleta. Gate local no Windows: `cargo fmt`, `clippy -D warnings` e 109 testes passam.

### Falta

- **Screen Recorder (design 05): não foi feito**, a tela mostra "Not built yet".
- **Imagens do site e do `README.md`: não trocadas**, ainda mostram a UI web antiga. Para refazer: `site/scripts/capture-landing.ts` reaproveita os dados de demonstração e a codificação (`.webp`/`.avif`), mas fotografa com o Playwright de `web/`, que não existe mais. Falta trocar essa parte por capturas da janela do app em 1600×1000 (`--route`, `--light`, `STUARTY_DESKTOP_LOGIN` em build de debug) e atualizar `site/public/landing/CREDITS.txt`, `site/README.md` e os textos alternativos.
- Só as telas de plataforma passaram por revisão do `specialist`; conteúdo, editores e conta ainda não.
- Telas não conferidas visualmente depois da integração; cliques, janelas nativas de arquivo, IA paga, publicação real, Linux e macOS não verificados.
- Editores: playback de vídeo a poucos quadros por segundo e sem som (o GPUI não tem áudio); o som abre no player do sistema. Sem pincel, borracha e AI retouch na imagem.
- Skills e Memory descartam texto não salvo ao trocar de item; outros itens menores da revisão continuam abertos.
- O login OAuth de redes e de IA não tem página de retorno no servidor (404); o app pede para colar o endereço do navegador.
- CI da PR #211 vermelho (parcial em 2026-12-22, com jobs ainda rodando): `Conventional commits`, `Lint (Go)`, `Lint (Markdown)`, `Notices`, `Threat coverage`, `Release build (snapshot)`, `Rust & GPUI Kit Checks (ubuntu-24.04)`, `Upgrade (windows-latest)`, `Dependency review` e `build`. A PR já falhava antes deste trabalho (páginas web removidas). `Dependency review` passava antes e passou a falhar; a causa dele e do `build` não foi investigada.

### A confirmar pelo autor

- Licenças novas trazidas pelo `gpui-kit` (MPL-2.0, Unicode-3.0, CC0-1.0, BSL-1.0), liberadas uma a uma em `desktop/app/deny.toml`.
- `.betterleaksignore`: 4 falsos positivos (senhas fixas de teste).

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
  - [x] Home, Projects & Production Trail
  - [x] Writing Studio, Brand Kit & Media Library
  - [x] Video Editor (preview + Timeline multi-track + Inspector + diálogo de Export)
  - [x] Image Editor (Canvas + Layers + Smart Guides + Inspector)
  - [x] Sound Editor (Waveforms + FX Rack + EQ 6 bandas + Loudness)
  - [ ] Screen & Studio Recorder + Teleprompter nativo
  - [x] Agent Studio (Skills, Prompts, Memory), Approvals, Publishing Calendar, Connections/Webhooks, Activity History, Settings
  - [x] Account, Create Account, Backup Codes e Recover (designs 18–21)
- [x] Atualizar `AGENTS.md` (mapa e comandos do `desktop/app/`)
- [x] Abrir só a janela do app, sem terminal, em qualquer build
- [ ] Depois de todas as telas prontas: trocar as imagens do site (`site/public/landing/`) e do `README.md` por capturas reais da UI nova
- [x] Push para a PR #211
- [ ] Revisar com `rust-review` o diff das telas de conteúdo, editores e conta
- [ ] CI verde na PR #211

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
| 18 | Account | `design/dark/18-account-dark.png` | `design/light/18-account-light.png` |
| 19 | Create Account | `design/dark/19-create-account-dark.png` | `design/light/19-create-account-light.png` |
| 20 | Backup Codes | `design/dark/20-backup-codes-dark.png` | `design/light/20-backup-codes-light.png` |
| 21 | Recover | `design/dark/21-recover-dark.png` | `design/light/21-recover-light.png` |
