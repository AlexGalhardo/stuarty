//! The result of a run, saved as JSON for tools and as a page for a person.

use std::fmt::Write as _;
use std::fs;
use std::path::{Path, PathBuf};

use anyhow::Result;
use serde::Serialize;

#[derive(Serialize, Clone)]
pub struct StepResult {
    pub name: String,
    pub error: Option<String>,
    pub millis: u128,
}

#[derive(Serialize, Clone)]
pub struct ScenarioResult {
    pub id: &'static str,
    pub title: &'static str,
    pub steps: Vec<StepResult>,
    /// File name of the picture taken when it failed, beside the report.
    pub screenshot: Option<String>,
    pub error: Option<String>,
}

impl ScenarioResult {
    pub fn passed(&self) -> bool {
        self.error.is_none()
    }
}

fn escape(text: &str) -> String {
    text.replace('&', "&amp;")
        .replace('<', "&lt;")
        .replace('>', "&gt;")
}

/// Writes `report.json` and `report.html` in `dir` and returns the page.
pub fn save(dir: &Path, results: &[ScenarioResult]) -> Result<PathBuf> {
    fs::write(
        dir.join("report.json"),
        serde_json::to_string_pretty(results)?,
    )?;
    let passed = results.iter().filter(|r| r.passed()).count();
    let mut page = String::from(
        "<!doctype html><html lang=\"en\"><meta charset=\"utf-8\"><title>Stuarty QA</title><style>body{font:15px system-ui;max-width:900px;margin:32px auto;padding:0 16px;background:#111318;color:#e6e6ea}section{border:1px solid #333;border-radius:8px;padding:12px 16px;margin:12px 0}.ok{color:#4cc38a}.bad{color:#ff6b6b}img{max-width:100%;border:1px solid #444}li{margin:2px 0}</style>",
    );
    let _ = write!(
        page,
        "<h1>Stuarty QA: {passed} of {} scenarios passed</h1>",
        results.len()
    );

    for result in results {
        let (class, mark) = if result.passed() {
            ("ok", "PASS")
        } else {
            ("bad", "FAIL")
        };
        let _ = write!(
            page,
            "<section><h2><span class=\"{class}\">{mark}</span> {}</h2><ol>",
            escape(result.title)
        );

        for step in &result.steps {
            let class = if step.error.is_none() { "ok" } else { "bad" };
            let _ = write!(
                page,
                "<li class=\"{class}\">{} <small>({} ms)</small></li>",
                escape(&step.name),
                step.millis
            );
        }

        page.push_str("</ol>");

        if let Some(error) = &result.error {
            let _ = write!(page, "<p class=\"bad\">{}</p>", escape(error));
        }

        if let Some(picture) = &result.screenshot {
            let _ = write!(
                page,
                "<img src=\"{picture}\" alt=\"The window when the step failed\">"
            );
        }

        page.push_str("</section>");
    }

    let path = dir.join("report.html");
    fs::write(&path, page)?;

    Ok(path)
}
