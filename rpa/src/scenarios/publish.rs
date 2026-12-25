//! Publishing, Approvals, Connections and Webhooks. Nothing leaves the computer: the only destination is a folder.

use std::time::Duration;

use anyhow::Result;

use super::Scenario;
use crate::driver::{Press, any, button, field, role};
use crate::runner::Context;
use crate::seed;

pub const SCENARIOS: &[Scenario] = &[
    Scenario {
        id: "publishing",
        screen: "Publishing",
        title: "Publishing: calendar views, a day note and a new post",
        run: publishing,
    },
    Scenario {
        id: "approvals",
        screen: "Approvals",
        title: "Approvals: reject, approve and set a cost ceiling",
        run: approvals,
    },
    Scenario {
        id: "connections",
        screen: "Connections",
        title: "Connections: open the forms and test the blog folder",
        run: connections,
    },
    Scenario {
        id: "webhooks",
        screen: "Webhooks",
        title: "Webhooks: create one",
        run: webhooks,
    },
];

fn publishing(c: &mut Context) -> Result<()> {
    c.step("Open the calendar", |c| {
        c.nav("Publishing")?;
        c.see(&button("New post"))
    })?;
    c.step("Show day, week, list and month", |c| {
        for view in ["Day", "Week", "List", "Month"] {
            c.click(&button(view))?;
        }

        c.click(&button("Next period"))?;
        c.click(&button("Previous period"))?;
        c.click(&button("Today"))
    })?;
    c.step("Keep a note for the day", |c| {
        c.fill("Note for this day", "Robot day note")?;
        c.click(&button("Save note"))?;
        c.ui.pause(Duration::from_secs(2))
    })?;
    c.step("Draft and schedule a post", |c| {
        c.click(&button("New post"))?;
        c.click(&button("project").containing().right_of(900))?;
        c.click(&role("MenuItem", seed::TEXT))?;
        c.see(&button("Post:").containing())?;

        if !c.ui.has(&button("Post: QA post")) {
            c.click(&button("Post:").containing())?;
            c.click(&role("MenuItem", "QA post"))?;
        }

        c.ui.replace(&field("Title"), 40, "Robot scheduled post")?;
        c.tick("Blog (files) · QA blog folder")?;
        c.ui.replace(&field("YYYY-MM-DD"), 12, &seed::tomorrow()[..10])?;
        c.ui.replace(&field("HH:MM"), 6, "15:30")?;
        c.click(&button("Save and schedule"))?;
        c.saved(&["publication:list"], "Robot scheduled post")
    })?;
    c.step("Open and close the weekly slots", |c| {
        c.click(&button("Weekly slots"))?;
        c.see(&button("Add slot"))?;
        c.click(&button("Close").right_of(900).on_screen())
    })
}

fn approvals(c: &mut Context) -> Result<()> {
    c.step("Open the queue", |c| {
        c.nav("Approvals")?;
        c.see(&button("Approve"))
    })?;
    c.step("Reject a request with a reason", |c| {
        c.click(&button("Reject"))?;
        c.fill("Why (optional)", "Rejected by the robot")?;
        c.click(&button("Reject request"))?;
        c.saved(
            &["approval:list", "--state", "rejected"],
            "Rejected by the robot",
        )
    })?;
    c.step("Approve the next one", |c| {
        c.click(&button("Approve"))?;
        c.ui.pause(Duration::from_secs(2))?;

        if c.ui.has(&button("Approve request")) {
            c.click(&button("Approve request"))?;
        }

        c.ui.pause(Duration::from_secs(2))
    })?;
    c.step("Show everything that was decided", |c| {
        c.click(&button("Everything"))?;
        c.click(&button("Waiting"))
    })?;
    c.step("Set a daily cost ceiling", |c| {
        c.click(&button("Set cost ceilings"))?;
        c.fill("No daily limit", "5")?;
        c.click(&button("Save ceiling"))?;
        c.see(&button("Add rule"))
    })?;
    c.step("Open and cancel a new rule", |c| {
        c.click(&button("Add rule"))?;
        c.click(&button("Cancel"))?;
        c.ui.wait_gone(&button("Save rule"))
    })
}

fn connections(c: &mut Context) -> Result<()> {
    c.step("Open Connections", |c| {
        c.nav("Connections")?;
        c.see(&button("Add connection"))
    })?;
    c.step("Walk the four kinds of connection and close", |c| {
        c.click(&button("Add connection"))?;

        for kind in ["AI sign-in", "Social", "Blog", "AI key"] {
            c.click(&button(kind))?;
        }

        c.click(&button("Close").right_of(900).on_screen())?;
        c.ui.wait_gone(&button("Connect"))
    })?;
    c.step("Test the blog folder", |c| {
        c.click(&button("Blog & other").containing())?;
        c.click(&button("Test"))?;
        c.ui.pause(Duration::from_secs(3))?;
        c.see(&button("Remove"))
    })?;
    c.step("Open Approvals from here", |c| {
        c.click(&button("Approvals & ceilings"))?;
        c.see(&button("Everything"))
    })
}

fn webhooks(c: &mut Context) -> Result<()> {
    c.step("Open Webhooks", |c| {
        c.nav("Webhooks")?;
        c.see(&button("New webhook"))
    })?;
    c.step("Create a webhook to this computer", |c| {
        c.click(&button("New webhook"))?;
        c.fill("Discord publications", "Robot hook")?;
        c.fill(
            "https://example.com/hooks/stuarty",
            "http://127.0.0.1:9/robot",
        )?;
        c.tick("export.ready")?;
        c.click(&button("Create webhook"))?;
        c.saved(&["webhook:list"], "Robot hook")
    })?;
    c.step("Open it from the list", |c| {
        c.press(Press::Escape)?;
        c.nav("Home")?;
        c.nav("Webhooks")?;
        c.click(&any("Robot hook").right_of(230))?;
        c.see(&role("", "Webhook enabled"))
    })
}
