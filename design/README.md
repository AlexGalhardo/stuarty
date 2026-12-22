# Stuarty Desktop — GPUI Kit Design Suite (`design/`)

Protótipos completos das telas da nova interface nativa desktop do **Stuarty** construída para **[GPUI Kit](https://gpui-kit.com/)** (`gpui-kit` + `gpui-component`), gerados via **FigCraft MCP** nas versões **Dark (Ink)** e **Light (Paper)** para revisão visual antes de iniciar as alterações no código.

## Arquivos `.figcraft` editáveis

| Arquivo | Conteúdo |
| --- | --- |
| [`stuarty-gpui-desktop.figcraft`](stuarty-gpui-desktop.figcraft) | Arquivo mestre com 3 páginas organizadas: `00 Design System`, `01 Dark Theme (Ink)` e `02 Light Theme (Paper)` |
| [`stuarty-gpui-dark.figcraft`](stuarty-gpui-dark.figcraft) | Versão standalone com todas as 18 telas no tema **Dark (Ink)** |
| [`stuarty-gpui-light.figcraft`](stuarty-gpui-light.figcraft) | Versão standalone com todas as 18 telas no tema **Light (Paper)** |

## Galeria de telas (1440×900 · Light & Dark)

| # | Tela | Dark (Ink) | Light (Paper) | Componentes GPUI Kit principais |
| --- | --- | --- | --- | --- |
| 00 | **Design System & Componentes** | [`00-design-system-dark.png`](dark/00-design-system-dark.png) | [`00-design-system-light.png`](light/00-design-system-light.png) | Tokens de cor, tipografia, `Button`, `Badge`, `Input`, `Slider`, `Switch`, `Kbd` |
| 01 | **Home (Studio Dashboard)** | [`01-home-dark.png`](dark/01-home-dark.png) | [`01-home-light.png`](light/01-home-light.png) | `TitleBar`, `Sidebar`, `StatusBar`, Trilha de 7 etapas, Cards, Fila de aprovações |
| 02 | **Projects & Templates** | [`02-projects-dark.png`](dark/02-projects-dark.png) | [`02-projects-light.png`](light/02-projects-light.png) | `TabBar` segmentado, Grid de cards de projeto, Busca, Templates locais |
| 03 | **Project Trail + Agent Chat** | [`03-project-detail-chat-dark.png`](dark/03-project-detail-chat-dark.png) | [`03-project-detail-chat-light.png`](light/03-project-detail-chat-light.png) | Trilha detalhada + `DockArea` lateral do **Agent Chat** com aprovação inline |
| 04 | **Writing Studio** | [`04-writing-dark.png`](dark/04-writing-dark.png) | [`04-writing-light.png`](light/04-writing-light.png) | Split 3 painéis (`Resizable`): Lista de textos, Editor Markdown, Revisões & Tempo de leitura |
| 05 | **Screen & Studio Recorder** | [`05-record-studio-dark.png`](dark/05-record-studio-dark.png) | [`05-record-studio-light.png`](light/05-record-studio-light.png) | Fontes DXGI/Window/PiP, VU meters, Preview com backdrop, Teleprompter acoplado |
| 06 | **Video Editor** | [`06-video-editor-dark.png`](dark/06-video-editor-dark.png) | [`06-video-editor-light.png`](light/06-video-editor-light.png) | Tool Rail + Media Bin + Preview GPU 9:16 + Inspector com abas + Timeline multi-track |
| 07 | **Image Editor** | [`07-image-editor-dark.png`](dark/07-image-editor-dark.png) | [`07-image-editor-light.png`](light/07-image-editor-light.png) | Tool Rail + `Tree` de Layers + Canvas 1280×720 com Smart Guides + Inspector & History |
| 08 | **Sound Editor** | [`08-sound-editor-dark.png`](dark/08-sound-editor-dark.png) | [`08-sound-editor-light.png`](light/08-sound-editor-light.png) | Transport bar, Multi-track Waveforms, Espectro/LUFS, FX Rack com EQ paramétrico 6 bandas |
| 09 | **Media & Asset Library** | [`09-assets-library-dark.png`](dark/09-assets-library-dark.png) | [`09-assets-library-light.png`](light/09-assets-library-light.png) | Dropzone local, Grid filtrável + Drawer lateral de metadados e alocações |
| 10 | **Brand Kit** | [`10-brand-kit-dark.png`](dark/10-brand-kit-dark.png) | [`10-brand-kit-light.png`](light/10-brand-kit-light.png) | Paleta com contraste WCAG AA, Tipografia OFL, Logos Light/Dark, Preset de legendas |
| 11 | **Agent Studio (Skills, Prompts, Memory)** | [`11-agent-studio-dark.png`](dark/11-agent-studio-dark.png) | [`11-agent-studio-light.png`](light/11-agent-studio-light.png) | Split 3 painéis: Lista de arquivos locais, Editor Markdown/YAML, Lint & Memória |
| 12 | **Approvals & Cost Ceilings** | [`12-approvals-dark.png`](dark/12-approvals-dark.png) | [`12-approvals-light.png`](light/12-approvals-light.png) | Fila de aprovação humana com preview, Tetos de custo diário/mensal e Regras |
| 13 | **Publishing Calendar** | [`13-publishing-calendar-dark.png`](dark/13-publishing-calendar-dark.png) | [`13-publishing-calendar-light.png`](light/13-publishing-calendar-light.png) | Grade mensal com filtros por rede, Detalhe do dia selecionado e Pipeline de publicação |
| 14 | **Connections & Webhooks** | [`14-connections-webhooks-dark.png`](dark/14-connections-webhooks-dark.png) | [`14-connections-webhooks-light.png`](light/14-connections-webhooks-light.png) | Banner do Vault local criptografado, Cards de provedores IA (OAuth/Key/Ollama), Redes & Webhooks |
| 15 | **Activity History & Audit** | [`15-activity-history-dark.png`](dark/15-activity-history-dark.png) | [`15-activity-history-light.png`](light/15-activity-history-light.png) | Log cronológico assinado (Você vs Agentes) + Painel lateral de Diff e Revert seguro |
| 16 | **Desktop Settings** | [`16-settings-dark.png`](dark/16-settings-dark.png) | [`16-settings-light.png`](light/16-settings-light.png) | Categorias nativas, Seletor de tema Ink/Paper/System, Backend GPUI DX12, FFmpeg/Whisper |
| 17 | **Command Palette (`Ctrl+K`) & Export Dialog** | [`17-command-palette-export-dark.png`](dark/17-command-palette-export-dark.png) | [`17-command-palette-export-light.png`](light/17-command-palette-export-light.png) | Modais nativos GPUI (`CommandPalette` com atalhos + `Dialog` de Export com preflight checks) |
| 18 | **Account** (usuário na sidebar) | [`18-account-dark.png`](dark/18-account-dark.png) | [`18-account-light.png`](light/18-account-light.png) | Trocar usuário e senha, backup codes, sessão; entrada da conta no rodapé da `Sidebar` |
| 19 | **Create Account** | [`19-create-account-dark.png`](dark/19-create-account-dark.png) | [`19-create-account-light.png`](light/19-create-account-light.png) | Usuário só com letras minúsculas, checklist da senha |
| 20 | **Backup Codes** | [`20-backup-codes-dark.png`](dark/20-backup-codes-dark.png) | [`20-backup-codes-light.png`](light/20-backup-codes-light.png) | 5 códigos mostrados uma única vez, copiar e salvar |
| 21 | **Recover With Backup Code** | [`21-recover-dark.png`](dark/21-recover-dark.png) | [`21-recover-light.png`](light/21-recover-light.png) | Nova senha com um backup code, na tela de login |

## Princípios de Design Aplicados

- **Chrome nativo GPUI Kit**: `TitleBar` (38px com busca `Ctrl+K`, notificações, toggle do Chat e controles nativos de janela), `Sidebar` retrátil (226px), `DockArea` nos editores e `StatusBar` (28px).
- **Identidade preservada**: Paleta **Ink (Dark)** e **Paper (Light)** do Stuarty com **Indigo** (ação principal), **Teal** (ações e atribuição de agentes) e **Amber** (itens aguardando aprovação humana), mantendo contraste WCAG 2.2 AA em ambos os temas.
- **100% Desktop Local-First**: Sem fluxos de login web/cloud na barra lateral; foco em performance nativa GPU, cofre local criptografado, FFmpeg/Whisper locais e paridade UI = CLI = MCP.
