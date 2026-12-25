//! Home, Projects, the project trail, Writing and Record.

use std::time::Duration;

use anyhow::{Result, bail};

use super::Scenario;
use crate::driver::{Press, any, button, field, role};
use crate::runner::Context;
use crate::seed;

pub const SCENARIOS: &[Scenario] = &[
    Scenario {
        id: "home",
        screen: "Home",
        title: "Home: every shortcut leads to its screen",
        run: home,
    },
    Scenario {
        id: "projects",
        screen: "Projects",
        title: "Projects: create, filter, duplicate, trash, templates, export and import",
        run: projects,
    },
    Scenario {
        id: "trail",
        screen: "Project trail",
        title: "Project trail: edit the details and add a text",
        run: trail,
    },
    Scenario {
        id: "writing",
        screen: "Writing",
        title: "Writing: new text, save a revision, preview and teleprompter",
        run: writing,
    },
    Scenario {
        id: "record",
        screen: "Record",
        title: "Record: choose the options and load the teleprompter",
        run: record,
    },
];

fn home(c: &mut Context) -> Result<()> {
    c.step("Open Home", |c| {
        c.nav("Home")?;
        c.see(&button("New project"))?;
        c.see(&button("Record take"))
    })?;
    c.step("The queue link opens Approvals", |c| {
        c.click(&role("Hyperlink", "Open queue"))?;
        c.see(&button("Everything"))
    })?;

    for (card, proof) in [
        ("Projects", "Import bundle"),
        ("Writing", "Draft with AI"),
        ("Sound Editor", "Blank sound"),
        ("Agent Studio", "Prompts"),
    ] {
        c.step(&format!("The {card} card opens its screen"), |c| {
            c.nav("Home")?;
            c.click(&button(card).right_of(230))?;
            c.see(&button(proof))
        })?;
    }

    c.step("Record take opens the recorder", |c| {
        c.nav("Home")?;
        c.click(&button("Record take"))?;
        c.see(&button("Start Recording").containing())
            .or_else(|_| c.see(&button("Display")))
    })?;
    c.step("New project opens the form and Cancel closes it", |c| {
        c.nav("Home")?;
        c.click(&button("New project"))?;
        c.see(&button("Create project"))?;
        c.click(&button("Cancel"))?;
        c.ui.wait_gone(&button("Create project"))
    })
}

const PROJECT: &str = "Robot reel project";

fn projects(c: &mut Context) -> Result<()> {
    c.step("Open Projects", |c| {
        c.nav("Projects")?;
        c.see(&button("Import bundle"))
    })?;
    c.step("Create a video project", |c| {
        c.click(&button("New project"))?;
        c.fill("4 to 32 letters, digits and spaces", PROJECT)?;
        c.fill(
            "What it is, for whom, and what it makes (64 characters or more)",
            "A vertical video the robot created by clicking and typing, to prove the form works.",
        )?;
        c.fill(
            "What exactly will it achieve?",
            "Publish one video made by the robot",
        )?;
        c.fill("How is success counted?", "The project appears in the list")?;
        c.fill(
            "Why can it be done with what you have?",
            "The form and the server are both ready",
        )?;
        c.fill(
            "Why does it matter?",
            "Creating a project is the first step",
        )?;
        c.fill(
            "Schedule and milestones",
            "Created and checked during this run",
        )?;
        c.fill("YYYY-MM-DD", &seed::tomorrow()[..10])?;
        c.click(&button("Create project"))?;
        c.saved(&["project:list"], PROJECT)
    })?;
    c.step("Filter the list by name", |c| {
        c.nav("Projects")?;
        c.fill("Filter projects by name…", "Robot")?;
        c.ui.wait_gone(&button("Edit Image"))?;
        c.ui.replace(&field("Filter projects by name…"), 8, "")?;
        c.see(&button("Edit Image"))
    })?;
    c.step("Filter by kind", |c| {
        c.click(&role("TabItem", "Image"))?;
        c.ui.wait_gone(&button("Write"))?;
        c.click(&role("TabItem", "Text"))?;
        c.see(&button("Write"))?;
        c.click(&role("TabItem", "All"))
    })?;
    c.step("Duplicate a project from its menu", |c| {
        c.click(&button("More actions"))?;
        c.click(&any("Duplicate"))?;
        c.see(&role("TabItem", "Your projects (5)"))
    })?;
    c.step("Move the copy to the trash and restore it", |c| {
        c.click(&button("More actions"))?;
        c.click(&any("Move to trash"))?;

        if c.ui.wait(&role("TabItem", "Trash (1)")).is_err() {
            c.click(&button("Move to trash"))?;
        }

        c.click(&role("TabItem", "Trash (1)"))?;
        c.click(&button("Restore").containing().right_of(230).on_screen())?;
        c.see(&role("TabItem", "Trash (0)"))?;
        c.click(&role("TabItem", "Your projects").containing())
    })?;
    c.step("Create a project from a template", |c| {
        c.click(&role("TabItem", "Templates").containing())?;
        c.click(&button("Use template"))?;
        c.fill(
            "4 to 32 letters, digits and spaces",
            "Robot template project",
        )?;
        c.click(&button("Create project"))?;
        c.saved(&["project:list"], "Robot template project")
    })?;

    let bundle = c.sandbox.files().join("robot.vvbundle");
    let bundle = bundle.to_string_lossy().into_owned();
    c.step("Export a project to a file", |c| {
        c.nav("Projects")?;
        c.click(&button("Export").right_of(230))?;
        c.ui.file_dialog(&bundle)?;
        c.ui.pause(Duration::from_secs(5))?;

        if !std::path::Path::new(&bundle).is_file() {
            bail!("no bundle was written at {bundle}");
        }

        Ok(())
    })?;
    c.step("Import the file back", |c| {
        // Wait for the export success toast in the top-right corner to clear before clicking Import bundle.
        c.ui.pause(Duration::from_secs(4))?;
        c.click(&button("Import bundle"))?;
        if c.ui.file_dialog(&bundle).is_err() {
            c.ui.pause(Duration::from_secs(3))?;
            c.click(&button("Import bundle"))?;
            c.ui.file_dialog(&bundle)?;
        }
        c.ui.pause(Duration::from_secs(5))?;
        c.press(Press::Escape)?;
        c.nav("Projects")?;
        c.see(&button("Import bundle"))
    })
}

fn trail(c: &mut Context) -> Result<()> {
    c.step("Open the trail of a project", |c| {
        c.nav("Projects")?;
        c.fill("Filter projects by name…", seed::VIDEO)?;
        c.click(&button("Trail"))?;
        c.see(&button("Add media"))
    })?;
    c.step("Edit the project details", |c| {
        c.click(&role("Hyperlink", "Edit details"))?;
        c.ui.replace(
            &field("4 to 32 letters, digits and spaces"),
            40,
            "QA video renamed",
        )?;
        c.click(&button("Save details"))?;
        c.saved(&["project:list"], "QA video renamed")?;
        c.click(&role("Hyperlink", "Edit details"))?;
        c.ui.replace(
            &field("4 to 32 letters, digits and spaces"),
            40,
            seed::VIDEO,
        )?;
        c.click(&button("Save details"))?;
        c.saved(&["project:list"], seed::VIDEO)
    })?;
    c.step("Add a text to the project", |c| {
        c.click(&button("Text").right_of(900))?;
        c.ui.fill(&field("Title"), "Robot trail note")?;
        c.click(&button("Add"))?;
        let project = c.seed.video.clone();
        c.saved(&["text:list", "--project", &project], "Robot trail note")?;
        // The new text opens in Writing.
        c.see(&button("Draft with AI"))
    })?;
    c.step("Go back to the trail and to the projects", |c| {
        c.nav("Projects")?;
        c.click(&button("Trail"))?;
        c.click(&role("Hyperlink", "Back to projects"))?;
        c.see(&button("Import bundle"))
    })
}

fn writing(c: &mut Context) -> Result<()> {
    let project = c.seed.text.clone();
    c.step("Open Writing", |c| {
        c.nav("Writing")?;
        c.see(&button("Draft with AI"))
    })?;
    c.step("Create a blog post", |c| {
        c.click(&button("New"))?;
        c.ui.fill(&field("Title").nth(1), "Robot article")?;
        c.click(&role("TabItem", "Blog post"))?;
        if !c.ui.has(&button(seed::TEXT).right_of(230)) {
            let current = ["Robot template project", "Robot project", seed::VIDEO]
                .into_iter()
                .find(|name| c.ui.has(&button(*name).right_of(230)))
                .unwrap_or(seed::VIDEO);
            c.click(&button(current).right_of(230))?;
            c.click(&any(seed::TEXT).containing().right_of(230))?;
        }

        c.click(&button("Create text"))?;
        c.saved(&["text:list", "--project", &project], "Robot article")
    })?;
    c.step("Write and save a revision", |c| {
        c.ui.fill(
            &field("Write in Markdown…"),
            "The robot types this paragraph like a writer would.",
        )?;
        c.click(&button("H2"))?;
        c.click(&button("Save revision"))?;
        c.see(&button("Revision").containing())
    })?;
    c.step("Preview, diff and back to writing", |c| {
        c.click(&role("TabItem", "Preview"))?;
        c.click(&role("TabItem", "Diff"))?;
        c.click(&role("TabItem", "Write"))?;
        c.see(&field("Write in Markdown…"))
    })?;
    c.step("Filter the documents", |c| {
        c.click(&role("TabItem", "Posts"))?;
        c.click(&role("TabItem", "All"))?;
        c.fill("Search scripts and posts…", "Robot")?;
        c.see(&button("Robot article"))
    })?;
    c.step("Open and close the teleprompter", |c| {
        c.click(&button("Teleprompter"))?;
        c.click(&button("Start"))?;
        c.ui.pause(Duration::from_secs(2))?;
        c.press(Press::Escape)?;
        c.see(&button("Draft with AI"))
    })
}

fn record(c: &mut Context) -> Result<()> {
    c.step("Open Record", |c| {
        c.nav("Record")?;
        c.see(&button("Display"))
    })?;
    c.step("Choose source, frame rate and countdown", |c| {
        c.click(&button("Window"))?;
        c.click(&button("Display"))?;
        c.click(&button("60"))?;
        c.click(&button("3s"))?;
        c.click(&button("Off"))
    })?;
    c.step("Load a text into the teleprompter", |c| {
        c.click(&button("Script:").containing())?;
        c.click(&role("MenuItem", "QA script"))?;
        c.see(&button("Scroll"))?;
        c.see(&button("Pop out teleprompter"))
    })?;
    // Recording needs the capture helper of `capture/`, which a development build does not carry.
    c.step("Start Recording is offered only with a source", |c| {
        let start =
            c.ui.snapshot()?
                .into_iter()
                .find(|n| n.name == "Start Recording");
        let no_source = c.ui.has(&button("No source available"));

        match start {
            Some(node) if node.enabled && no_source => bail!("recording is offered with no source"),
            Some(_) => Ok(()),
            None => bail!("there is no Start Recording button"),
        }
    })
}
