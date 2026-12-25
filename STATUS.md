# Stuarty — Status do Desenvolvimento (Desktop GPUI Kit)

> **Última atualização:** 2026-12-25
> **Branch de release ativa:** `release/v0.67.0` (PR #215 aberta contra `main`; `v0.66.0` / PR #211 mesclada em 2026-12-23)
> **Branch de preservação legada:** `legacy-web` (snapshot exato da `main` v0.65.0 antes da remoção da versão web browser)

## Estado Atual

**v0.67.0 em andamento na PR #215 (`release/v0.67.0`):**

- **Autenticação & Segurança (padrão Booby + 2FA TOTP nativo):**
  - Telas de autenticação (`Create account`, `Backup codes`, `Sign in`, `Two-Factor`, `Recover`) redesenhadas no FigCraft e implementadas em layout flat/minimalista sem cards, sem subtítulos, títulos e botões centralizados, inputs planos no background, alternância de tema Ink/Paper, links diretos **Create Account ↔ Sign In**, switch **Stay signed in**, entrada direta no estúdio após salvar códigos de backup e **Restore from backup (.zip)** no primeiro acesso.
  - **TOTP 2FA (RFC 6238)** de ponta a ponta sem dependências externas: `core/account/totp.go`, migration `20261224100000_accounts_totp` (documentada em `SDD-005` §5.17), segredo criptografado no SQLite (`stuarty/totp/v1`), QR code nativo em GPUI (`desktop/app/src/ui/qr.rs`) e fluxo completo de ativação/login/desativação.
- **Design System & Layouts Estruturados (`design/system/` + `design/desktop/`):**
  - Pasta [`design/`](design/README.md) reorganizada no padrão `AlexGalhardo/booby/design/` (`design/system/` + `design/desktop/<tela>/<tela>-{dark,light}-theme.png` + arquivos `.figcraft`).
  - Tokens centralizados em [`desktop/app/src/ui/tokens.rs`](desktop/app/src/ui/tokens.rs) e escala padrão de fontes/inputs aumentada em ~20% (`font.size: 17`, `mono_font.size: 14.5`).
  - **Settings** refeito para sidebar interna + grid estruturado em 2–3 colunas planas com divisores sutis (sem cards soltos) e **Your Account** refeito com sidebar interna (`Profile & Password`, `Two-Factor (2FA)`, `Backup codes`, `Session & Lock`) + scroll vertical em coluna única.
  - **Ícone/Logo nativo na barra de tarefas do Windows:** [`desktop/app/build.rs`](desktop/app/build.rs) embute `.config/installers/assets/stuarty.ico` como recurso Win32 ID `1` + `VERSIONINFO` em `stuarty-desktop.exe` (zero dependências novas).
- **Backup & Restore Completo do Workspace (`.zip` com SHA-256):**
  - [`service/workspace/backup_zip.go`](service/workspace/backup_zip.go) reutiliza `workspace.Backup`/`Restore` + `store.SnapshotDatabase` para exportar/restaurar banco SQLite, vault, `store/`, `library/`, `fonts/` e `providers/` com verificação de integridade SHA-256, proteção contra path traversal e cópia de segurança em `replaced-<timestamp>/`.
  - Rotas exclusivas para usuário humano (`/auth/account/backup/export`, `/auth/account/backup/restore`), UI em **Settings → Workspace & system** + **Create Account**, e log automático de falhas em `logs/backup-errors.log` e `diagnostics.jsonl`.
- **Auto-Updater In-App (`0%..100%`, padrão DoClip) + Site Desktop-Only:**
  - [`desktop/app/src/updater.rs`](desktop/app/src/updater.rs) verifica `/repos/AlexGalhardo/stuarty/releases/latest` **somente quando a pessoa pede** em **Settings → Updates** (abrir o app não abre nenhuma conexão externa, ADR-0032), valida origem HTTPS oficial, tamanho e SHA-256, exibe barra laranja `0%..100%` na sidebar e em **Settings → Updates**, e realiza troca atômica `.old` (portátil) ou upgrade silencioso Inno Setup.
  - [`site/lib/releases.ts`](site/lib/releases.ts) e [`site/src/components/landing/HomeDownloads.astro`](site/src/components/landing/HomeDownloads.astro) atualizados para `v0.67.0` priorizando os instaladores desktop GPUI (removendo cards legados de Docker).
- **Diagnósticos & Relatórios para GitHub Issues (ADR-0032, zero telemetria silenciosa):**
  - [`desktop/app/src/diagnostics.rs`](desktop/app/src/diagnostics.rs) captura panics, erros 5xx/transporte e erros de backup/restore sanitizados com fingerprint SHA-256 em `diagnostics.jsonl`; **Settings → Diagnostics & Reports** permite copiar relatório, **salvar arquivo de log (`.md`)**, abrir issue pré-preenchida no GitHub ou enviar via `gh` CLI.
- **RPA QA Humano-Like (`rpa/`) + Correções de Bugs:**
  - Expandido para **30 cenários** (24 telas individuais + 6 mini-projetos completos: `mini-blog`, `mini-short` 75s vertical 9:16 com vídeo real do DoClip MCP, `mini-long-video` 5 min 16:9 com áudio MP3 do DoClip, `mini-image`, `mini-sound` `-14 LUFS`, `mini-record` com `stuarty-capture.exe` real).
  - Rastreamento de cobertura de controles UIA, geração de `report.md` + `issues.json` fingerprinted e subcomando `report-issues` / `--open-issues` com deduplicação via `gh` CLI.
  - Corrigidos achados anteriores do RPA: removida menção a web/Docker em `service/recording_ops.go`, PNG/mídia inválida mapeada para HTTP `422` em `service/error.go`, helper nativo `capture/` compilado e testado no Record, e guardas Win32 de janela `0×0` no driver RPA.
  - **Validação por fases (Fases 1–6):** 29/30 cenários passaram 100% individualmente (todas as 24 telas individuais + `mini-blog`, `mini-long-video`, `mini-image`, `mini-sound`, `mini-record`), e o ajuste final do modal de export em `mini-short` está pronto para a bateria completa combinada de 30 cenários.

**Planos de melhoria (`plans/`, sessão de 2026-12-25):**

- **FEITOS:** 001 (gates locais, notices e CI do desktop), 002 (instaladores GPUI no `release.yml`), 003 (updater e discovery), 005 (backup/restore e ACLs), 006 (concorrência e leaks no Go) e 012 (versão do desktop carimbada no corte do release). Cada plano concluído abre com um aviso **FEITO (DONE)** e os commits.
- **PENDENTES:** 004, 007 e 008 (livres para começar, módulos diferentes); depois 009, 010 e 011; e os novos 013 a 016, escritos com os problemas encontrados na execução. Índice e ordem em [`plans/README.md`](plans/README.md).
- Tudo está commitado localmente em `release/v0.67.0`, **sem push**. O plano 001 altera os próprios checks (`verify.sh`, `gate.sh`, workflows), então o `verify.sh` pede revisão humana (`CHECKS_CHANGED`).
- Ainda não exercitado: o `release.yml` novo de ponta a ponta (instalador Inno Setup e imagens macOS). Testar com uma tag de pré-release antes de uma tag estável.

### Próximos Passos

- **Decisão do autor (plano 013):** como o updater valida a assinatura Ed25519 (verificar com o binário `stuarty`, aprovar um crate Rust ou rebaixar a SDD-007 T-35).
- **Decisão do autor:** o corte do release desliga o workflow `release` (ADR-0048 item 5), então nenhum instalador é anexado e os botões de download do site ficam sem arquivo até ele voltar a rodar.
- Rodar a bateria combinada final de **30 cenários** do RPA QA (`stuarty-rpa.exe run --background`) e conferir a cobertura completa.
- Re-capturar screenshots da landing page do site (`site/public/landing/`) refletindo a nova UI v0.67.0 (auth flat, Settings/Account com sidebar e fonte +20%).
- Revisar textos remanescentes em `site/content/docs/` que ainda mencionam instalação web/Docker.
- Conferência manual em Linux e macOS (playback de vídeo com áudio nativo e pincel/borracha no Image Editor permanecem no backlog).

---

## Checklist de Entregas

### Setup, Governança & Skills Rust

- [x] Repositório sincronizado com `release/v0.67.0` (PR #215)
- [x] `TODO.md` e `vukem-feedback.md` mantidos fora do versionamento no `.gitignore`
- [x] Branch `legacy-web` preservando a `main` v0.65.0 antes da migração desktop-only
- [x] Skills **BeautifulRust** (`rust-best-practices` e `rust-review`) e `gpui-kit-desktop` ativas
- [x] Gates verificados: `cargo fmt`, `cargo clippy --all-targets -- -D warnings`, `cargo test` (124/124 em `desktop/app`, 2/2 em `rpa`), `cargo deny check`, `go test -short` nos pacotes alterados, `bun run test:scripts` (62/62) + `test:site` + `build` + `check:built` (0 problemas)

### Design Nativo Desktop (`design/` — padrão Booby)

- [x] `design/system/` (`README.md`, `stuarty-design-system.figcraft`, `colors/`, `scales/`, `components/`)
- [x] `design/desktop/` com 25 telas em pastas individuais (`<tela>/<tela>-dark-theme.png` e `<tela>-light-theme.png`) + fontes `.figcraft` editáveis
- [x] Telas flat minimalistas de autenticação (`stuarty-desktop-auth-flat.figcraft`)
- [x] Telas estruturadas com sidebar + 2–3 colunas planas para Settings, Diagnostics, Updates e Account (`stuarty-desktop-structured-panels.figcraft`)
- [x] Tela de Auto-Updater `0%..100%` (`stuarty-desktop-auto-update.figcraft`)

### Implementação GPUI Kit + Core Go (v0.67.0)

- [x] Todas as telas principais do estúdio (Home, Projects, Trail, Writing, Record + Teleprompter, Media Library, Brand Kit, Video/Image/Sound Editors, Agent Studio, Memory, Approvals, Publishing, Connections, Webhooks, History, Command Palette, Agent Chat)
- [x] Auth flat minimalista com troca de tema, links Create ↔ Sign-In, Stay signed in, entrada direta após backup codes e Restore from backup
- [x] TOTP 2FA completo (core Go + migration SQLite + API + QR canvas nativo em GPUI)
- [x] Account com sidebar interna + scroll vertical em coluna única
- [x] Settings com sidebar interna + 2–3 colunas planas, Diagnostics & Reports (+ Save log file), Updates `0%..100%` e Workspace Backup & Restore (`.zip` com SHA-256 + `logs/backup-errors.log`)
- [x] Escala padrão +20% de fontes e inputs (`font.size: 17`, `mono_font.size: 14.5`)
- [x] Ícone oficial do Stuarty embutido no `.exe` Windows (`desktop/app/build.rs`, recurso ID 1)
- [x] Site atualizado para downloads desktop-only GPUI (`v0.67.0`)
- [x] RPA QA humano-like expandido para 30 cenários (24 telas + 6 mini-projetos com DoClip MCP + issues automáticas deduplicadas)
