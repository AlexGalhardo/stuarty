use std::{
    io::{self, Read, Write},
    path::PathBuf,
    process::{Child, ChildStdin, ChildStdout, Command, Stdio},
};

const MAX_FRAME: usize = 4 << 20;
const MAX_FIELDS: usize = 64;

pub struct Bridge {
    child: Child,
    input: Option<ChildStdin>,
    output: ChildStdout,
}

impl Bridge {
    pub fn start() -> io::Result<Self> {
        let executable = std::env::current_exe()?;
        let name = format!("stuarty-nativebridge{}", std::env::consts::EXE_SUFFIX);
        let installed = executable.with_file_name(name);
        let mut command = Command::new(if installed.is_file() {
            installed
        } else {
            helper_from_build()
        });
        command
            .stdin(Stdio::piped())
            .stdout(Stdio::piped())
            .stderr(Stdio::null());

        #[cfg(windows)]
        {
            use std::os::windows::process::CommandExt;
            const CREATE_NO_WINDOW: u32 = 0x0800_0000;
            command.creation_flags(CREATE_NO_WINDOW);
        }

        let mut child = command.spawn()?;
        let output = child.stdout.take().expect("stdout configured as pipe");
        let input = child.stdin.take().expect("stdin configured as pipe");
        let mut bridge = Self {
            child,
            input: Some(input),
            output,
        };
        if bridge.request(&["hello", "1"])? == ["ok", "1"] {
            Ok(bridge)
        } else {
            Err(invalid_frame())
        }
    }

    pub fn request(&mut self, fields: &[&str]) -> io::Result<Vec<String>> {
        let input = self.input.as_mut().expect("child still in use");
        write_frame(input, fields)?;
        read_frame(&mut self.output)
    }

    #[cfg(test)]
    pub fn call_json(
        &mut self,
        method: &str,
        payload: &crate::json::Value,
    ) -> Result<crate::json::Value, String> {
        let body = payload.to_json_string();
        let reply = self
            .request(&["call", method, &body])
            .map_err(|_| "E_NATIVE_BRIDGE".to_owned())?;
        match reply.as_slice() {
            [status, json_text] if status == "ok" => crate::json::parse(json_text),
            [status, code, ..] if status == "error" => Err(code.clone()),
            _ => Err("E_NATIVE_BRIDGE".to_owned()),
        }
    }
}

fn helper_from_build() -> PathBuf {
    if cfg!(debug_assertions) {
        PathBuf::from(env!("STUARTY_DEV_NATIVE_HELPER"))
    } else {
        // Release builds find a helper beside the installed executable.
        // An absolute, missing path fails without searching the working directory or PATH.
        std::env::current_exe()
            .unwrap_or_default()
            .with_file_name(format!(
                "stuarty-nativebridge{}",
                std::env::consts::EXE_SUFFIX
            ))
    }
}

impl Drop for Bridge {
    fn drop(&mut self) {
        drop(self.input.take());
        let _ = self.child.wait();
    }
}

fn invalid_frame() -> io::Error {
    io::Error::new(io::ErrorKind::InvalidData, "invalid native bridge frame")
}

fn write_frame(mut output: impl Write, fields: &[&str]) -> io::Result<()> {
    if fields.is_empty() || fields.len() > MAX_FIELDS {
        return Err(invalid_frame());
    }
    let size = fields.iter().try_fold(0usize, |size, field| {
        size.checked_add(4 + field.len())
            .filter(|size| *size <= MAX_FRAME)
            .ok_or_else(invalid_frame)
    })?;
    output.write_all(&(size as u32).to_be_bytes())?;
    for field in fields {
        output.write_all(&(field.len() as u32).to_be_bytes())?;
        output.write_all(field.as_bytes())?;
    }
    output.flush()
}

fn read_frame(mut input: impl Read) -> io::Result<Vec<String>> {
    let mut length = [0u8; 4];
    input.read_exact(&mut length)?;
    let size = u32::from_be_bytes(length) as usize;
    if !(4..=MAX_FRAME).contains(&size) {
        return Err(invalid_frame());
    }
    let mut payload = vec![0; size];
    input.read_exact(&mut payload)?;
    let mut remaining = payload.as_slice();
    let mut fields = Vec::new();
    while !remaining.is_empty() {
        let Some((length, rest)) = remaining.split_first_chunk::<4>() else {
            return Err(invalid_frame());
        };
        let size = u32::from_be_bytes(*length) as usize;
        if size > rest.len() || fields.len() == MAX_FIELDS {
            return Err(invalid_frame());
        }
        let (value, rest) = rest.split_at(size);
        fields.push(
            std::str::from_utf8(value)
                .map_err(|_| invalid_frame())?
                .to_owned(),
        );
        remaining = rest;
    }
    payload.fill(0);
    Ok(fields)
}

#[cfg(test)]
mod tests {
    #[test]
    fn bridge_round_trips_unicode_and_empty_fields() {
        let mut bytes = Vec::new();
        super::write_frame(&mut bytes, &["hello", "João", ""]).unwrap();
        assert_eq!(
            super::read_frame(&bytes[..]).unwrap(),
            ["hello", "João", ""]
        );
    }

    #[test]
    fn bridge_rejects_invalid_lengths_before_allocating() {
        assert!(super::read_frame(&[0x7f, 0xff, 0xff, 0xff][..]).is_err());
        assert!(super::read_frame(&[0, 0, 0, 4, 0, 0, 0, 1][..]).is_err());
    }

    #[cfg(debug_assertions)]
    #[test]
    fn bridge_call_json_enforces_lock_and_lists_projects() {
        let dir = std::env::temp_dir().join(format!("stuarty-bridge-test-{}", std::process::id()));
        let ws = dir.join("studio");
        let _ = std::fs::remove_dir_all(&dir);
        std::fs::create_dir_all(&dir).unwrap();
        let mut cmd = std::process::Command::new(super::helper_from_build());
        cmd.stdin(std::process::Stdio::piped())
            .stdout(std::process::Stdio::piped())
            .stderr(std::process::Stdio::null())
            .env("STUARTY_HOME", &ws)
            .env("STUARTY_MASTER_KEY_FILE", dir.join("master.key"))
            .env("STUARTY_MIN_FREE_BYTES", "1");
        let mut child = cmd.spawn().unwrap();
        let output = child.stdout.take().unwrap();
        let input = child.stdin.take().unwrap();
        let mut bridge = super::Bridge {
            child,
            input: Some(input),
            output,
        };
        assert_eq!(bridge.request(&["hello", "1"]).unwrap(), ["ok", "1"]);
        assert_eq!(bridge.request(&["open", ""]).unwrap()[0], "ok");
        assert_eq!(
            bridge
                .call_json("project.list", &crate::json::Value::object(vec![]))
                .unwrap_err(),
            "E_LOCKED"
        );
        let created = bridge
            .request(&[
                "create",
                "stuart",
                "stuart@example.com",
                "Correct-Horse-9",
                "Correct-Horse-9",
            ])
            .unwrap();
        assert_eq!(created[0], "ok");
        let login = bridge
            .request(&["login", "stuart", "Correct-Horse-9"])
            .unwrap();
        assert_eq!(login[1], "unlocked");
        let list = bridge
            .call_json("project.list", &crate::json::Value::object(vec![]))
            .unwrap();
        assert!(list.get("projects").is_some());
        drop(bridge);
        let _ = std::fs::remove_dir_all(&dir);
    }
}
