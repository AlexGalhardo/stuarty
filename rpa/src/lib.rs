//! End-to-end QA robot for the Stuarty desktop app. Windows only.

#![cfg(windows)]

pub mod driver;
pub mod gui;
pub mod inspect;
pub mod report;
pub mod runner;
pub mod sandbox;
pub mod scenarios;
pub mod seed;
pub mod win32;
