//! Turns RPA QA failures into sanitized, fingerprinted GitHub issues ready for agents to solve.

use std::fs;
use std::path::Path;
use std::process::Command;

use anyhow::{Context as _, Result};
use serde::{Deserialize, Serialize};
use serde_json::Value;

use crate::report::ScenarioResult;

pub const REPOSITORY: &str = "AlexGalhardo/stuarty";

#[derive(Debug, Clone, Serialize, Deserialize)]
pub struct IssueDraft {
    pub fingerprint: String,
    pub scenario_id: String,
    pub title: String,
    pub body: String,
    pub labels: Vec<String>,
}

/// Builds deduplicated, sanitized issue drafts for every failing scenario in `results`.
pub fn drafts_from(dir: &Path, results: &[ScenarioResult]) -> Vec<IssueDraft> {
    let server_tail = read_tail(&dir.join("server.log"), 30);
    let app_tail = read_tail(&dir.join("app.log"), 30);

    results
        .iter()
        .filter(|r| !r.passed())
        .map(|r| {
            let error = r.error.as_deref().unwrap_or("unknown failure");
            let clean_err = sanitize(error);
            let fp = fingerprint(r.id, &clean_err);
            let headline: String = clean_err
                .lines()
                .next()
                .unwrap_or("scenario failed")
                .chars()
                .take(72)
                .collect();
            let title = format!("[rpa-qa][{}] {}", r.id, headline);
            let failed_steps: String = r
                .steps
                .iter()
                .map(|s| {
                    let status = if s.error.is_none() { "PASS" } else { "FAIL" };
                    let detail = s
                        .error
                        .as_deref()
                        .map(|e| format!(" — `{}`", sanitize(e).replace('\n', " ")))
                        .unwrap_or_default();
                    format!("- [{status}] {} ({} ms){detail}\n", s.name, s.millis)
                })
                .collect();

            let mut body = format!(
                "<!-- stuarty-rpa-fp:{fp} -->\n## RPA QA Failure: `{}`\n\n**Scenario:** {}\n\n### Error\n\n```text\n{clean_err}\n```\n\n### Steps\n\n{failed_steps}\n",
                r.id, r.title
            );

            if !app_tail.is_empty() {
                body.push_str(&format!(
                    "### Desktop app log tail\n\n```text\n{}\n```\n\n",
                    sanitize(&app_tail)
                ));
            }
            if !server_tail.is_empty() {
                body.push_str(&format!(
                    "### Server log tail\n\n```text\n{}\n```\n\n",
                    sanitize(&server_tail)
                ));
            }

            body.push_str(&format!(
                "## Task for the agent fixing this\n\n1. Reproduce with `.\\rpa\\run.ps1 run --background --only {}`.\n2. Fix the root cause in `desktop/app/`, `service/`, `core/`, or `rpa/`.\n3. Add a regression test and re-run the RPA scenario.\n\n_Fingerprint `{fp}`. Filed by `stuarty-rpa`; local paths and user names are redacted._\n",
                r.id
            ));

            IssueDraft {
                fingerprint: fp,
                scenario_id: r.id.to_owned(),
                title,
                body,
                labels: vec![
                    "rpa-qa".to_owned(),
                    "diagnostic".to_owned(),
                    "auto-report".to_owned(),
                ],
            }
        })
        .collect()
}

/// Saves `issues.json` inside `dir`.
pub fn save_drafts(dir: &Path, drafts: &[IssueDraft]) -> Result<()> {
    fs::write(
        dir.join("issues.json"),
        serde_json::to_string_pretty(drafts)?,
    )?;
    Ok(())
}

/// Opens (or comments on an existing open) GitHub issue via `gh` CLI for each draft.
pub fn file_drafts(drafts: &[IssueDraft]) -> Result<Vec<String>> {
    let mut outcomes = Vec::new();
    for draft in drafts {
        let marker = format!("stuarty-rpa-fp:{}", draft.fingerprint);
        let existing = Command::new("gh")
            .args([
                "issue",
                "list",
                "--repo",
                REPOSITORY,
                "--state",
                "open",
                "--search",
                &format!("\"{marker}\" in:body"),
                "--json",
                "number,url",
                "--limit",
                "1",
            ])
            .output()
            .context("could not run `gh` CLI")?;

        if existing.status.success()
            && let Ok(items) = serde_json::from_slice::<Vec<Value>>(&existing.stdout)
            && let Some(first) = items.first()
            && let Some(number) = first.get("number").and_then(Value::as_u64)
        {
            let url = first
                .get("url")
                .and_then(Value::as_str)
                .unwrap_or_default()
                .to_owned();
            let _ = Command::new("gh")
                .args([
                    "issue",
                    "comment",
                    &number.to_string(),
                    "--repo",
                    REPOSITORY,
                    "--body",
                    &format!("Reproduced in a new RPA QA run:\n\n{}", draft.body),
                ])
                .output();
            outcomes.push(format!("commented #{number} ({url})"));
            continue;
        }

        let mut cmd = Command::new("gh");
        cmd.args([
            "issue",
            "create",
            "--repo",
            REPOSITORY,
            "--title",
            &draft.title,
            "--body",
            &draft.body,
        ]);
        for label in &draft.labels {
            cmd.args(["--label", label]);
        }

        let out = cmd.output().context("could not run `gh issue create`")?;
        if out.status.success() {
            outcomes.push(String::from_utf8_lossy(&out.stdout).trim().to_owned());
        } else {
            // Retry without labels in case custom labels are not created on the repo yet.
            let fallback = Command::new("gh")
                .args([
                    "issue",
                    "create",
                    "--repo",
                    REPOSITORY,
                    "--title",
                    &draft.title,
                    "--body",
                    &draft.body,
                ])
                .output()
                .context("could not run fallback `gh issue create`")?;
            if fallback.status.success() {
                outcomes.push(String::from_utf8_lossy(&fallback.stdout).trim().to_owned());
            } else {
                outcomes.push(format!(
                    "failed ({}): {}",
                    draft.scenario_id,
                    String::from_utf8_lossy(&fallback.stderr).trim()
                ));
            }
        }
    }
    Ok(outcomes)
}

fn read_tail(path: &Path, max_lines: usize) -> String {
    let Ok(raw) = fs::read_to_string(path) else {
        return String::new();
    };
    let lines: Vec<&str> = raw.lines().collect();
    let start = lines.len().saturating_sub(max_lines);
    lines[start..].join("\n")
}

fn sanitize(text: &str) -> String {
    let mut out = text.replace("```", "'''");
    for var in ["USERPROFILE", "TEMP", "TMP", "USERNAME"] {
        if let Ok(val) = std::env::var(var)
            && val.len() > 2
        {
            out = out.replace(&val, &format!("<{}>", var.to_ascii_lowercase()));
            out = out.replace(
                &val.replace('\\', "/"),
                &format!("<{}>", var.to_ascii_lowercase()),
            );
        }
    }
    out
}

/// FNV-1a 64-bit stable fingerprint (zero extra crates).
fn fingerprint(scenario_id: &str, clean_error: &str) -> String {
    let mut hash: u64 = 0xcbf2_9ce4_8422_2325;
    for byte in scenario_id
        .bytes()
        .chain(std::iter::once(b'|'))
        .chain(clean_error.lines().next().unwrap_or("").bytes())
    {
        if byte.is_ascii_digit() {
            continue;
        }
        hash ^= u64::from(byte.to_ascii_lowercase());
        hash = hash.wrapping_mul(0x0100_0000_01b3);
    }
    format!("{hash:016x}")
}
