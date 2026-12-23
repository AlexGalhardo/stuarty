//! Shows what the robot can see: opens a screen, optionally acts on it, and prints the controls that changed.
//! This is how a scenario is written or repaired after the app changes.

use std::collections::HashSet;
use std::sync::Arc;
use std::sync::atomic::AtomicBool;
use std::time::Duration;

use anyhow::Result;

use crate::driver::{Driver, InputMode, Press, any, field};
use crate::sandbox::{Binaries, PASSWORD, Sandbox, USERNAME};
use crate::{seed, win32};

/// `steps`: `route:<screen>` opens the app there; `click:<name>`, `at:<x>,<y>`, `type:<text>`, `field:<name>`,
/// `enter`, `escape`, `wait` act; every step prints what appeared. `VIDEO`, `IMAGE`, `TEXT` stand for the seed ids.
pub fn run(binaries: Binaries, steps: &[String]) -> Result<()> {
    let mut sandbox = Sandbox::start(binaries)?;
    let seed = seed::seed(&sandbox)?;
    let login = format!("{USERNAME}:{PASSWORD}");
    let mut driver: Option<Driver> = None;
    let mut seen = HashSet::new();

    for step in steps {
        let (verb, value) = step.split_once(':').unwrap_or((step.as_str(), ""));

        if verb == "route" {
            let route = value
                .replace("VIDEO", &seed.video)
                .replace("IMAGE", &seed.document)
                .replace("TEXT", &seed.text);
            let vars: &[(&str, &str)] = if route == "signup" {
                &[]
            } else {
                &[("STUARTY_DESKTOP_LOGIN", &login)]
            };
            let args: &[&str] = if route == "signup" {
                &[]
            } else {
                &["--route", &route]
            };
            let window = sandbox.open_app(args, vars)?;
            driver = Some(Driver::new(
                window,
                InputMode::Background,
                Duration::from_millis(500),
                Arc::new(AtomicBool::new(false)),
            )?);
            seen.clear();
            // The toast of the pending approval covers the header buttons for a few seconds.
            if let Some(ui) = driver.as_ref() {
                ui.pause(Duration::from_secs(5))?;
            }
        }

        let Some(ui) = driver.as_mut() else { continue };

        match verb {
            "click" => ui.click(&any(value))?,
            "field" => ui.click(&field(value))?,
            "at" => {
                let (x, y) = value.split_once(',').unwrap_or(("0", "0"));
                ui.click_at(x.parse()?, y.parse()?)?;
            }
            "type" => ui.type_text(value)?,
            "enter" => ui.press(Press::Enter)?,
            "escape" => ui.press(Press::Escape)?,
            "tab" => ui.press(Press::Tab)?,
            _ => {}
        }

        ui.pause(Duration::from_secs(2))?;
        let mut now = HashSet::new();
        println!("=== {step}");

        for node in ui.snapshot()? {
            let line = format!(
                "{} '{}' @{},{}{}",
                node.role,
                node.name,
                node.rect[0],
                node.rect[1],
                if node.enabled { "" } else { " off" }
            );

            if !seen.contains(&line)
                && ![
                    "Minimize",
                    "Maximize",
                    "Close",
                    "Sistema",
                    "Minimizar",
                    "Restaurar",
                    "Fechar",
                ]
                .contains(&node.name.as_str())
            {
                println!("{line}");
            }

            now.insert(line);
        }

        seen = now;
        win32::screenshot(ui.window(), &sandbox.dir.join("last.bmp"))?;
    }

    println!("files in {}", sandbox.dir.display());

    Ok(())
}
