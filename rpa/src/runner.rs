//! Runs scenarios one after another in one session of the app, as a person would, and starts the app again after a
//! failure so that one broken screen does not fail the ones after it.

use std::collections::BTreeSet;
use std::fs;
use std::path::PathBuf;
use std::process::Command;
use std::sync::Arc;
use std::sync::atomic::{AtomicBool, Ordering};
use std::time::{Duration, Instant};

use anyhow::{Context as _, Result, bail};

use crate::driver::{Driver, InputMode, Press, Query, button, field, role};
use crate::issues;
use crate::report::{self, CoverageSummary, ScenarioResult, StepResult};
use crate::sandbox::{Binaries, PASSWORD, Sandbox, USERNAME};
use crate::scenarios::{self, Scenario};
use crate::seed::{self, Seed};
use crate::win32;

#[derive(Clone, Debug)]
pub struct Options {
    /// Ids of the scenarios to run; empty: all. Signing up always runs first.
    pub only: Vec<String>,
    pub mode: InputMode,
    /// Pause after each action.
    pub pace: Duration,
    /// Leave the app open when the run ends.
    pub keep_open: bool,
    /// Each run writes its report in a folder of its own below this one.
    pub logs: PathBuf,
    /// When true, automatically files deduplicated GitHub issues via `gh` CLI for any failing scenarios.
    pub open_issues: bool,
}

#[derive(Debug)]
pub enum Event {
    Scenario {
        index: usize,
        total: usize,
        title: &'static str,
    },
    Step(String),
    Result {
        title: &'static str,
        error: Option<String>,
    },
    Done {
        passed: usize,
        failed: usize,
        report: PathBuf,
    },
}

/// What a scenario has in hand.
pub struct Context<'a> {
    pub ui: Driver,
    pub sandbox: &'a mut Sandbox,
    pub seed: &'a Seed,
    /// The account as it stands: a scenario may rename it or change the password.
    pub username: String,
    pub password: String,
    pub backup_codes: Vec<String>,
    steps: Vec<StepResult>,
    emit: &'a mut dyn FnMut(Event),
}

impl Context<'_> {
    /// One thing a person does or checks. It appears in the report with its result.
    pub fn step(&mut self, name: &str, action: impl FnOnce(&mut Self) -> Result<()>) -> Result<()> {
        (self.emit)(Event::Step(name.to_owned()));
        let started = Instant::now();
        let mut result = action(self);

        if result.is_ok() && !self.sandbox.app_alive() {
            result = Err(anyhow::anyhow!("the app closed by itself"));
        }

        let error = result.as_ref().err().map(|e| format!("{e:#}"));
        self.steps.push(StepResult {
            name: name.to_owned(),
            error,
            millis: started.elapsed().as_millis(),
        });

        result.with_context(|| name.to_owned())
    }

    /// Clicks an entry of the sidebar.
    pub fn nav(&mut self, label: &str) -> Result<()> {
        self.ui.click(&button(label).in_sidebar())?;
        self.ui.pause(Duration::from_millis(900))
    }

    pub fn click(&mut self, query: &Query) -> Result<()> {
        self.ui.click(query)
    }

    pub fn fill(&mut self, label: &str, text: &str) -> Result<()> {
        self.ui.fill(&field(label), text)
    }

    pub fn see(&mut self, query: &Query) -> Result<()> {
        self.ui.wait(query).map(|_| ())
    }

    pub fn press(&mut self, key: Press) -> Result<()> {
        self.ui.press(key)?;
        self.ui.pause(Duration::from_millis(600))
    }

    pub fn tick(&mut self, label: &str) -> Result<()> {
        self.ui.click(&role("CheckBox", label))
    }

    /// Waits until the output of a CLI command satisfies `found`: the proof that a click changed the workspace.
    fn until(&mut self, args: &[&str], what: &str, found: impl Fn(&str) -> bool) -> Result<()> {
        let end = Instant::now() + Duration::from_secs(30);

        loop {
            let mut with_json = args.to_vec();
            with_json.push("--json");
            let output = self.sandbox.cli(&with_json)?;

            if found(&output) {
                return Ok(());
            }

            if Instant::now() > end {
                let answer: String = output.chars().take(400).collect();
                bail!("`stuarty {}` {what}; it answered: {answer}", args.join(" "));
            }

            self.ui.pause(Duration::from_millis(700))?;
        }
    }

    pub fn saved(&mut self, args: &[&str], text: &str) -> Result<()> {
        self.until(args, &format!("never showed \"{text}\""), |output| {
            output.contains(text)
        })
    }

    pub fn removed(&mut self, args: &[&str], text: &str) -> Result<()> {
        self.until(args, &format!("still shows \"{text}\""), |output| {
            !output.contains(text)
        })
    }

    /// The text on the Windows clipboard.
    pub fn clipboard(&self) -> Result<String> {
        let output = Command::new("powershell")
            .args(["-NoProfile", "-Command", "Get-Clipboard -Raw"])
            .output()?;

        Ok(String::from_utf8_lossy(&output.stdout).into_owned())
    }

    /// Signs in from the sign-in screen with the account as it stands.
    pub fn sign_in(&mut self) -> Result<()> {
        let (username, password) = (self.username.clone(), self.password.clone());
        // The name may come filled in: erase it before typing.
        self.ui
            .replace(&field("Username or email"), 40, &username)?;
        self.ui.fill(&field("Password"), &password)?;
        self.ui.click(&button("Sign in"))?;
        self.signed_in()
    }

    /// Waits for the studio and for the toast of the pending approvals, which covers the header buttons, to leave.
    pub fn signed_in(&mut self) -> Result<()> {
        self.see(&button("Home").in_sidebar())?;
        self.ui.pause(Duration::from_secs(7))
    }
}

fn open(sandbox: &mut Sandbox, options: &Options, stop: &Arc<AtomicBool>) -> Result<Driver> {
    let window = sandbox.open_app(&[], &[])?;

    Driver::new(window, options.mode, options.pace, Arc::clone(stop))
}

/// The scenarios a run goes through: the account is always created first.
pub fn selection(only: &[String]) -> Vec<Scenario> {
    scenarios::all()
        .into_iter()
        .filter(|s| {
            only.is_empty() || s.id == scenarios::SIGN_UP || only.iter().any(|id| id == s.id)
        })
        .collect()
}

pub fn run(
    binaries: Binaries,
    options: &Options,
    stop: &Arc<AtomicBool>,
    emit: &mut dyn FnMut(Event),
) -> Result<PathBuf> {
    let chosen = selection(&options.only);
    let mut sandbox = Sandbox::start(binaries)?;
    let seed = seed::seed(&sandbox)?;
    let dir = options.logs.join(
        sandbox
            .dir
            .file_name()
            .context("the workspace has no name")?,
    );
    fs::create_dir_all(&dir)?;
    let mut results = Vec::new();
    let mut seen_all = BTreeSet::new();
    let mut used_all = BTreeSet::new();
    let (mut username, mut password, mut codes) =
        (USERNAME.to_owned(), PASSWORD.to_owned(), Vec::new());
    let mut running: Option<Driver> = None;

    for (index, scenario) in chosen.iter().enumerate() {
        if stop.load(Ordering::Relaxed) {
            break;
        }

        emit(Event::Scenario {
            index: index + 1,
            total: chosen.len(),
            title: scenario.title,
        });
        let fresh = running.is_none();
        let ui = match running.take() {
            Some(ui) => ui,
            None => open(&mut sandbox, options, stop)?,
        };
        let mut context = Context {
            ui,
            sandbox: &mut sandbox,
            seed: &seed,
            username: username.clone(),
            password: password.clone(),
            backup_codes: codes.clone(),
            steps: Vec::new(),
            emit: &mut *emit,
        };
        let mut outcome = Ok(());

        if fresh && scenario.id != scenarios::SIGN_UP {
            outcome = context.step("Sign in again", Context::sign_in);
        }

        let outcome = outcome.and_then(|()| (scenario.run)(&mut context));
        let error = outcome.err().map(|e| format!("{e:#}"));
        let mut screenshot = None;

        if error.is_some() {
            let name = format!("{}.bmp", scenario.id);

            if win32::screenshot(context.ui.window(), &dir.join(&name)).is_ok() {
                screenshot = Some(name);
            }
        }

        let (seen, used) = context.ui.coverage();
        seen_all.extend(seen);
        used_all.extend(used);

        let steps = std::mem::take(&mut context.steps);

        // After a success the next scenario goes on in the same window with any rotated credentials;
        // after a failure, discard unverified credential mutations and restart cleanly.
        if error.is_none() {
            (username, password, codes) = (
                context.username.clone(),
                context.password.clone(),
                context.backup_codes.clone(),
            );
            running = Some(context.ui);
        }

        sandbox.copy_logs_to(&dir);
        let coverage = CoverageSummary::from_sets(&seen_all, &used_all);

        emit(Event::Result {
            title: scenario.title,
            error: error.clone(),
        });
        results.push(ScenarioResult {
            id: scenario.id,
            title: scenario.title,
            steps,
            screenshot,
            error,
        });
        report::save(&dir, &results, &coverage)?;
    }

    sandbox.copy_logs_to(&dir);
    let coverage = CoverageSummary::from_sets(&seen_all, &used_all);
    let page = report::save(&dir, &results, &coverage)?;
    if options.open_issues {
        let drafts = issues::drafts_from(&dir, &results);
        if !drafts.is_empty() {
            let outcomes = issues::file_drafts(&drafts)?;
            for line in outcomes {
                eprintln!("GitHub issue: {line}");
            }
        }
    }
    let passed = results.iter().filter(|r| r.passed()).count();

    if options.keep_open {
        sandbox.keep_app();
    }

    emit(Event::Done {
        passed,
        failed: results.len() - passed,
        report: page.clone(),
    });

    Ok(page)
}
