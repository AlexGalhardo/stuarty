# Stuarty — Status do Desenvolvimento (Desktop GPUI Kit)

> **Última atualização:** 2026-12-23  
> **Branch de release ativa:** `release/v0.67.0` (a PR #211, `v0.66.0`, foi mesclada na `main` em 2026-12-23)  
> **Branch de preservação legada:** `legacy-web` (snapshot exato da `main` v0.65.0 antes da remoção da versão web browser)

## Estado Atual

**Fase 2: todas as telas integradas na PR #211, revisão `rust-review` e correções de CI aplicadas** (2026-12-22).

Prontas em `desktop/app/`: Home, Projects, Project trail, Writing, Screen & Studio Recorder (design 05 + Teleprompter), Media Library, Brand Kit, editores de vídeo, imagem e som, Agent Studio (com guarda de alterações não salvas em Skills/Prompts e Memory), Memory, Approvals, Publishing, Connections, Webhooks, History, Settings, Account (nome, senha, 5 backup codes, bloqueio), Agent Chat e paleta. Gate local no Windows: `cargo fmt`, `clippy -D warnings` e 116 testes passam (115 unitários + smoke de todas as telas).

### Falta

- Imagens do site e do `README.md` refeitas em 2026-12-22 a partir da janela do app (`site/scripts/capture-landing.ts` + `capture-window.ps1`, só Windows). O chat aparece sem agente conectado; cliques por posição de pixel, conferir ao mudar o layout.
- Conferência visual interativa das telas após integração; cliques, janelas nativas de arquivo, IA paga, publicação real, Linux e macOS não verificados manualmente.
- Editores: playback de vídeo a poucos quadros por segundo e sem som (o GPUI não tem áudio); o som abre no player do sistema. Sem pincel, borracha e AI retouch na imagem.
- O login OAuth de redes e de IA não tem página de retorno no servidor (404); o app pede para colar o endereço do navegador.

### Achado pelo RPA e não corrigido

- A mensagem de captura indisponível do Record ainda fala em web e Docker.
- Importar um PNG inválido responde `500` (`E_INGEST_FAILED`) em vez de erro 4xx.
- Sem o helper de `capture/`, a gravação de tela não é testada.

### A confirmar pelo autor

- Licenças novas trazidas pelo `gpui-kit` (`MPL-2.0`, `Unicode-3.0`, `CC0-1.0`, `BSL-1.0`, e `NCSA` de dev-dependency no lockfile), liberadas em `desktop/app/deny.toml` e alinhadas no job `Dependency review` do CI.
- Atualização de patch do Go em `go.mod` (`1.27.4` → `1.27.5`) para corrigir as 6 vulnerabilidades da stdlib reportadas pelo `govulncheck` no CI (`GO-2026-7037`–`GO-2026-7039` e afins).
- `Dependency review`: exceção de licença só para `golang.org/x/crypto` e `golang.org/x/net` (BSD-3 + licença de patente do Google, que o GitHub não casa com a allow-list).
- CI, falhas intermitentes que já vinham de antes desta PR: `export-1` (benchmark em 1,44x contra o mínimo de 1,5x em runner lento) e `export-3` (estouro dos 17 min). Passaram em um run anterior da branch; não foram corrigidas.
- Os textos do site (`site/content/docs/`) ainda descrevem a UI web e a instalação por Docker/servidor; precisam ser reescritos para o app desktop.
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
- [x] Sincronização automática do overview das PRs de release com o changelog da GitHub Release (`scripts/release-pr-body.sh`, `.github/workflows/release-pr-description.yml`, `release-train.sh` e rules)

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
- [x] Telas em `design/` aprovadas pelo autor (2026-12-23)

### Implementação GPUI Kit

- [x] Carregar `.agents/workflows/rust-session-start.md` (`rust-best-practices` + `rust-review`)
- [x] Criar crate desktop Rust com `gpui-kit` (`TitleBar`, `Sidebar`, `StatusBar`, `Theme` Ink/Paper) em `desktop/app/`
- [x] Conectar a UI GPUI à API local do servidor Go (login, sessão, chamadas em segundo plano)
- [x] Agent Chat acoplado e Command Palette (`Ctrl+K`)
- [x] Implementar as telas de `design/` (pedido no `TODO.md`):
  - [x] Home, Projects & Production Trail
  - [x] Writing Studio, Brand Kit & Media Library
  - [x] Video Editor (preview + Timeline multi-track + Inspector + diálogo de Export)
  - [x] Image Editor (Canvas + Layers + Smart Guides + Inspector)
  - [x] Sound Editor (Waveforms + FX Rack + EQ 6 bandas + Loudness)
  - [x] Screen & Studio Recorder + Teleprompter nativo (design 05)
  - [x] Agent Studio (Skills, Prompts, Memory com aviso de alterações não salvas), Approvals, Publishing Calendar, Connections/Webhooks, Activity History, Settings
  - [x] Account, Create Account, Backup Codes e Recover (designs 18–21)
- [x] Atualizar `AGENTS.md` (mapa e comandos do `desktop/app/`)
- [x] Abrir só a janela do app, sem terminal, em qualquer build
- [x] Depois de todas as telas prontas: trocar as imagens do site (`site/public/landing/`) e do `README.md` por capturas reais da UI nova
- [x] Push para a PR #211
- [ ] RPA de QA end-to-end em `rpa/` (Windows, rodado só pelo autor): 24 cenários escritos, cobrindo todas as telas. Em segundo plano, 23 passaram em uma suíte completa e o que falhou (Record) passou depois de corrigido. Com mouse real, a rodada parou no 18º: 15 passaram, Agent Studio, Memory e Agent Chat falharam, 6 não rodaram. A janela do robô, o mini-HUD e o `rpa/run.ps1` nunca foram executados
- [x] Nomes acessíveis em todos os elementos clicáveis do app (o robô e leitores de tela os encontram)
- [x] Corrigidos os bugs achados pelo RPA: barra do editor de som com botões duplicados (o debug fechava) e teleprompter do Record que nunca carregava o roteiro
- [x] Revisar com `rust-review` o diff das telas de conteúdo, editores, conta e gravação (zero `unsafe`/`unwrap`/`expect`/`panic!` em produção)
- [x] PR #211 mesclada na `main` (2026-12-23), com `export-1 (ubuntu)` intermitente e os jobs macOS sem runner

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
