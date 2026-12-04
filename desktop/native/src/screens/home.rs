use std::sync::mpsc::Sender;

use slint::{ModelRc, SharedString, VecModel};

use crate::{AppWindow, Request};

pub fn load(app: &AppWindow, sender: &Sender<Request>) {
    crate::set_request(app, sender, "home", vec![]);
}

pub fn apply_recent(app: &AppWindow, names: &[String]) {
    let rows: Vec<SharedString> = names.iter().map(SharedString::from).collect();
    app.set_recent(ModelRc::new(VecModel::from(rows)));
}

#[cfg(test)]
mod tests {
    use super::*;
    use crate::{Route, Screen};
    use slint::Model;

    #[test]
    fn home_renders_recent_projects_as_plain_text() {
        i_slint_backend_testing::init_no_event_loop();
        let app = AppWindow::new().unwrap();
        app.set_screen(Screen::Unlocked);
        app.set_route(Route::Home);
        apply_recent(
            &app,
            &["<script>Launch</script>".into(), "Tutorial pt-BR".into()],
        );
        let recent = app.get_recent();
        assert_eq!(recent.row_count(), 2);
        assert_eq!(
            recent.row_data(0).unwrap().as_str(),
            "<script>Launch</script>"
        );
        assert_eq!(recent.row_data(1).unwrap().as_str(), "Tutorial pt-BR");
    }
}
