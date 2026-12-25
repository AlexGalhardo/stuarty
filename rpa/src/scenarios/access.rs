use std::time::Duration;

use anyhow::{Result, bail};

use super::{SIGN_UP, Scenario};
use crate::driver::{any, button, field, role};
use crate::runner::Context;
use crate::sandbox::EMAIL;
use crate::totp;

pub const SCENARIOS: &[Scenario] = &[
    Scenario {
        id: SIGN_UP,
        screen: "Create account",
        title: "Create the account and keep the backup codes",
        run: sign_up,
    },
    Scenario {
        id: "sign-in",
        screen: "Sign in",
        title: "Lock, refuse a wrong password and sign in",
        run: lock_and_sign_in,
    },
    Scenario {
        id: "recover",
        screen: "Recover",
        title: "Recover the password with a backup code",
        run: recover,
    },
    Scenario {
        id: "account",
        screen: "Account",
        title: "Rename the account, renew the codes and change the password",
        run: account,
    },
];

fn sign_up(c: &mut Context) -> Result<()> {
    let (username, password) = (c.username.clone(), c.password.clone());
    c.step(
        "Toggle theme and switch between Create Account and Sign In",
        |c| {
            c.see(&button("Create account"))?;
            c.click(&button("Paper Light"))?;
            if !c.ui.has(&button("Ink Dark")) {
                c.click(&button("Paper Light"))?;
            }
            c.see(&button("Ink Dark"))?;
            c.click(&button("Ink Dark"))?;
            c.see(&button("Paper Light"))?;
            c.click(&role("Hyperlink", "Already have an account? Sign in"))?;
            c.see(&button("Sign in"))?;
            c.click(&role("Hyperlink", "Create a local account"))?;
            c.see(&button("Create account"))
        },
    )?;
    c.step("Fill in the new account", |c| {
        c.fill("Username", &username)?;
        c.fill("Email", EMAIL)?;
        c.fill("Password", &password)?;
        c.fill("Password again", &password)
    })?;
    c.step("Create it and receive the backup codes", |c| {
        c.click(&button("Create account"))?;
        c.see(&button("Copy all"))
    })?;
    c.step("Copy the codes", |c| {
        c.click(&button("Copy all"))?;
        c.ui.pause(Duration::from_secs(1))?;
        c.backup_codes = c
            .clipboard()?
            .split_whitespace()
            .filter(|word| word.len() == 23 && word.matches('-').count() == 3)
            .map(str::to_owned)
            .collect();

        if c.backup_codes.len() != 5 {
            bail!(
                "expected 5 codes on the clipboard, found {}",
                c.backup_codes.len()
            );
        }

        Ok(())
    })?;
    c.step(
        "Say the codes are safe and enter the studio directly",
        |c| {
            c.tick("I saved these codes somewhere safe")?;
            c.click(&button("Continue to studio"))?;
            c.signed_in()
        },
    )
}

fn lock(c: &mut Context) -> Result<()> {
    c.nav("Account")?;
    c.click(&button("Session & Lock"))?;
    c.click(&button("Sign out and lock"))?;
    c.see(&button("Sign in"))
}

fn lock_and_sign_in(c: &mut Context) -> Result<()> {
    c.step("Sign out from the account screen", lock)?;
    c.step("A wrong password keeps the studio locked", |c| {
        c.fill("Password", "Wrong-Password-1!")?;
        c.click(&button("Sign in"))?;
        c.ui.pause(Duration::from_secs(3))?;

        if c.ui.has(&button("Home").in_sidebar()) {
            bail!("a wrong password opened the studio");
        }

        c.see(&button("Sign in"))
    })?;
    c.step("The right password opens it", |c| {
        let password = c.password.clone();
        c.ui.replace(&field("Password"), 40, &password)?;
        c.click(&button("Sign in"))?;
        c.see(&button("Home").in_sidebar())
    })
}

fn recover(c: &mut Context) -> Result<()> {
    c.step("Lock and open the recovery", |c| {
        lock(c)?;
        c.click(&role("Hyperlink", "I forgot my password"))?;
        c.see(&button("Set new password"))
    })?;
    c.step("Set a new password with a backup code", |c| {
        let Some(code) = c.backup_codes.first().cloned() else {
            bail!("no backup code was kept")
        };
        let password = "Recovered-Pass-2!";
        c.fill("XXXXX-XXXXX-XXXXX-XXXXX", &code)?;
        c.fill("Password", password)?;
        c.fill("Password again", password)?;
        c.click(&button("Set new password"))?;
        c.password = password.to_owned();
        c.ui.wait_gone(&button("Set new password"))
    })?;
    c.step("Sign in with the new password", |c| {
        c.ui.pause(Duration::from_secs(2))?;

        if c.ui.has(&button("Sign in")) {
            return c.sign_in();
        }

        c.see(&button("Home").in_sidebar())
    })
}

fn account(c: &mut Context) -> Result<()> {
    c.step("Open the account", |c| {
        c.nav("Account")?;
        c.see(&button("Profile & Password"))?;
        c.see(&button("Change username"))
    })?;
    c.step("Enable TOTP 2FA, verify on Sign-In and disable it", |c| {
        c.click(&button("Two-Factor (2FA)"))?;
        c.click(&button("Enable two-factor"))?;
        c.see(&button("Copy key"))?;
        c.click(&button("Copy key"))?;
        c.ui.pause(Duration::from_secs(1))?;
        let secret = c.clipboard()?.trim().to_owned();
        if secret.len() < 16 {
            bail!("expected Base32 TOTP secret on clipboard, got {secret:?}");
        }
        let code = totp::current_code(&secret, 0)?;
        c.fill("123456", &code)?;
        c.click(&button("Confirm & enable"))?;
        c.see(&button("Disable two-factor"))?;

        // Sign out and verify the Two-Factor screen + Back + TOTP sign-in.
        c.click(&button("Session & Lock"))?;
        c.click(&button("Sign out and lock"))?;
        c.see(&button("Sign in"))?;
        let (username, password) = (c.username.clone(), c.password.clone());
        c.ui.replace(&field("Username or email"), 40, &username)?;
        c.ui.fill(&field("Password"), &password)?;
        c.click(&button("Sign in"))?;
        c.see(&button("Verify & open"))?;
        c.click(&role("Hyperlink", "Back to sign in"))?;
        c.see(&button("Sign in"))?;

        c.click(&button("Sign in"))?;
        c.see(&button("Verify & open"))?;
        let login_code = totp::current_code(&secret, 0)?;
        c.fill("123456", &login_code)?;
        c.click(&button("Verify & open"))?;
        c.see(&button("Home").in_sidebar())?;

        // Return to Account -> Two-Factor (2FA) and disable TOTP with password.
        c.nav("Account")?;
        c.click(&button("Two-Factor (2FA)"))?;
        c.see(&button("Disable two-factor"))?;
        c.fill("Password to disable 2FA", &password)?;
        c.click(&button("Disable two-factor"))?;
        c.see(&button("Enable two-factor"))
    })?;
    c.step("Change the username", |c| {
        let password = c.password.clone();
        c.click(&button("Profile & Password"))?;
        c.ui.replace(&field("Username"), 20, "inspector")?;
        c.ui.fill(&field("Current password for username"), &password)?;
        c.click(&button("Change username"))?;
        c.username = "inspector".to_owned();
        c.ui.pause(Duration::from_secs(3))
    })?;
    c.step("Generate new backup codes", |c| {
        let password = c.password.clone();
        c.click(&button("Backup codes"))?;
        c.ui.fill(&field("Current password for backup codes"), &password)?;
        c.click(&button("Generate 5 new codes"))?;
        c.see(&any("Copy all"))?;
        c.press(crate::driver::Press::Escape)
    })?;
    c.step("Change the password", |c| {
        c.nav("Home")?;
        c.nav("Account")?;
        c.click(&button("Profile & Password"))?;
        let (old, new) = (c.password.clone(), "Changed-Pass-3!");
        c.ui.fill(&field("Current password for new password"), &old)?;
        c.fill("New password", new)?;
        c.fill("New password again", new)?;
        c.click(&button("Change password"))?;
        c.password = new.to_owned();
        c.ui.pause(Duration::from_secs(3))
    })?;
    c.step("The new name and password open the studio", |c| {
        if !c.ui.has(&button("Sign in")) {
            lock(c)?;
        }

        c.sign_in()
    })
}
