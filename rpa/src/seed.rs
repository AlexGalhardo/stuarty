//! Data some screens need before a person can act on them, made with the product CLI. What a person makes by hand is
//! made by the scenarios, through the app.

use std::fs;

use anyhow::{Context as _, Result};
use serde_json::{Value, json};

use crate::sandbox::Sandbox;

pub const VIDEO: &str = "QA video project";
pub const IMAGE: &str = "QA image project";
pub const TEXT: &str = "QA text project";

pub struct Seed {
    pub video: String,
    pub image: String,
    /// The thumbnail document the image editor opens.
    pub document: String,
    pub text: String,
}

fn id(value: &Value, key: &str) -> Result<String> {
    value
        .get(key)
        .and_then(Value::as_str)
        .map(str::to_owned)
        .with_context(|| format!("no {key} in {value}"))
}

fn project(sandbox: &Sandbox, name: &str, kind: &str) -> Result<String> {
    let made = sandbox.cli_json(&[
        "project:create",
        "--name",
        name,
        "--kind",
        kind,
        "--description",
        "A project the QA robot made to test the studio from the first screen to the last one.",
        "--specific",
        "Check every screen of the studio",
        "--measurable",
        "Every step of the report passes",
        "--achievable",
        "The robot has the data it needs",
        "--relevant",
        "A release goes out without broken screens",
        "--time-bound",
        "Done before the end of the week",
        "--due",
        &tomorrow()[..10],
    ])?;

    id(&made, "project_id")
}

/// A video project with a timeline and media, an image with a layer, a text with a post waiting for approval.
pub fn seed(sandbox: &Sandbox) -> Result<Seed> {
    let [clip, tone, picture] = sandbox.media()?;
    let path = |p: &std::path::Path| p.to_string_lossy().into_owned();
    let video = project(sandbox, VIDEO, "video")?;
    sandbox.cli(&[
        "item:add",
        "--project",
        &video,
        "--kind",
        "timeline",
        "--title",
        "Cut",
        "--preset",
        "9:16",
        "--fps",
        "30",
    ])?;
    let imported = sandbox.cli_json(&[
        "media:import",
        &path(&clip),
        &path(&tone),
        &path(&picture),
        "--project",
        &video,
        "--wait",
    ])?;
    let asset = imported["assets"]
        .as_array()
        .and_then(|assets| assets.iter().find(|a| a["name"] == "qa-clip.mp4"))
        .context("the clip was not imported")?;
    let ops = json!({"operations": [
        {"op": "track.add", "args": {"kind": "visual", "name": "Video", "id": "trk_qa00000001"}},
        {"op": "clip.add", "args": {"track_id": "trk_qa00000001", "asset_id": asset["asset_id"], "start": "0s", "source_in": "0s", "duration": "3s", "id": "itm_qa00000001"}},
    ]});
    let ops_file = sandbox.files().join("timeline.json");
    fs::write(&ops_file, ops.to_string())?;
    sandbox.cli(&["edit", "--project", &video, "--ops", &path(&ops_file)])?;

    let image = project(sandbox, IMAGE, "image")?;
    let thumbnail = sandbox.cli_json(&[
        "image:import",
        "--path",
        &path(&picture),
        "--preset",
        "video_thumbnail",
        "--name",
        "QA thumbnail",
    ])?;
    let document = id(&thumbnail, "image_id")
        .or_else(|_| id(&thumbnail, "id"))
        .or_else(|_| id(&thumbnail["image"], "id"))?;

    let text = project(sandbox, TEXT, "text")?;
    let post = sandbox.files().join("post.md");
    fs::write(
        &post,
        "---\ntitle: QA post\nslug: qa-post\nsummary: A post of the QA robot.\nlanguage: en\n---\nThe robot wrote this post to test approvals and publishing.\n",
    )?;
    let item = sandbox.cli_json(&[
        "text:write",
        "--project",
        &text,
        "--title",
        "QA post",
        "--kind",
        "post",
        "--text",
        &path(&post),
    ])?;
    let blog = sandbox.files().join("blog");
    fs::create_dir_all(&blog)?;
    let secret = sandbox.files().join("blog.json");
    fs::write(
        &secret,
        json!({"folder": path(&blog).replace('\\', "/"), "template": "hugo"}).to_string(),
    )?;
    let connection = sandbox.cli_json(&[
        "connection:add",
        "--kind",
        "blog_files",
        "--label",
        "QA blog folder",
        "--endpoint",
        "http://localhost",
        "--accepts",
        "text,image,metadata",
        "--secret-file",
        &path(&secret),
    ])?;
    let item = id(&item["item"], "id")?;
    let tomorrow = tomorrow();
    let connection_id = id(&connection, "id")?;
    let publication = sandbox.cli_json(&[
        "publication:create",
        "--project",
        &text,
        "--title",
        "QA post",
        "--post",
        &item,
        "--connection",
        &connection_id,
        "--at",
        &tomorrow,
        "--zone",
        "UTC",
        "--visibility",
        "public",
    ])?;
    sandbox.cli(&["publication:schedule", &id(&publication, "id")?])?;
    // A second request, so that one can be rejected and another approved.
    let second = sandbox.cli_json(&[
        "publication:create",
        "--project",
        &text,
        "--title",
        "QA second post",
        "--post",
        &item,
        "--connection",
        &connection_id,
        "--at",
        &tomorrow,
        "--zone",
        "UTC",
        "--visibility",
        "public",
    ])?;
    sandbox.cli(&["publication:schedule", &id(&second, "id")?])?;
    let script = sandbox.files().join("script.md");
    fs::write(
        &script,
        "Hook: the robot reads this script.\n\nClose: every screen was tested.\n",
    )?;
    sandbox.cli(&[
        "text:write",
        "--project",
        &video,
        "--title",
        "QA script",
        "--kind",
        "script",
        "--text",
        &path(&script),
    ])?;
    sandbox.cli(&[
        "memory:write",
        "--description",
        "The QA robot films by the window.",
        "--body",
        "A note the robot made to test the memory screen.",
        "--tag",
        "qa",
    ])?;

    Ok(Seed {
        video,
        image,
        document,
        text,
    })
}

/// Tomorrow at nine, UTC, as `YYYY-MM-DDT09:00`.
pub fn tomorrow() -> String {
    let seconds = std::time::SystemTime::now()
        .duration_since(std::time::UNIX_EPOCH)
        .map_or(0, |d| d.as_secs());
    let (year, month, day) = civil((seconds / 86_400 + 1) as i64);

    format!("{year:04}-{month:02}-{day:02}T09:00")
}

/// The calendar date of a count of days since 1970-01-01.
pub fn civil(days: i64) -> (i64, i64, i64) {
    let z = days + 719_468;
    let era = z.div_euclid(146_097);
    let doe = z.rem_euclid(146_097);
    let yoe = (doe - doe / 1460 + doe / 36_524 - doe / 146_096) / 365;
    let doy = doe - (365 * yoe + yoe / 4 - yoe / 100);
    let mp = (5 * doy + 2) / 153;
    let day = doy - (153 * mp + 2) / 5 + 1;
    let month = if mp < 10 { mp + 3 } else { mp - 9 };

    (yoe + era * 400 + i64::from(month <= 2), month, day)
}

#[cfg(test)]
mod tests {
    use super::civil;

    #[test]
    fn dates_from_the_epoch() {
        assert_eq!(civil(0), (1970, 1, 1));
        assert_eq!(civil(20_810), (2026, 12, 23));
        assert_eq!(civil(11_016), (2000, 2, 29));
    }
}
