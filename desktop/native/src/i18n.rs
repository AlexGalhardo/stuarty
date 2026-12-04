use std::{collections::HashMap, sync::LazyLock};

use crate::{AppWindow, Texts};

const EN: &str = include_str!(concat!(env!("OUT_DIR"), "/en.catalogue"));
const PT_BR: &str = include_str!(concat!(env!("OUT_DIR"), "/pt-BR.catalogue"));
static ENGLISH: LazyLock<HashMap<&str, &str>> = LazyLock::new(|| parse(EN));
static PORTUGUESE: LazyLock<HashMap<&str, &str>> = LazyLock::new(|| parse(PT_BR));

fn parse(catalogue: &'static str) -> HashMap<&'static str, &'static str> {
    let mut fields = catalogue.split_terminator('\0');
    let mut translated = HashMap::new();
    while let (Some(key), Some(value)) = (fields.next(), fields.next()) {
        translated.insert(key, value);
    }
    translated
}

pub fn tr(portuguese: bool, key: &str) -> &'static str {
    portuguese
        .then(|| PORTUGUESE.get(key))
        .flatten()
        .or_else(|| ENGLISH.get(key))
        .copied()
        .unwrap_or("")
}

pub fn tr_or<'a>(
    portuguese: bool,
    key: &str,
    fallback_en: &'a str,
    fallback_pt: &'a str,
) -> &'a str {
    let found = tr(portuguese, key);
    if !found.is_empty() {
        return found;
    }
    if portuguese { fallback_pt } else { fallback_en }
}

pub fn apply(app: &AppWindow) {
    let pt = app.get_portuguese();
    app.set_texts(Texts {
        home: tr(pt, "ui.nav.dashboard_home").into(),
        projects: tr(pt, "ui.nav.projects").into(),
        briefing: tr_or(
            pt,
            "ui.workflow.step.briefing.title",
            "Briefing",
            "Briefing",
        )
        .into(),
        video_editor: tr(pt, "ui.nav.section.edit-video").into(),
        image_editor: tr(pt, "ui.nav.section.edit-image").into(),
        sound_editor: tr(pt, "ui.nav.section.edit-sound").into(),
        record: tr(pt, "ui.nav.section.record").into(),
        chat: tr_or(pt, "ui.nav.chat", "Chat", "Chat").into(),
        agent: tr_or(pt, "ui.nav.group.agent", "Agent", "Agente").into(),
        approvals: tr(pt, "ui.nav.approvals").into(),
        publish: tr(pt, "ui.nav.section.publish").into(),
        connections: tr_or(pt, "ui.nav.group.connect", "Connections", "Conexões").into(),
        video_assets: tr(pt, "ui.nav.section.video-assets").into(),
        image_assets: tr(pt, "ui.nav.section.visual-assets").into(),
        sound_assets: tr(pt, "ui.nav.section.sound-assets").into(),
        brand_kit: tr(pt, "ui.nav.brand_kit").into(),
        writing: tr(pt, "ui.nav.section.write").into(),
        history: tr(pt, "ui.nav.history").into(),
        settings: tr(pt, "ui.nav.settings").into(),
        back: tr(pt, "ui.shell.back").into(),
        local_mode: tr(pt, "ui.shell.mode.local").into(),
        studio: tr(pt, "ui.shell.breadcrumb.studio").into(),
        language: tr(pt, "ui.nav.language").into(),
        light_theme: tr(pt, "ui.theme.light").into(),
        dark_theme: tr(pt, "ui.theme.dark").into(),
        about: tr(pt, "ui.nativeDesktop.about").into(),
        workspace: tr(pt, "ui.nativeDesktop.workspace").into(),
        workspace_hint: tr(pt, "ui.nativeDesktop.workspace_hint").into(),
        opening: tr(pt, "ui.nativeDesktop.opening").into(),
        choose_workspace: tr(pt, "ui.nativeDesktop.choose_workspace").into(),
        switch_workspace: tr(pt, "ui.account.signin.other_account").into(),
        open_workspace: tr(pt, "ui.nativeDesktop.open_workspace").into(),
        lock_workspace: tr(pt, "ui.nativeDesktop.lock_workspace").into(),
        try_again: tr(pt, "ui.nativeDesktop.try_again").into(),
        recent_projects: tr(pt, "ui.nativeDesktop.recent_projects").into(),
        no_projects: tr(pt, "ui.nativeDesktop.no_projects").into(),
        home_intro: tr(pt, "ui.nativeDesktop.home_intro").into(),
        cancel: tr(pt, "ui.nativeDesktop.cancel").into(),
        dismiss: tr(pt, "ui.nativeDesktop.dismiss").into(),
        recovery_saved: tr(pt, "ui.account.recovery.saved").into(),
        recovery_continue: tr(pt, "ui.account.recovery.continue").into(),
        create_title: tr(pt, "ui.account.create.title").into(),
        create_intro: tr(pt, "ui.account.create.intro").into(),
        create_submit: tr(pt, "ui.account.create.submit").into(),
        sign_in_title: tr(pt, "ui.account.signin.title").into(),
        sign_in_intro: tr(pt, "ui.account.signin.intro").into(),
        sign_in_submit: tr(pt, "ui.account.signin.submit").into(),
        forgot_password: tr(pt, "ui.account.signin.forgot").into(),
        recover_title: tr(pt, "ui.account.recover.title").into(),
        recover_intro: tr(pt, "ui.account.recover.intro").into(),
        recover_submit: tr(pt, "ui.account.recover.submit").into(),
        saved_title: tr(pt, "ui.account.recovery.title").into(),
        saved_intro: tr(pt, "ui.account.recovery.intro").into(),
        saved_warning: tr(pt, "ui.account.recovery.warning").into(),
        username: tr(pt, "ui.account.username").into(),
        username_example: tr(pt, "ui.help.g1.username_ph").into(),
        username_help: tr(pt, "ui.account.username_rule").into(),
        email: tr(pt, "ui.account.email").into(),
        email_example: tr(pt, "ui.help.g1.email_ph").into(),
        email_help: tr(pt, "ui.account.email_rule").into(),
        identity: tr(pt, "ui.account.identity").into(),
        identity_example: tr(pt, "ui.help.g1.identity_ph").into(),
        identity_help: tr(pt, "ui.help.g1.identity_help").into(),
        password: tr(pt, "ui.account.password").into(),
        password_example: tr(pt, "ui.nativeDesktop.password_example").into(),
        password_help: tr(pt, "ui.account.password_rule").into(),
        confirmation: tr(pt, "ui.account.confirmation").into(),
        confirmation_example: tr(pt, "ui.help.g1.confirm_password_ph").into(),
        recovery_key: tr(pt, "ui.account.recover.key").into(),
        recovery_example: tr(pt, "ui.help.g1.recovery_key_ph").into(),
        recovery_help: tr(pt, "ui.help.g1.recovery_key_help").into(),
        signed_in: tr(pt, "ui.account.settings.signed_in").into(),
        create_project: tr_or(pt, "ui.projects.create", "Create project", "Criar projeto").into(),
        search_placeholder: tr_or(pt, "ui.assets.filter.text", "Search", "Buscar").into(),
        save: tr_or(pt, "ui.common.save", "Save", "Salvar").into(),
        refresh: tr_or(pt, "ui.history.refresh", "Refresh", "Atualizar").into(),
        import_files: tr_or(pt, "ui.assets.import", "Import files", "Importar arquivos").into(),
        rename: tr_or(pt, "ui.assets.rename", "Rename", "Renomear").into(),
        reveal_in_folder: tr_or(pt, "ui.assets.reveal", "Show in folder", "Mostrar na pasta")
            .into(),
        unlink: tr_or(pt, "ui.assets.unlink", "Remove", "Remover").into(),
        trash: tr_or(pt, "ui.common.trash", "Trash", "Lixeira").into(),
        restore: tr_or(pt, "ui.common.restore", "Restore", "Restaurar").into(),
        open: tr_or(pt, "ui.common.open", "Open", "Abrir").into(),
        skip_step: tr_or(pt, "ui.workflow.skip", "Skip step", "Pular etapa").into(),
        restore_step: tr_or(pt, "ui.workflow.restore", "Restore step", "Restaurar etapa").into(),
        copy_to_library_title: tr_or(
            pt,
            "ui.assets.copy_modal.title",
            "Keep a copy in the library?",
            "Manter uma cópia na biblioteca?",
        )
        .into(),
        copy_to_library_body: tr_or(
            pt,
            "ui.assets.copy_modal.body",
            "Files copied to the library stay available across every project.",
            "Arquivos copiados para a biblioteca ficam disponíveis em todos os projetos.",
        )
        .into(),
        keep_in_library: tr_or(
            pt,
            "ui.assets.copy_modal.keep",
            "Copy to library",
            "Copiar para a biblioteca",
        )
        .into(),
        project_only: tr_or(
            pt,
            "ui.assets.copy_modal.project_only",
            "Project only",
            "Somente neste projeto",
        )
        .into(),
        allocations: tr_or(
            pt,
            "ui.assets.allocations",
            "Project allocations",
            "Uso em projetos",
        )
        .into(),
        no_assets: tr_or(
            pt,
            "ui.assets.empty",
            "No files in this library yet.",
            "Nenhum arquivo nesta biblioteca ainda.",
        )
        .into(),
        no_texts: tr_or(
            pt,
            "ui.writing.empty",
            "No texts yet.",
            "Nenhum texto ainda.",
        )
        .into(),
        no_history: tr_or(
            pt,
            "ui.history.empty.title",
            "No activity recorded yet",
            "Nenhuma atividade registrada ainda",
        )
        .into(),
        new_text: tr_or(pt, "ui.writing.new", "New text", "Novo texto").into(),
        revisions: tr_or(pt, "ui.writing.revisions", "Revisions", "Revisões").into(),
        revert: tr_or(pt, "ui.writing.revert", "Revert", "Reverter").into(),
        request_ai_draft: tr_or(
            pt,
            "ui.writing.ai_draft",
            "Request AI draft",
            "Pedir rascunho de IA",
        )
        .into(),
        untrusted_badge: tr_or(
            pt,
            "ui.common.untrusted",
            "Untrusted text",
            "Texto não confiável",
        )
        .into(),
    });
}

pub fn error(portuguese: bool, op: &str, code: &str, details: &[String]) -> String {
    if code == "E_VALIDATION" {
        let issues: Vec<_> = details
            .as_chunks::<2>()
            .0
            .iter()
            .filter_map(|pair| {
                let field = tr(portuguese, &format!("ui.account.{}", pair[0]));
                let reason = tr(portuguese, &format!("ui.account.reason.{}", pair[1]));
                (!field.is_empty() && !reason.is_empty()).then(|| format!("{field} · {reason}"))
            })
            .collect();
        if !issues.is_empty() {
            return issues.join("\n");
        }
    }
    let key = match (op, code) {
        ("login", "E_UNAUTHORIZED") => "ui.nativeDesktop.bad_login",
        ("recover", "E_UNAUTHORIZED") => "ui.nativeDesktop.bad_recovery",
        ("open", "E_INVALID_STATE") => "ui.nativeDesktop.default_blocked",
        ("open", "E_VALIDATION") => "ui.nativeDesktop.bad_path",
        (_, "E_NATIVE_BRIDGE") => "ui.nativeDesktop.bridge_error",
        _ => "",
    };
    if !key.is_empty() {
        return tr(portuguese, key).to_owned();
    }
    let message = tr(portuguese, &format!("ui.errors.message.{code}"));
    if message.is_empty() {
        tr(portuguese, "ui.nativeDesktop.generic_error").to_owned()
    } else {
        message.to_owned()
    }
}

#[cfg(test)]
mod tests {
    use super::*;

    #[test]
    fn i18n_uses_both_web_catalogues() {
        assert_eq!(tr(false, "ui.nav.dashboard_home"), "Home");
        assert_ne!(
            tr(false, "ui.account.signin.title"),
            tr(true, "ui.account.signin.title")
        );
        assert!(!tr(true, "ui.nativeDesktop.open_workspace").is_empty());
    }

    #[test]
    fn i18n_does_not_display_unknown_error_details() {
        let unknown = error(true, "login", "E_UNRECOGNIZED", &["secret".into()]);
        assert!(!unknown.is_empty());
        assert!(!unknown.contains("secret"));
    }
}
