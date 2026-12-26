//! The video, image and sound editors, and History.

use std::time::Duration;

use anyhow::{Result, bail};

use super::Scenario;
use crate::driver::{Press, any, button, field, role};
use crate::runner::Context;
use crate::seed;

pub const SCENARIOS: &[Scenario] = &[
    Scenario {
        id: "video",
        screen: "Video Editor",
        title: "Video editor: add media, captions and text, undo, play and export",
        run: video,
    },
    Scenario {
        id: "image",
        screen: "Image Editor",
        title: "Image editor: layers, undo, resize and export",
        run: image,
    },
    Scenario {
        id: "sound",
        screen: "Sound Editor",
        title: "Sound editor: new sound, import, markers, effects and loudness",
        run: sound,
    },
    Scenario {
        id: "history",
        screen: "History",
        title: "History: filter and open an entry",
        run: history,
    },
];

fn video(c: &mut Context) -> Result<()> {
    let project = c.seed.video.clone();
    c.step("Open the video editor on the project", |c| {
        c.nav("Video Editor")?;

        if !c.ui.has(&button("Export MP4")) {
            c.click(&button(seed::VIDEO).containing().right_of(230))?;
        }

        c.see(&button("Export MP4"))
    })?;
    c.step("Add a clip from the media bin", |c| {
        c.click(&button("Media").nth(0))?;
        c.click(&button("Add to the timeline"))?;
        c.saved(&["history", "--project", &project], "clip")
    })?;
    c.step("Add a caption", |c| {
        c.click(&button("Add caption"))?;
        c.saved(&["history", "--project", &project], "caption")
    })?;
    c.step("Add a title from the text panel", |c| {
        c.click(&button("Text").in_sidebar())?;
        c.fill("Text to add", "Robot title")?;
        c.click(&button("Add at the playhead"))?;
        c.saved(&["history", "--project", &project], "Robot title")
    })?;
    c.step("Undo and redo", |c| {
        c.click(&button("Undo (Ctrl+Z)"))?;
        c.see(&button("Redo (Ctrl+Shift+Z)"))?;
        c.click(&button("Redo (Ctrl+Shift+Z)"))?;
        c.saved(&["history", "--project", &project], "Robot title")
    })?;
    c.step("Step through frames and play", |c| {
        c.click(&button("Next frame"))?;
        c.click(&button("Previous frame"))?;
        c.click(&button("Forward one second"))?;
        c.click(&button("Play or pause (Space)"))?;
        c.ui.pause(Duration::from_secs(3))?;
        c.click(&button("Play or pause (Space)"))
    })?;
    c.step("Open every side panel", |c| {
        for panel in [
            "Captions",
            "Audio",
            "Effects and transitions",
            "Timeline settings",
            "History",
            "Media",
        ] {
            c.click(&button(panel).in_sidebar())?;
        }

        c.see(&button("Import"))
    })?;
    c.step("Export the video", |c| {
        c.click(&button("Export MP4"))?;
        c.click(&button("Instagram Reels"))?;
        c.click(&button("Start export"))?;
        c.ui.pause(Duration::from_secs(3))?;
        c.ui.wait_within(&button("Start export"), Duration::from_secs(240))?;
        c.press(Press::Escape)?;
        c.saved(&["job:list", "--project", &project], "succeeded")
    })?;
    c.step("Leave the editor", |c| {
        c.click(&button("Studio"))?;
        c.see(&button("Home").in_sidebar())
    })
}

fn image(c: &mut Context) -> Result<()> {
    c.step("Open the image editor on the thumbnail", |c| {
        c.nav("Image Editor")?;

        if !c.ui.has(&button("Add text (T)")) {
            c.click(&button("QA thumbnail").containing().right_of(230))?;
        }

        c.see(&button("Add text (T)"))
    })?;
    c.step("Add a text layer and a rectangle", |c| {
        c.click(&button("Add text (T)"))?;
        c.see(&button("Layer Text"))?;
        c.click(&button("Add a rectangle"))?;
        c.ui.pause(Duration::from_secs(2))
    })?;
    c.step("Align and change the text", |c| {
        c.click(&button("Layer Text"))?;
        c.click(&button("Center"))?;
        c.click(&button("Middle"))?;
        c.ui.pause(Duration::from_secs(2))
    })?;
    c.step("Duplicate and delete the layer", |c| {
        c.click(&button("Duplicate (Ctrl+D)"))?;
        c.ui.pause(Duration::from_secs(2))?;
        c.click(&button("Delete (Del)"))?;
        c.ui.pause(Duration::from_secs(2))
    })?;
    c.step("Hide, show and lock a layer", |c| {
        c.click(&button("Show or hide"))?;
        c.click(&button("Show or hide"))?;
        c.click(&button("Lock or unlock"))?;
        c.click(&button("Lock or unlock"))
    })?;
    c.step("Undo, redo and zoom", |c| {
        c.click(&button("Undo (Ctrl+Z)"))?;
        c.click(&button("Redo (Ctrl+Shift+Z)"))?;
        c.click(&button("Zoom in"))?;
        c.click(&button("Zoom out"))?;
        c.click(&button("Fit"))
    })?;
    c.step("Offer the sizes of Magic Resize", |c| {
        c.click(&button("Magic Resize"))?;
        c.see(&any("Square 1080×1080"))?;
        c.press(Press::Escape)
    })?;

    let out = c.sandbox.files().join("robot-image.png");
    c.step("Export a PNG", |c| {
        c.click(&button("Export").right_of(900))?;
        c.click(&button("PNG"))?;
        c.click(&button("Export").nth(1))?;
        c.ui.pause(Duration::from_secs(2))?;

        // The dialog may ask where to save, or write to the workspace by itself.
        let mut saved_external = false;
        if c.ui.has(&any("Salvar como")) || c.ui.has(&any("Save As")) {
            c.ui.file_dialog(&out.to_string_lossy())?;
            saved_external = true;
        }

        c.ui.pause(Duration::from_secs(4))?;
        c.press(Press::Escape)?;

        if saved_external {
            let meta = std::fs::metadata(&out)
                .map_err(|err| anyhow::anyhow!("exported PNG {} was not created: {err}", out.display()))?;
            if meta.len() == 0 {
                anyhow::bail!("exported PNG {} is empty", out.display());
            }
            Ok(())
        } else {
            c.saved(&["image:list"], "QA thumbnail")
        }
    })?;
    c.step("Leave the editor", |c| {
        c.click(&button("Studio"))?;
        c.see(&button("Home").in_sidebar())
    })
}

fn sound(c: &mut Context) -> Result<()> {
    let [_, tone, _] = c.sandbox.media()?;
    c.step("Open the sound editor", |c| {
        c.nav("Sound Editor")?;
        c.see(&button("Blank sound"))
    })?;
    c.step("Create a blank sound", |c| {
        c.fill("Name of the new one (optional)", "Robot sound")?;
        c.click(&button("Blank sound"))?;
        c.see(&button("Add marker"))?;
        c.saved(&["sound:list"], "Robot sound")
    })?;
    c.step("Import an audio file", |c| {
        c.click(&button("Import sound"))?;
        c.ui.file_dialog(&tone.to_string_lossy())?;
        c.see(&button("Normalize -14 LUFS"))?;
        c.ui.wait_within(&button("Export").right_of(900), Duration::from_secs(60))
            .map(|_| ())
    })?;
    c.step("Add a marker", |c| {
        c.fill("Marker name", "Robot marker")?;
        c.click(&button("Add marker"))?;
        c.see(&button("Remove marker 1"))
    })?;
    c.step("Look at loudness, clip and effects", |c| {
        c.click(&button("Loudness"))?;
        c.click(&button("Clip"))?;
        c.click(&button("FX Rack"))?;
        c.click(&button("Add effect"))?;
        c.press(Press::Escape)
    })?;
    c.step("Normalize the loudness and undo", |c| {
        c.click(&button("Normalize -14 LUFS"))?;
        c.ui.wait_within(&button("Undo (Ctrl+Z)"), Duration::from_secs(15))?;
        c.click(&button("Undo (Ctrl+Z)"))?;
        c.see(&button("Redo (Ctrl+Shift+Z)"))
    })?;
    c.step("Open the export", |c| {
        c.click(&button("Export").right_of(900))?;
        c.ui.pause(Duration::from_secs(2))?;
        c.press(Press::Escape)?;
        c.click(&button("Studio"))?;
        c.see(&button("Home").in_sidebar())
    })
}

fn history(c: &mut Context) -> Result<()> {
    c.step("Open History", |c| {
        c.nav("History")?;
        c.see(&button("All actors"))
    })?;
    c.step("Filter by actor", |c| {
        c.click(&button("You"))?;
        c.click(&button("Agents only"))?;
        c.click(&button("All actors"))
    })?;
    c.step("Filter by command", |c| {
        c.fill("Filter by command or project…", "caption")?;
        c.ui.pause(Duration::from_secs(2))?;
        c.ui.replace(&field("Filter by command or project…"), 10, "")
    })?;
    c.step("The entries of the run are listed", |c| {
        let rows =
            c.ui.snapshot()?
                .into_iter()
                .filter(|n| n.role == "Button" && n.rect[0] > 230 && n.rect[1] > 180)
                .count();

        if rows == 0 {
            bail!("the history is empty after the editors made changes");
        }

        c.see(&role("Edit", "Filter by command or project…"))
    })
}
