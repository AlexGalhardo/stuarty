//! One scenario or more for every screen of the app. Each step does what a person does and then checks that the app
//! answered: a control that appears, or the change read back through the product CLI.

mod access;
mod agent;
mod editors;
mod library;
mod publish;
mod studio;
mod system;
mod workflows;

use anyhow::Result;

use crate::runner::Context;

#[derive(Clone, Copy)]
pub struct Scenario {
    pub id: &'static str,
    /// The screen it tests, as the sidebar names it.
    pub screen: &'static str,
    pub title: &'static str,
    pub run: fn(&mut Context) -> Result<()>,
}

/// Creates the account the other scenarios sign in with.
pub const SIGN_UP: &str = "sign-up";

/// In the order they run: later ones use what earlier ones made.
pub fn all() -> Vec<Scenario> {
    [
        access::SCENARIOS,
        studio::SCENARIOS,
        editors::SCENARIOS,
        library::SCENARIOS,
        agent::SCENARIOS,
        publish::SCENARIOS,
        system::SCENARIOS,
        workflows::SCENARIOS,
    ]
    .concat()
}
