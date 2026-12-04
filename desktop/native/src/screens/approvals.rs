//! Unified Inbox, Approvals queue, Auto-approval Rules and Cost Ceilings (epic 132).

use std::sync::mpsc::Sender;

use slint::{ComponentHandle, ModelRc, SharedString, VecModel};

use crate::{AppWindow, Request, json::Value};

use super::send_rpc;

#[allow(dead_code)]
pub fn daily_budget_explanation(
    portuguese: bool,
    open_reserved_usd: f64,
    spent_usd: f64,
    limit_usd: f64,
) -> String {
    if portuguese {
        format!(
            "Limite diário: ${limit_usd:.2} (gasto: ${spent_usd:.2} + reservado em execuções abertas: ${open_reserved_usd:.2})."
        )
    } else {
        format!(
            "Daily limit: ${limit_usd:.2} (spent: ${spent_usd:.2} + reserved by open budgets: ${open_reserved_usd:.2})."
        )
    }
}

pub fn load(app: &AppWindow, sender: &Sender<Request>) {
    send_rpc(app, sender, "approval.list", Value::object(vec![]));
}

pub fn clear(app: &AppWindow) {
    app.set_approval_items(ModelRc::default());
    app.set_cost_summary_text("".into());
}

pub fn wire(app: &AppWindow, sender: &Sender<Request>) {
    let weak = app.as_weak();
    let send = sender.clone();
    app.on_approval_decide(move |id, approve| {
        if let Some(app) = weak.upgrade() {
            if id.trim().is_empty() {
                return;
            }
            send_rpc(
                &app,
                &send,
                "approval.decide",
                Value::object(vec![
                    ("id", Value::from(id.trim())),
                    (
                        "decision",
                        Value::from(if approve { "approve" } else { "deny" }),
                    ),
                ]),
            );
        }
    });

    let weak = app.as_weak();
    let send = sender.clone();
    app.on_approvals_refresh_costs(move || {
        if let Some(app) = weak.upgrade() {
            send_rpc(&app, &send, "cost.summary", Value::object(vec![]));
        }
    });
}

pub fn apply(app: &AppWindow, sender: &Sender<Request>, method: &str, body: &Value) -> bool {
    match method {
        "approval.list" => {
            let rows = body
                .get("requests")
                .and_then(Value::as_array)
                .map(|arr| {
                    arr.iter()
                        .map(|r| {
                            SharedString::from(format!(
                                "{} · {} · {}",
                                r.str_field("id"),
                                r.str_field("kind"),
                                r.str_field("state")
                            ))
                        })
                        .collect::<Vec<_>>()
                })
                .unwrap_or_default();
            app.set_approval_items(ModelRc::new(VecModel::from(rows)));
            send_rpc(app, sender, "cost.summary", Value::object(vec![]));
            true
        }
        "approval.decide" => {
            send_rpc(app, sender, "approval.list", Value::object(vec![]));
            true
        }
        "cost.summary" | "cost.ceiling_set" => {
            let text = body.str_field("text");
            app.set_cost_summary_text(text.into());
            true
        }
        _ => false,
    }
}

#[cfg(test)]
mod tests {
    use super::*;
    use std::sync::mpsc;

    #[test]
    fn approvals_dispatches_allow_deny_and_explains_daily_open_budget() {
        i_slint_backend_testing::init_no_event_loop();
        let app = AppWindow::new().unwrap();
        let (tx, rx) = mpsc::channel();
        wire(&app, &tx);

        app.invoke_approval_decide("apr_42".into(), true);
        let req = rx.try_recv().unwrap();
        assert_eq!(req.fields[0], "approval.decide");
        let sent = crate::json::parse(&req.fields[1]).unwrap();
        assert_eq!(sent.str_field("id"), "apr_42");
        assert_eq!(sent.str_field("decision"), "approve");

        let en = daily_budget_explanation(false, 1.25, 2.50, 10.0);
        assert!(en.contains("reserved by open budgets"));
        let pt = daily_budget_explanation(true, 1.25, 2.50, 10.0);
        assert!(pt.contains("reservado em execuções abertas"));
    }
}
