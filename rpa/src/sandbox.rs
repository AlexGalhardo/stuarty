//! The throwaway world of a run: its own workspace, vault key and server, never `~/.stuarty`.

use std::fs;
use std::net::{SocketAddr, TcpListener, TcpStream};
use std::os::windows::process::CommandExt as _;
use std::path::{Path, PathBuf};
use std::process::{Child, Command, Stdio};
use std::thread::sleep;
use std::time::{Duration, Instant, SystemTime, UNIX_EPOCH};

use anyhow::{Context as _, Result, bail};
use serde_json::Value;

use crate::win32;

const CREATE_NO_WINDOW: u32 = 0x0800_0000;

/// The account every run creates through the UI of the app.
pub const USERNAME: &str = "quality";
pub const EMAIL: &str = "quality@example.test";
pub const PASSWORD: &str = "Qa-Robot-2026!";

pub struct Binaries {
    pub server: PathBuf,
    pub app: PathBuf,
}

impl Binaries {
    /// The files `run.ps1` builds, below the repository root.
    pub fn of(repo: &Path) -> Result<Self> {
        let binaries = Self {
            server: repo.join("rpa/target/bin/stuarty.exe"),
            app: repo.join("desktop/app/target/debug/stuarty-desktop.exe"),
        };

        for path in [&binaries.server, &binaries.app] {
            if !path.is_file() {
                bail!("{} is missing: build with rpa/run.ps1", path.display());
            }
        }

        Ok(binaries)
    }
}

pub struct Sandbox {
    pub dir: PathBuf,
    binaries: Binaries,
    address: SocketAddr,
    server: Option<Child>,
    app: Option<Child>,
}

impl Sandbox {
    pub fn start(binaries: Binaries) -> Result<Self> {
        let stamp = SystemTime::now().duration_since(UNIX_EPOCH)?.as_secs();
        let dir = std::env::temp_dir()
            .join("stuarty-rpa")
            .join(stamp.to_string());
        fs::create_dir_all(dir.join("workspace"))?;
        fs::create_dir_all(dir.join("files"))?;
        // A port the system says is free.
        let address = TcpListener::bind("127.0.0.1:0")?.local_addr()?;
        let mut sandbox = Self {
            dir,
            binaries,
            address,
            server: None,
            app: None,
        };
        let mut command = sandbox.command(&sandbox.binaries.server);
        let server = command
            .arg("serve")
            .stdout(Stdio::null())
            .stderr(fs::File::create(sandbox.dir.join("server.log"))?)
            .spawn()
            .context("the server did not start")?;
        sandbox.server = Some(server);
        let end = Instant::now() + Duration::from_secs(90);

        while TcpStream::connect_timeout(&address, Duration::from_millis(300)).is_err()
            || !sandbox.workspace().join("runtime.json").is_file()
        {
            if Instant::now() > end {
                bail!(
                    "the server did not answer; see {}",
                    sandbox.dir.join("server.log").display()
                );
            }

            sleep(Duration::from_millis(300));
        }

        Ok(sandbox)
    }

    pub fn workspace(&self) -> PathBuf {
        self.dir.join("workspace")
    }

    pub fn files(&self) -> PathBuf {
        self.dir.join("files")
    }

    /// A command that only ever sees this run: every `STUARTY_*` of the caller is dropped.
    fn command(&self, program: &Path) -> Command {
        let mut command = Command::new(program);

        for (name, _) in std::env::vars_os() {
            let upper = name.to_string_lossy().to_uppercase();

            if (upper.starts_with("STUARTY_") && !upper.starts_with("STUARTY_FF"))
                || upper.starts_with("VUKEM_VIDEO_")
            {
                command.env_remove(&name);
            }
        }

        command
            .env("STUARTY_HOME", self.workspace())
            .env("STUARTY_ADDR", self.address.to_string())
            .env("STUARTY_MASTER_KEY_FILE", self.dir.join("master.key"))
            .env("STUARTY_MIN_FREE_BYTES", "1")
            .env("STUARTY_NO_BROWSER", "1")
            .env("STUARTY_BIN", &self.binaries.server)
            .stdin(Stdio::null());

        command
    }

    /// Runs a command of the product CLI and returns what it printed.
    pub fn cli(&self, args: &[&str]) -> Result<String> {
        let output = self
            .command(&self.binaries.server)
            .args(args)
            .creation_flags(CREATE_NO_WINDOW)
            .output()?;

        if !output.status.success() {
            bail!(
                "`stuarty {}` failed: {}",
                args.join(" "),
                format!(
                    "{}{}",
                    String::from_utf8_lossy(&output.stderr),
                    String::from_utf8_lossy(&output.stdout)
                )
                .trim()
            );
        }

        Ok(String::from_utf8_lossy(&output.stdout).into_owned())
    }

    pub fn cli_json(&self, args: &[&str]) -> Result<Value> {
        let mut args = args.to_vec();
        args.push("--json");
        let text = self.cli(&args)?;

        serde_json::from_str(&text)
            .with_context(|| format!("`stuarty {}` did not print JSON: {text}", args.join(" ")))
    }

    /// A small clip, sound and picture made with FFmpeg: no footage of anyone.
    pub fn media(&self) -> Result<[PathBuf; 3]> {
        let files = self.files();
        let paths = [
            files.join("qa-clip.mp4"),
            files.join("qa-tone.m4a"),
            files.join("qa-picture.png"),
        ];

        if paths.iter().all(|path| path.is_file()) {
            return Ok(paths);
        }

        let recipes: [&[&str]; 3] = [
            &[
                "-f",
                "lavfi",
                "-i",
                "gradients=s=1080x1920:d=4:r=30",
                "-f",
                "lavfi",
                "-i",
                "sine=f=220:d=4",
                "-c:v",
                "libopenh264",
                "-pix_fmt",
                "yuv420p",
                "-c:a",
                "aac",
                "-shortest",
            ],
            &["-f", "lavfi", "-i", "sine=f=330:d=8", "-c:a", "aac"],
            &[
                "-f",
                "lavfi",
                "-i",
                "gradients=s=1280x720:speed=0",
                "-frames:v",
                "1",
            ],
        ];

        for (recipe, path) in recipes.iter().zip(&paths) {
            self.ffmpeg(recipe, path)?;
        }

        Ok(paths)
    }

    /// A picture no other file of the run has the content of.
    pub fn new_picture(&self, name: &str) -> Result<PathBuf> {
        let path = self.files().join(name);
        self.ffmpeg(
            &[
                "-f",
                "lavfi",
                "-i",
                "color=c=0x14233F:s=640x360",
                "-frames:v",
                "1",
            ],
            &path,
        )?;

        Ok(path)
    }

    fn ffmpeg(&self, recipe: &[&str], path: &Path) -> Result<()> {
        let ffmpeg = std::env::var_os("STUARTY_FFMPEG").unwrap_or_else(|| "ffmpeg".into());
        let status = Command::new(&ffmpeg)
            .args(["-v", "error", "-y"])
            .args(recipe)
            .arg(path)
            .creation_flags(CREATE_NO_WINDOW)
            .status()
            .context("FFmpeg is not on PATH")?;

        if !status.success() {
            bail!("FFmpeg did not make {}", path.display());
        }

        Ok(())
    }

    /// Opens the app and returns its window. `args` and `vars` are for `inspect`.
    pub fn open_app(&mut self, args: &[&str], vars: &[(&str, &str)]) -> Result<isize> {
        self.close_app();
        let mut command = self.command(&self.binaries.app);
        let log = fs::OpenOptions::new()
            .create(true)
            .append(true)
            .open(self.dir.join("app.log"))?;
        command
            .args(args)
            .envs(vars.iter().copied())
            .env("RUST_BACKTRACE", "1")
            .stderr(log);
        let child = command.spawn().context("the app did not start")?;
        let process = child.id();
        self.app = Some(child);
        let end = Instant::now() + Duration::from_secs(60);

        loop {
            if let Some(window) = win32::window_of(process) {
                sleep(Duration::from_secs(2));
                return Ok(window);
            }

            if Instant::now() > end {
                bail!("the app opened no window");
            }

            sleep(Duration::from_millis(200));
        }
    }

    /// Whether the app process is still running: a crash is a failure of its own.
    pub fn app_alive(&mut self) -> bool {
        self.app
            .as_mut()
            .is_some_and(|app| matches!(app.try_wait(), Ok(None)))
    }

    pub fn close_app(&mut self) {
        if let Some(mut app) = self.app.take() {
            // Ending a process that already ended is not an error worth reporting.
            let _ = app.kill();
            let _ = app.wait();
        }
    }

    /// Leaves the app open for the person when the run ends.
    pub fn keep_app(&mut self) {
        self.app = None;
        self.server = None;
    }
}

impl Drop for Sandbox {
    fn drop(&mut self) {
        self.close_app();

        if let Some(mut server) = self.server.take() {
            let _ = server.kill();
            let _ = server.wait();
        }
    }
}
