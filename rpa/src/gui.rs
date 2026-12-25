//! The window of the robot: choose the screens, run, follow. While the real mouse is in use it shrinks to a thin bar
//! over the taskbar, so that it never covers the app under test.

use std::path::PathBuf;
use std::sync::Arc;
use std::sync::atomic::{AtomicBool, Ordering};
use std::sync::mpsc::{self, Receiver};
use std::thread;
use std::time::Duration;

use anyhow::{Result, anyhow};
use eframe::egui::{self, Color32, FontData, FontFamily, RichText, ViewportCommand, WindowLevel};

use crate::driver::InputMode;
use crate::runner::{self, Event, Options};
use crate::sandbox::Binaries;
use crate::scenarios::{self, Scenario};

const SIZE: egui::Vec2 = egui::vec2(720.0, 690.0);
const BAR: egui::Vec2 = egui::vec2(620.0, 34.0);

enum Message {
    Run(Event),
    Failed(String),
}

struct App {
    repo: PathBuf,
    scenarios: Vec<(Scenario, bool, Option<bool>)>,
    real_mouse: bool,
    slow: bool,
    keep_open: bool,
    dark: bool,
    running: Option<Receiver<Message>>,
    stop: Arc<AtomicBool>,
    status: String,
    progress: (usize, usize),
    passed: usize,
    failed: usize,
    log: Vec<String>,
    report: Option<PathBuf>,
}

impl App {
    fn new(repo: PathBuf) -> Self {
        Self {
            repo,
            scenarios: scenarios::all()
                .into_iter()
                .map(|s| (s, true, None))
                .collect(),
            real_mouse: true,
            slow: true,
            keep_open: false,
            dark: true,
            running: None,
            stop: Arc::new(AtomicBool::new(false)),
            status: "Ready".to_owned(),
            progress: (0, 0),
            passed: 0,
            failed: 0,
            log: Vec::new(),
            report: None,
        }
    }

    fn compact(&self) -> bool {
        self.running.is_some() && self.real_mouse
    }

    fn start(&mut self, ctx: &egui::Context) {
        let only: Vec<String> = self
            .scenarios
            .iter()
            .filter(|(_, on, _)| *on)
            .map(|(s, _, _)| s.id.to_owned())
            .collect();

        if only.is_empty() {
            self.status = "Choose at least one screen".to_owned();
            return;
        }

        let options = Options {
            only,
            mode: if self.real_mouse {
                InputMode::Real
            } else {
                InputMode::Background
            },
            pace: Duration::from_millis(if self.slow { 450 } else { 150 }),
            keep_open: self.keep_open,
            logs: self.repo.join("rpa/logs"),
            open_issues: false,
        };
        let (sender, receiver) = mpsc::channel();
        let (repo, stop, repaint) = (
            self.repo.clone(),
            Arc::new(AtomicBool::new(false)),
            ctx.clone(),
        );
        self.stop = Arc::clone(&stop);
        thread::spawn(move || {
            let outcome = Binaries::of(&repo).and_then(|binaries| {
                runner::run(binaries, &options, &stop, &mut |event| {
                    // The window may be closing: there is then nobody to tell.
                    let _ = sender.send(Message::Run(event));
                    repaint.request_repaint();
                })
            });

            if let Err(error) = outcome {
                let _ = sender.send(Message::Failed(format!("{error:#}")));
                repaint.request_repaint();
            }
        });

        for (_, _, result) in &mut self.scenarios {
            *result = None;
        }

        (
            self.running,
            self.report,
            self.passed,
            self.failed,
            self.progress,
        ) = (Some(receiver), None, 0, 0, (0, 0));
        self.log.clear();
        self.status = "Starting the server and the app…".to_owned();

        if self.real_mouse {
            self.shape(ctx, true);
        }
    }

    /// The thin bar over the taskbar, or the full window.
    fn shape(&self, ctx: &egui::Context, bar: bool) {
        let monitor = ctx
            .input(|i| i.viewport().monitor_size)
            .unwrap_or(egui::vec2(1366.0, 768.0));
        let (size, position, level) = if bar {
            (
                BAR,
                egui::pos2((monitor.x - BAR.x) / 2.0, monitor.y - BAR.y - 2.0),
                WindowLevel::AlwaysOnTop,
            )
        } else {
            (
                SIZE,
                egui::pos2(((monitor.x - SIZE.x) / 2.0).max(0.0), 0.0),
                WindowLevel::Normal,
            )
        };

        for command in [
            ViewportCommand::Decorations(!bar),
            ViewportCommand::MinInnerSize(egui::vec2(200.0, 30.0)),
            ViewportCommand::InnerSize(size),
            ViewportCommand::OuterPosition(position),
            ViewportCommand::WindowLevel(level),
        ] {
            ctx.send_viewport_cmd(command);
        }
    }

    fn receive(&mut self, ctx: &egui::Context) {
        let Some(receiver) = &self.running else {
            return;
        };
        let messages: Vec<Message> = receiver.try_iter().collect();
        let mut finished = false;

        for message in messages {
            match message {
                Message::Run(Event::Scenario {
                    index,
                    total,
                    title,
                }) => {
                    self.progress = (index, total);
                    self.status = title.to_owned();
                    self.log.push(format!("[{index}/{total}] {title}"));
                }
                Message::Run(Event::Step(name)) => {
                    self.status = name.clone();
                    self.log.push(format!("    {name}"));
                }
                Message::Run(Event::Result { title, error }) => {
                    let ok = error.is_none();
                    *(if ok {
                        &mut self.passed
                    } else {
                        &mut self.failed
                    }) += 1;
                    self.log.push(
                        error.map_or_else(|| "    PASS".to_owned(), |e| format!("    FAIL: {e}")),
                    );

                    if let Some(entry) =
                        self.scenarios.iter_mut().find(|(s, _, _)| s.title == title)
                    {
                        entry.2 = Some(ok);
                    }
                }
                Message::Run(Event::Done {
                    passed,
                    failed,
                    report,
                }) => {
                    self.status = format!("Finished: {passed} passed, {failed} failed");
                    self.report = Some(report);
                    finished = true;
                }
                Message::Failed(error) => {
                    self.status = "The run could not start".to_owned();
                    self.log.push(error);
                    finished = true;
                }
            }
        }

        if finished {
            let was_compact = self.compact();
            self.running = None;

            if was_compact {
                self.shape(ctx, false);
            }
        }
    }

    fn bar(&mut self, ui: &mut egui::Ui) {
        ui.horizontal_centered(|ui| {
            let stop = egui::Button::new(RichText::new("PARAR").color(Color32::WHITE).strong())
                .fill(Color32::from_rgb(200, 50, 50));

            if ui.add(stop).clicked() {
                self.stop.store(true, Ordering::Relaxed);
                self.status = "Stopping…".to_owned();
            }

            ui.label(format!(
                "{}/{}  ✔ {}  ✘ {}",
                self.progress.0, self.progress.1, self.passed, self.failed
            ));
            ui.add(egui::Label::new(&self.status).truncate());
        });
    }

    fn main_window(&mut self, ui: &mut egui::Ui) {
        let busy = self.running.is_some();
        ui.horizontal(|ui| {
            ui.heading("Stuarty · QA end-to-end");
            ui.with_layout(egui::Layout::right_to_left(egui::Align::Center), |ui| {
                if ui
                    .button(if self.dark { "Light" } else { "Dark" })
                    .clicked()
                {
                    self.dark = !self.dark;
                    ui.ctx().set_theme(if self.dark {
                        egui::Theme::Dark
                    } else {
                        egui::Theme::Light
                    });
                }
            });
        });
        ui.label("The robot uses a throwaway workspace: your own data is never touched.");
        ui.separator();

        ui.add_enabled_ui(!busy, |ui| {
            ui.horizontal(|ui| {
                ui.strong("Screens");

                for (label, on) in [("All", true), ("None", false)] {
                    if ui.button(label).clicked() {
                        for entry in &mut self.scenarios {
                            entry.1 = on;
                        }
                    }
                }
            });
            egui::ScrollArea::vertical()
                .id_salt("screens")
                .max_height(250.0)
                .show(ui, |ui| {
                    egui::Grid::new("grid")
                        .num_columns(2)
                        .spacing([16.0, 2.0])
                        .show(ui, |ui| {
                            for (scenario, on, result) in &mut self.scenarios {
                                ui.checkbox(on, scenario.screen)
                                    .on_hover_text(scenario.title);
                                match result {
                                    Some(true) => {
                                        ui.colored_label(Color32::from_rgb(60, 180, 120), "PASS")
                                    }
                                    Some(false) => {
                                        ui.colored_label(Color32::from_rgb(230, 80, 80), "FAIL")
                                    }
                                    None => ui.weak(scenario.title),
                                };
                                ui.end_row();
                            }
                        });
                });
            ui.separator();
            ui.checkbox(
                &mut self.real_mouse,
                "Use the real mouse and keyboard (do not touch the computer while it runs)",
            );
            ui.checkbox(&mut self.slow, "Slow enough to follow");
            ui.checkbox(&mut self.keep_open, "Leave the app open at the end");
        });
        ui.separator();
        ui.horizontal(|ui| {
            if busy {
                if ui.button("PARAR").clicked() {
                    self.stop.store(true, Ordering::Relaxed);
                }
            } else if ui
                .add_sized(
                    [140.0, 30.0],
                    egui::Button::new(RichText::new("EXECUTAR").strong()),
                )
                .clicked()
            {
                self.start(ui.ctx());
            }

            if let Some(report) = &self.report
                && ui.button("Open the report").clicked()
                && let Err(error) = std::process::Command::new("explorer").arg(report).spawn()
            {
                self.log.push(format!("could not open the report: {error}"));
            }

            ui.label(format!("✔ {}  ✘ {}", self.passed, self.failed));
        });
        let done = if self.progress.1 == 0 {
            0.0
        } else {
            (self.passed + self.failed) as f32 / self.progress.1 as f32
        };
        ui.add(egui::ProgressBar::new(done).text(&self.status));
        ui.weak("Stop at any time: PARAR, Ctrl+Shift+F, or the mouse in the top-left corner of the screen.");
        egui::ScrollArea::vertical()
            .id_salt("log")
            .stick_to_bottom(true)
            .auto_shrink(false)
            .show(ui, |ui| {
                for line in &self.log {
                    ui.monospace(line);
                }
            });
    }
}

impl eframe::App for App {
    fn ui(&mut self, ui: &mut egui::Ui, _: &mut eframe::Frame) {
        let ctx = ui.ctx().clone();
        self.receive(&ctx);
        egui::CentralPanel::default().show(ui, |ui| {
            if self.compact() {
                self.bar(ui)
            } else {
                self.main_window(ui)
            }
        });
    }
}

/// The fonts of Windows: none is shipped with the robot.
fn fonts(ctx: &egui::Context) -> Result<()> {
    let mut fonts = egui::FontDefinitions::empty();

    for (name, file, family) in [
        ("ui", "segoeui.ttf", FontFamily::Proportional),
        ("mono", "consola.ttf", FontFamily::Monospace),
    ] {
        let bytes = std::fs::read(format!(r"C:\Windows\Fonts\{file}"))?;
        fonts
            .font_data
            .insert(name.to_owned(), Arc::new(FontData::from_owned(bytes)));
        fonts
            .families
            .entry(family)
            .or_default()
            .push(name.to_owned());
    }

    // Segoe Symbol carries the check marks the two others lack.
    if let Ok(bytes) = std::fs::read(r"C:\Windows\Fonts\seguisym.ttf") {
        fonts
            .font_data
            .insert("symbols".to_owned(), Arc::new(FontData::from_owned(bytes)));

        for family in fonts.families.values_mut() {
            family.push("symbols".to_owned());
        }
    }

    ctx.set_fonts(fonts);

    Ok(())
}

pub fn run(repo: PathBuf) -> Result<()> {
    let options = eframe::NativeOptions {
        viewport: egui::ViewportBuilder::default()
            .with_inner_size(SIZE)
            .with_position([320.0, 0.0]),
        ..eframe::NativeOptions::default()
    };

    eframe::run_native(
        "Stuarty QA",
        options,
        Box::new(move |creation| {
            fonts(&creation.egui_ctx)?;
            creation.egui_ctx.set_theme(egui::Theme::Dark);
            Ok(Box::new(App::new(repo)))
        }),
    )
    .map_err(|error| anyhow!("the window did not open: {error}"))
}
