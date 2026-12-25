//! The result of a run, saved as JSON, Markdown, and HTML, plus sanitized GitHub issue drafts.

use std::collections::BTreeSet;
use std::fmt::Write as _;
use std::fs;
use std::path::{Path, PathBuf};

use anyhow::Result;
use serde::Serialize;

use crate::issues;

#[derive(Serialize, Clone, Default)]
pub struct CoverageSummary {
    pub seen_count: usize,
    pub used_count: usize,
    pub unused_sample: Vec<String>,
}

impl CoverageSummary {
    pub fn from_sets(seen: &BTreeSet<String>, used: &BTreeSet<String>) -> Self {
        let unused_sample: Vec<String> = seen.difference(used).take(40).cloned().collect();
        Self {
            seen_count: seen.len(),
            used_count: used.len(),
            unused_sample,
        }
    }
}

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

/// Writes `report.json`, `report.md`, `report.html`, and `issues.json` in `dir`, returning `report.html`.
pub fn save(dir: &Path, results: &[ScenarioResult], coverage: &CoverageSummary) -> Result<PathBuf> {
    fs::write(
        dir.join("report.json"),
        serde_json::to_string_pretty(&serde_json::json!({
            "coverage": coverage,
            "scenarios": results,
        }))?,
    )?;

    let drafts = issues::drafts_from(dir, results);
    issues::save_drafts(dir, &drafts)?;

    let passed = results.iter().filter(|r| r.passed()).count();
    let failed = results.len() - passed;

    // Write structured Markdown report (Booby-style summary table + coverage + failure details).
    let mut md = format!(
        "# Stuarty Desktop — Human-Like RPA QA Report\n\n- **Scenarios:** {passed}/{} passed ({failed} failed)\n- **Controls exercised:** {} used / {} seen\n- **Issue drafts prepared:** {}\n\n| Scenario | Status | Steps | Time |\n| --- | --- | ---: | ---: |\n",
        results.len(),
        coverage.used_count,
        coverage.seen_count,
        drafts.len(),
    );
    for result in results {
        let total_ms: u128 = result.steps.iter().map(|s| s.millis).sum();
        let status = if result.passed() { "PASS" } else { "FAIL" };
        let _ = writeln!(
            md,
            "| `{}` {} | **{status}** | {} | {total_ms} ms |",
            result.id,
            result.title.replace('|', "/"),
            result.steps.len(),
        );
    }
    if !drafts.is_empty() {
        md.push_str("\n## Failures (ready for GitHub Issues)\n\n");
        for draft in &drafts {
            let _ = writeln!(md, "### {}\n\n{}\n", draft.title, draft.body);
        }
    }
    fs::write(dir.join("report.md"), md)?;

    let mut page = String::from(
        "<!doctype html><html lang=\"en\"><meta charset=\"utf-8\"><title>Stuarty QA</title><style>body{font:15px system-ui;max-width:960px;margin:32px auto;padding:0 16px;background:#111318;color:#e6e6ea}section{border:1px solid #333;border-radius:8px;padding:12px 16px;margin:12px 0}.ok{color:#4cc38a}.bad{color:#ff6b6b}.meta{color:#9aa4b2;font-size:13px}img{max-width:100%;border:1px solid #444}li{margin:2px 0}</style>",
    );
    let _ = write!(
        page,
        "<h1>Stuarty QA: {passed} of {} scenarios passed</h1><p class=\"meta\">Controls used: {} / {} seen · Issue drafts: {}</p>",
        results.len(),
        coverage.used_count,
        coverage.seen_count,
        drafts.len(),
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
