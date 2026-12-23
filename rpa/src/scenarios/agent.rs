//! Skills, Prompts, Agents, Memory and the chat.

use std::time::Duration;

use anyhow::{Result, bail};

use super::Scenario;
use crate::driver::{button, field};
use crate::runner::Context;

pub const SCENARIOS: &[Scenario] = &[
    Scenario {
        id: "skills",
        screen: "Skills & Prompts",
        title: "Agent Studio: write a skill and a prompt, see the agents",
        run: skills,
    },
    Scenario {
        id: "memory",
        screen: "Memory",
        title: "Memory: write, find and delete a note",
        run: memory,
    },
    Scenario {
        id: "chat",
        screen: "Agent Chat",
        title: "Agent chat: open the dock and close it",
        run: chat,
    },
];

fn skills(c: &mut Context) -> Result<()> {
    c.step("Open the agent studio", |c| {
        c.nav("Skills & Prompts")?;
        c.see(&button("Lint"))
    })?;
    c.step("Write a new skill", |c| {
        c.click(&button("New"))?;
        c.fill("lower-case-with-dashes", "robot-skill")?;
        c.fill(
            "What it does and when to use it",
            "A skill the robot wrote to test the editor.",
        )?;
        c.ui.replace(
            &field("The text the agent reads"),
            400,
            "# Robot skill\n\nCheck every screen.",
        )?;
        c.click(&button("Save file").containing())
            .or_else(|_| c.click(&button("Create").containing()))?;
        c.saved(&["skill:list"], "robot-skill")
    })?;
    c.step("Lint it", |c| {
        c.click(&button("Lint"))?;
        c.ui.pause(Duration::from_secs(2))
    })?;
    c.step("Write a new prompt", |c| {
        c.click(&button("Prompts"))?;
        c.click(&button("New"))?;
        c.fill("lower-case-with-dashes", "robot-prompt")?;
        c.fill(
            "What it does and when to use it",
            "A prompt the robot wrote.",
        )?;
        c.fill(
            "The text the agent reads",
            "Write one hook about {{topic}}.",
        )?;
        c.click(&button("Save file").containing())
            .or_else(|_| c.click(&button("Create").containing()))?;
        c.saved(&["prompt:list"], "robot-prompt")
    })?;
    c.step("See the agents this computer can host", |c| {
        c.click(&button("Agents").right_of(230))?;
        // "Add" is enabled only for an agent that is installed, so look for it without waiting for that.
        c.ui.pause(Duration::from_secs(2))?;

        if !c.ui.has(&button("Add").right_of(900)) {
            bail!("no agent is offered");
        }

        Ok(())
    })
}

fn memory(c: &mut Context) -> Result<()> {
    c.step("Open the memory", |c| {
        c.nav("Memory")?;
        c.see(&button("Save note"))
    })?;
    c.step("Write a note", |c| {
        c.click(&button("New"))?;
        c.fill(
            "One line that says the fact",
            "The robot prefers short captions.",
        )?;
        c.fill(
            "What was learned, and from what",
            "Learned while testing the memory screen.",
        )?;
        c.click(&button("Save note"))?;
        c.saved(&["memory:list"], "short captions")
    })?;
    c.step("Find and open it", |c| {
        c.fill("Filter notes…", "short captions")?;
        c.click(&button("The robot prefers short captions.").right_of(230))
    })?;
    c.step("Delete it", |c| {
        c.click(&button("Delete").right_of(600))?;
        c.ui.pause(Duration::from_secs(1))?;

        // A popover asks again, with a second "Delete" below the first.
        c.click(&button("Delete").right_of(230).nth(1))?;

        c.removed(&["memory:list"], "short captions")
    })
}

fn chat(c: &mut Context) -> Result<()> {
    c.step("Open the chat from the title bar", |c| {
        c.nav("Home")?;
        c.click(&button("Chat"))?;
        c.see(&field("Ask the agent to edit, caption or prepare a post…"))
    })?;
    c.step("Type a message", |c| {
        c.fill(
            "Ask the agent to edit, caption or prepare a post…",
            "Hello from the robot",
        )
    })?;
    c.step("Close the chat", |c| {
        c.click(&button("Close the chat"))?;
        c.ui.wait_gone(&field("Ask the agent to edit, caption or prepare a post…"))
    })
}
