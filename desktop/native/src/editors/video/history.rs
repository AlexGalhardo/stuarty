//! Video Editor History, Checkpoints, Diff and Revert view-model helpers.

use crate::json::Value;

#[derive(Clone, Debug, PartialEq, Eq)]
pub struct RevisionRow {
    pub revision: i64,
    pub kind: String,
    pub actor: String,
    pub summary: String,
}

#[derive(Clone, Debug, PartialEq, Eq)]
pub struct CheckpointRow {
    pub name: String,
    pub revision: i64,
    pub note: String,
}

pub fn parse_revisions(body: &Value) -> Vec<RevisionRow> {
    body.get("entries")
        .and_then(Value::as_array)
        .map(|arr| {
            arr.iter()
                .map(|e| RevisionRow {
                    revision: e.i64_field("revision"),
                    kind: e.str_field("kind"),
                    actor: e.str_field("actor"),
                    summary: e.str_field("summary"),
                })
                .collect()
        })
        .unwrap_or_default()
}

pub fn parse_checkpoints(body: &Value) -> Vec<CheckpointRow> {
    body.get("checkpoints")
        .and_then(Value::as_array)
        .map(|arr| {
            arr.iter()
                .map(|c| CheckpointRow {
                    name: c.str_field("name"),
                    revision: c.i64_field("revision"),
                    note: c.str_field("note"),
                })
                .collect()
        })
        .unwrap_or_default()
}

#[cfg(test)]
mod tests {
    use super::*;
    use crate::json;

    #[test]
    fn history_parses_revisions_and_checkpoints_from_bridge_json() {
        let hist = json::parse(
            r#"{"entries":[{"revision":3,"kind":"edit","actor":"local:ui","summary":"clip.split"},{"revision":2,"kind":"edit","actor":"agent","summary":"caption.add"}]}"#,
        )
        .unwrap();
        let rows = parse_revisions(&hist);
        assert_eq!(rows.len(), 2);
        assert_eq!(rows[0].revision, 3);
        assert_eq!(rows[1].actor, "agent");

        let cps = json::parse(
            r#"{"checkpoints":[{"name":"rough-cut","revision":3,"note":"Before color grade"}]}"#,
        )
        .unwrap();
        let parsed = parse_checkpoints(&cps);
        assert_eq!(parsed.len(), 1);
        assert_eq!(parsed[0].name, "rough-cut");
    }
}
