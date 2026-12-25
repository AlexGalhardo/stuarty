//! Settings, the command palette and the theme.

use std::time::Duration;

use anyhow::Result;

use super::Scenario;
use crate::driver::{Press, any, button, role};
use crate::runner::Context;

pub const SCENARIOS: &[Scenario] = &[
    Scenario {
        id: "settings",
        screen: "Settings",
        title: "Settings: theme, API key, tools, system, trash and shortcuts",
        run: settings,
    },
    Scenario {
        id: "palette",
        screen: "Command palette",
        title: "Command palette: search and jump to a screen",
        run: palette,
    },
];

fn settings(c: &mut Context) -> Result<()> {
    c.step("Open Settings", |c| {
        c.nav("Settings")?;
        c.see(&button("General & Appearance"))
    })?;
    c.step("Switch to the light theme and back", |c| {
        c.click(&button("Light (Paper)"))?;
        c.ui.pause(Duration::from_secs(2))?;
        c.click(&button("Dark (Ink)"))?;
        c.click(&button("Switch between Ink and Paper"))?;
        c.click(&button("Switch between Ink and Paper"))
    })?;
    c.step("Create an API key", |c| {
        c.click(&button("API keys").right_of(230))?;
        c.fill("CI on my server", "Robot key")?;
        c.tick("edit: Change projects, texts and the library")?;
        c.click(&button("Create key"))?;
        c.ui.pause(Duration::from_secs(2))?;
        c.press(Press::Escape)
    })?;
    c.step("See the tools and run the system checks", |c| {
        c.click(&button("Tools & transcription"))?;
        c.see(&button("Install Whisper"))?;
        c.click(&button("Workspace & system"))?;
        c.see(&button("Export backup (.zip)"))?;
        c.see(&button("Import backup (.zip)"))?;
        c.click(&button("Run again"))?;
        c.ui.pause(Duration::from_secs(3))
    })?;
    c.step(
        "Inspect Diagnostics & Reports and copy sanitized report",
        |c| {
            c.click(&button("Diagnostics & Reports"))?;
            c.see(&button("Copy report"))?;
            c.see(&button("Save log file"))?;
            c.see(&button("Open GitHub issue"))?;
            c.click(&button("Copy report"))?;
            c.ui.pause(Duration::from_secs(1))?;
            let copied = c.clipboard()?;
            if !copied.contains("## Stuarty Diagnostic Report")
                || !copied.contains("<!-- stuarty-fp:")
            {
                anyhow::bail!("unexpected diagnostic report on clipboard: {copied}");
            }
            Ok(())
        },
    )?;
    c.step(
        "Inspect Updates settings (DoClip-style GitHub updater)",
        |c| {
            c.click(&button("Updates"))?;
            c.see(&button("Check for updates"))?;
            c.see(&button("Open GitHub Releases"))
        },
    )?;
    c.step("See the trash and the shortcuts", |c| {
        c.click(&button("Trash").right_of(230))?;
        c.see(&button("Empty trash"))?;
        c.click(&button("Keyboard shortcuts"))?;
        c.click(&button("General & Appearance"))?;
        c.see(&button("Dark (Ink)"))
    })
}

fn palette(c: &mut Context) -> Result<()> {
    c.step("Search for a screen and go there", |c| {
        c.nav("Home")?;
        c.click(&button("Search commands"))?;
        c.ui.type_text("webh")?;
        c.click(&role("ListItem", "Go to Webhooks"))?;
        c.see(&button("New webhook"))
    })?;
    c.step("Open with Ctrl+K and leave with Escape", |c| {
        c.nav("Home")?;

        // Background mode cannot hold Ctrl; the button stands for the shortcut.
        if !c.ui.chord('k')? {
            c.click(&button("Search commands"))?;
        }

        c.see(&any("Go to Home"))?;
        c.press(Press::Escape)?;
        c.ui.wait_gone(&any("Go to Home"))
    })
}
