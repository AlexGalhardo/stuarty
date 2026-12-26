# Stuarty — Status do Desenvolvimento (Desktop GPUI Kit)

> **Última atualização:** 2026-12-26
> **Última release publicada:** `v0.67.0` (`main` @ `85f302c26`, PR #215 + PR #221 mescladas em 2026-12-25)
> **Branch de release ativa:** `release/v0.68.0` (PR #219 aberta contra `main`)
> **Branch de preservação legada:** `legacy-web` (snapshot exato da `main` v0.65.0 antes da remoção da versão web browser)

## Estado Atual

**`v0.68.0` em andamento na PR #219 (`release/v0.68.0`) — TODOS os planos técnicos `001`–`017`, `021`, `022` e `023` concluídos:**

- **CI de `main` e Pipeline de Release (`017`, `021`, `022`, `023`):**
  - Re-embutido `engine/renderhost/renderer.wasm` após bump do `harfrust 0.16.2` (SHA-256 bit-idêntico, 100% dos goldens de export verdes).
  - Corrigidos testes de `web/app/mcp` para `json.Number` (`go-sdk@1.9.1`), sincronizados escopos `account`/`rpa`/`status` em `.github/labels.txt` + `SDD-009` + `.githooks/commit-msg`, retry de staging em `scripts/install-ffmpeg.sh` no Windows, `BenchmarkCommit200Items` amostrado em `40x` e 6º shard de export no Linux.
  - Adicionado Cargo caching nos 3 jobs `desktop-*` de `.github/workflows/release.yml`, timeout macOS elevado para 90 min e condição estrita no `goreleaser` (`needs.*.result == 'success'`).
  - Corrigido `TestSecurity_T10_EgressScanner` no Windows (preferência por Git Bash + checagem de exit 127).
  - Corrigidos os 2 testes live-server GPUI (`assets/live.rs` `.png` e `publishing/tests.rs` seleção de projeto com post) e habilitados todos os **21/21 testes live-server GPUI** na CI via [`scripts/test-desktop-live.sh`](scripts/test-desktop-live.sh) em `.github/workflows/desktop.yml`.
- **Segurança, Autenticação, Ed25519 Updater & Diagnósticos (`004`, `013`, `016`):**
  - **TOTP 2FA**: `VerifyTOTPStep` anti-replay (RFC 6238 §5.2), `m.throttle()` e recheck de estado desbloqueado em `EnableTOTP`.
  - **Sessões (`remember_me`)**: `remember_me: false` emite cookie de sessão (`MaxAge: 0`) com teto server-side de 12 horas em `web/app/auth/session.go`.
  - **Diagnósticos**: redaction ampliada (`vvl_`, `vvk_`, `sk-`, `sk-ant-`, `AIza`, `r8_`, `gsk_`, `stuarty_session`, `Basic`, campos JSON, caminhos Windows case-insensitive) e escrita atômica `0600`.
  - **Auto-Updater Ed25519 offline**: implementado `stuarty update:verify` (`desktop/update/verify.go`, `web/cmd/app/update_verify.go`) integrado ao `desktop/app/src/updater.rs` (zero crates Rust novas, conforme `SDD-007` T-35 e `SDD-009` §10.5), além de `outbound.LocalServer` em `web/cmd/app/open.go`.
  - **Backup & Restore**: tetos de `BackupZip` alinhados ao restore, `store.CheckBackupDatabase` read-only antes do swap, `VerifyBackup` antes de abrir `db.sqlite` em `runRestore`, aviso não-destrutivo em `removeClearBackups` e `MaxDeflateRatio = 1032` compartilhado em `service/bundle_import.go`.
- **Estabilidade GPUI, Performance Go/Rust & Limpeza (`007`, `008`, `010`, `014`, `015`):**
  - **GPUI Desktop**: liberação explícita de texturas (`Thumbs::clear` / `FrameView::clear`), guardas de geração/task nos timers (player, teleprompter, reload), proteção contra race/poll sobreposto no `ChatDock`, I/O síncrono movido para `background_spawn`, cache de waveforms por identidade do clip e fila limitada (`MAX_IN_FLIGHT = 4`) de thumbnails.
  - **Performance**: eliminadas alocações de 19 KB/pacote em `capture/src/audio.rs` e flush storm em `capture/src/events.rs`; cache de targets/readback + batching de Normal passes + decode único JSON em `stuarty-renderer-gpu`; lookups diretos por hash em `heldFile`/`renameTargets` e queries em lote (`ItemsForProjects`/`PublicationsForProjects`) no `ProjectList`.
  - **Sweep & Flakes Windows**: `sweepRunDirs` limpa `transcribe-*`, `facetrack-*` e `videoanalysis-*`; eliminados flakes de `TempDir` e arquivos WAL/SHM no Windows (`Plan 014`).
  - **Arquitetura & Docs**: removidos remanescentes legados (`desktop/service/`, `assert-web-build.sh`, `image-smoke.sh`, `.dockerignore`), deduplicados `format.rs`/`ui/media.rs`/`home_dir`/`follow`, criada [`ADR-0055`](docs/adrs/0055-native-gpui-kit-desktop.md) (`ADR-0041` marcada superseded), atualizadas páginas de `site/content/docs/en/` e removida a seção de roadmap da landing page.
- **Testes & Direção de Produto (`009`, `011` → `018`–`020`):**
  - Expandida cobertura em Go (`web/app/http/account_test.go`, `web/app/auth/`), Rust (`desktop/app/` 165 unit + 3 smoke + 21 live-server; `aihelper` 18/18; `stuarty-renderer` 105/105; `rpa` com asserções reais e isolamento de credenciais em falha).
  - Criados os 3 blueprints de direção para as próximas releases em [`plans/018`](plans/018-design-native-audio-playback.md) (áudio nativo), [`plans/019`](plans/019-design-desktop-connectors-retouch-otio.md) (Drive/Figma/MCP, pincel/retouch, OTIO, face cuts, Gemini) e [`plans/020`](plans/020-design-macos-linux-capture.md) (captura macOS/Linux).

### Próximos Passos

- **PR #219 (`release/v0.68.0`)**: aguardar CI verde e realizar rebase-merge + corte da tag `v0.68.0`.
- **Decisões de novas crates para `v0.69.0+`**: aprovar crate de áudio nativo ([`plans/018`](plans/018-design-native-audio-playback.md)) e crates de captura macOS/Linux ([`plans/020`](plans/020-design-macos-linux-capture.md)); [`plans/019`](plans/019-design-desktop-connectors-retouch-otio.md) não requer nenhuma crate nova e está pronto para implementação direta.
- **Decisão do autor (Plan `016` Step 4)**: definir política futura de limpeza interativa de pastas `replaced-<time>/` e `.pending-restore-failed-<time>/` criadas antes da conta local (atualmente preservadas com aviso explícito, sem deleção silenciosa).
- Re-capturar screenshots da landing page (`site/public/landing/`) refletindo a UI v0.67.0/v0.68.0.

---

## Checklist de Entregas (`v0.67.0` + `v0.68.0`)

- [x] Release `v0.67.0` publicada no GitHub com tag anotada e `CHANGELOG.md` completo (`PR #221`)
- [x] Todos os planos técnicos de melhoria concluídos: `001`–`017`, `021`, `022`, `023` ([`plans/README.md`](plans/README.md))
- [x] Planos de direção futura documentados: `018` (áudio nativo), `019` (conectores/retouch/OTIO/face cuts/Gemini), `020` (captura macOS/Linux)
- [x] Desktop Rust (`desktop/app`): `fmt`, `clippy -- -D warnings`, `165` unit + `3` smoke + `21/21` live-server GPUI tests passando
- [x] Helpers Rust: `capture` (98/98), `aihelper` (18/18), `renderer` (105/105 + `renderer.wasm` bit-idêntico), `rpa` (clippy + tests)
- [x] Site (`site/`): `eslint`, `check:last-updated`, `check:mdx`, `test:scripts`, `build`, `check:built` (1104 arquivos, 0 problemas)
- [x] Markdown & Segurança: `markdownlint-cli2` (0 issues), `check-commits.sh` (`commits: ok`), `betterleaks` (0 leaks)
