use std::path::PathBuf;
use std::process::ExitCode;
use std::sync::Arc;
use std::sync::atomic::AtomicBool;
use std::time::Duration;

use anyhow::{Context as _, Result, bail};
use clap::{Parser, Subcommand};

use stuarty_rpa::driver::InputMode;
use stuarty_rpa::issues;
use stuarty_rpa::runner::{self, Event, Options};
use stuarty_rpa::sandbox::Binaries;
use stuarty_rpa::{gui, inspect, scenarios, win32};

#[derive(Parser)]
#[command(
    name = "stuarty-rpa",
    about = "Tests the Stuarty desktop app like a person would (Windows)"
)]
struct Cli {
    /// The repository; the current folder or one above it by default.
    #[arg(long, global = true)]
    repo: Option<PathBuf>,
    /// Without a command the window opens.
    #[command(subcommand)]
    command: Option<Command>,
}

#[derive(Subcommand)]
enum Command {
    /// Lists the scenarios.
    List,
    /// Runs the scenarios with the real mouse and keyboard. Ctrl+Shift+F stops it.
    Run {
        /// Ids from `list`, separated by commas; all by default.
        #[arg(long, value_delimiter = ',')]
        only: Vec<String>,
        /// Posts the input to the app window instead: the mouse does not move.
        #[arg(long)]
        background: bool,
        /// Pause after each action, in milliseconds.
        #[arg(long, default_value_t = 300)]
        pace_ms: u64,
        /// Leave the app open at the end.
        #[arg(long)]
        keep_open: bool,
        /// Automatically file deduplicated GitHub issues via `gh` CLI for any failing scenarios.
        #[arg(long)]
        open_issues: bool,
    },
    /// Files deduplicated GitHub issues from a completed run directory's `issues.json`.
    ReportIssues {
        /// Path to an `rpa/logs/<run>` directory containing `issues.json`.
        dir: PathBuf,
    },
    /// Shows the controls of a screen, to write or repair a scenario: `inspect route:projects "click:New project"`.
    Inspect { steps: Vec<String> },
}

fn repository(given: Option<PathBuf>) -> Result<PathBuf> {
    if let Some(path) = given {
        return Ok(path);
    }

    let here = std::env::current_dir()?;
    here.ancestors()
        .find(|dir| dir.join("desktop/app/Cargo.toml").is_file())
        .map(PathBuf::from)
        .context("run it inside the repository or pass --repo")
}

fn execute() -> Result<bool> {
    let cli = Cli::parse();
    let repo = repository(cli.repo)?;

    let Some(command) = cli.command else {
        gui::run(repo)?;
        return Ok(true);
    };

    match command {
        Command::List => {
            for scenario in scenarios::all() {
                println!(
                    "{:<12} {:<18} {}",
                    scenario.id, scenario.screen, scenario.title
                );
            }
        }
        Command::Inspect { steps } => inspect::run(Binaries::of(&repo)?, &steps)?,
        Command::ReportIssues { dir } => {
            let raw = std::fs::read_to_string(dir.join("issues.json"))
                .with_context(|| format!("missing issues.json in {}", dir.display()))?;
            let drafts: Vec<issues::IssueDraft> = serde_json::from_str(&raw)?;
            if drafts.is_empty() {
                println!("No issue drafts to file.");
            } else {
                for outcome in issues::file_drafts(&drafts)? {
                    println!("{outcome}");
                }
            }
        }
        Command::Run {
            only,
            background,
            pace_ms,
            keep_open,
            open_issues,
        } => {
            if let Some(unknown) = only
                .iter()
                .find(|id| !scenarios::all().iter().any(|s| s.id == id.as_str()))
            {
                bail!("there is no scenario \"{unknown}\"; see `list`");
            }

            let options = Options {
                only,
                mode: if background {
                    InputMode::Background
                } else {
                    InputMode::Real
                },
                pace: Duration::from_millis(pace_ms),
                keep_open,
                logs: repo.join("rpa/logs"),
                open_issues,
            };
            let mut failed = 0;
            runner::run(
                Binaries::of(&repo)?,
                &options,
                &Arc::new(AtomicBool::new(false)),
                &mut |event| match event {
                    Event::Scenario {
                        index,
                        total,
                        title,
                    } => println!("\n[{index}/{total}] {title}"),
                    Event::Step(name) => println!("    - {name}"),
                    Event::Result { error: None, .. } => println!("    PASS"),
                    Event::Result {
                        error: Some(error), ..
                    } => println!("    FAIL: {error}"),
                    Event::Done {
                        passed,
                        failed: wrong,
                        report,
                    } => {
                        failed = wrong;
                        println!(
                            "\n{passed} passed, {wrong} failed. Report: {}",
                            report.display()
                        );
                    }
                },
            )?;

            return Ok(failed == 0);
        }
    }

    Ok(true)
}

fn main() -> ExitCode {
    win32::set_dpi_aware();

    match execute() {
        Ok(true) => ExitCode::SUCCESS,
        Ok(false) => ExitCode::FAILURE,
        Err(error) => {
            eprintln!("error: {error:#}");
            ExitCode::from(2)
        }
    }
}
