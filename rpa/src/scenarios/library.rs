//! Media Library and Brand Kit.

use anyhow::Result;

use super::Scenario;
use crate::driver::{Press, button, field, role};
use crate::runner::Context;

pub const SCENARIOS: &[Scenario] = &[
    Scenario {
        id: "library",
        screen: "Media Library",
        title: "Media library: kinds, search, tags, reuse and import",
        run: library,
    },
    Scenario {
        id: "brand",
        screen: "Brand Kit",
        title: "Brand kit: add a colour and a font",
        run: brand,
    },
];

fn library(c: &mut Context) -> Result<()> {
    c.step("Open the media library", |c| {
        c.nav("Media Library")?;
        c.see(&button("Browse files"))
    })?;
    c.step("Show one kind at a time", |c| {
        for tab in ["Videos", "Images", "Sounds", "All"] {
            c.click(&role("TabItem", tab).containing())?;
        }

        c.see(&button("qa-clip.mp4").containing())
    })?;
    c.step("Search by name", |c| {
        c.fill("Search assets…", "qa-clip")?;
        c.ui.wait_gone(&button("qa-picture.png").containing().right_of(230))?;
        c.ui.replace(&field("Search assets…"), 10, "")
    })?;
    c.step("Select a file and tag it", |c| {
        c.click(&button("qa-clip.mp4").containing().right_of(230))?;
        c.fill("New tag", "robot")?;
        c.click(&button("Add").right_of(900))?;
        c.see(&button("Remove tag robot"))?;
        c.click(&button("Remove tag robot"))?;
        c.ui.wait_gone(&button("Remove tag robot"))
    })?;
    c.step("Turn reuse on and off", |c| {
        c.click(&role("", "Reuse in other projects"))?;
        c.click(&role("", "Reuse in other projects"))
    })?;

    let copy = c.sandbox.new_picture("robot-import.png")?;
    c.step("Import a new file", |c| {
        c.click(&button("Browse files"))?;
        c.ui.file_dialog(&copy.to_string_lossy())?;
        c.see(&button("robot-import.png").containing())
    })
}

fn brand(c: &mut Context) -> Result<()> {
    c.step("Open the brand kit", |c| {
        c.nav("Brand Kit")?;
        c.see(&button("Add color token"))
    })?;
    c.step("Add a colour", |c| {
        c.click(&button("Add color token"))?;
        c.fill("Primary Indigo", "Robot Red")?;
        c.fill("#5B5DEA", "#E5484D")?;
        c.click(&button("Save colour"))?;
        c.saved(&["brand:show"], "robot_red")
    })?;
    c.step("Add a font from this computer", |c| {
        let font = c.sandbox.files().join("robot-sans.ttf");
        std::fs::copy(r"C:\Windows\Fonts\arial.ttf", &font)?;
        c.click(&button("Add font"))?;
        c.fill("Brand Sans", "Robot Sans")?;
        c.click(&role("TabItem", "700"))?;
        c.click(&button("Choose font file"))?;
        c.ui.file_dialog(&font.to_string_lossy())?;
        c.ui.pause(std::time::Duration::from_millis(600))?;
        c.click(&button("Save font"))?;
        c.ui.wait_gone(&button("Choose font file"))?;
        c.saved(&["brand:show"], "Robot Sans")
    })?;
    c.step("Offer the export of the brand", |c| {
        c.click(&button("Export Brand JSON"))?;
        let out = c.sandbox.files().join("brand.json");
        c.ui.file_dialog(&out.to_string_lossy())?;
        c.press(Press::Escape)
    })
}
