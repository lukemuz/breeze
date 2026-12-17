//! Breeze desktop shell.
//!
//! On desktop it makes sure the API token exists, starts the bundled breezed
//! sidecar (unless one is already listening), and hands the UI its connection
//! through an initialization script that runs in the main frame only, so
//! sandboxed artifact iframes never see the token.

use tauri::{Manager, WebviewWindowBuilder};

#[cfg(not(mobile))]
mod desktop {
    use std::fs::{self, OpenOptions};
    use std::io::{ErrorKind, Write};
    use std::net::TcpStream;
    use std::path::PathBuf;
    use std::sync::Mutex;
    use std::time::Duration;

    use tauri_plugin_shell::process::CommandChild;

    pub const ADDR: &str = "127.0.0.1:8787";
    const TOKEN_FILE: &str = "token";

    pub struct SidecarState(pub Mutex<Option<CommandChild>>);

    pub fn breezed_already_running() -> bool {
        TcpStream::connect_timeout(&ADDR.parse().unwrap(), Duration::from_millis(150)).is_ok()
    }

    /// Same rule as breezed: $BREEZE_DATA_DIR, else ~/.breeze.
    pub fn data_dir() -> Option<PathBuf> {
        if let Ok(v) = std::env::var("BREEZE_DATA_DIR") {
            if !v.trim().is_empty() {
                return Some(PathBuf::from(v));
            }
        }
        dirs::home_dir().map(|h| h.join(".breeze"))
    }

    /// Reads <data>/token, creating it (0600) if missing. breezed reads the
    /// same file, so the shell and the sidecar always agree.
    pub fn load_or_create_token(dir: &PathBuf) -> std::io::Result<String> {
        let path = dir.join(TOKEN_FILE);
        if let Ok(existing) = fs::read_to_string(&path) {
            let t = existing.trim().to_string();
            if !t.is_empty() {
                return Ok(t);
            }
        }
        fs::create_dir_all(dir)?;
        let mut bytes = [0u8; 32];
        getrandom::fill(&mut bytes).map_err(|e| std::io::Error::new(ErrorKind::Other, e.to_string()))?;
        let token: String = bytes.iter().map(|b| format!("{b:02x}")).collect();

        let mut opts = OpenOptions::new();
        opts.write(true).create_new(true);
        #[cfg(unix)]
        {
            use std::os::unix::fs::OpenOptionsExt;
            opts.mode(0o600);
        }
        match opts.open(&path) {
            Ok(mut f) => {
                f.write_all(token.as_bytes())?;
                f.write_all(b"\n")?;
                Ok(token)
            }
            // Someone (breezed) created it first: use theirs.
            Err(e) if e.kind() == ErrorKind::AlreadyExists => Ok(fs::read_to_string(&path)?.trim().to_string()),
            Err(e) => Err(e),
        }
    }
}

#[cfg_attr(mobile, tauri::mobile_entry_point)]
pub fn run() {
    // WebKitGTK's DMABUF renderer crashes on some Wayland + NVIDIA setups
    // ("Error 71 (Protocol error) dispatching to Wayland display"). Turn it off
    // unless the user chose a value. Runs before any other thread exists.
    #[cfg(target_os = "linux")]
    if std::env::var_os("WEBKIT_DISABLE_DMABUF_RENDERER").is_none() {
        std::env::set_var("WEBKIT_DISABLE_DMABUF_RENDERER", "1");
    }

    let builder = tauri::Builder::default();

    #[cfg(not(mobile))]
    let builder = builder
        .plugin(tauri_plugin_shell::init())
        .manage(desktop::SidecarState(std::sync::Mutex::new(None)));

    let builder = builder.setup(|app| {
        let window_config = app
            .config()
            .app
            .windows
            .first()
            .cloned()
            .ok_or("tauri.conf.json must define the main window")?;
        let mut window = WebviewWindowBuilder::from_config(app, &window_config)?;

        #[cfg(not(mobile))]
        {
            use tauri_plugin_shell::ShellExt;

            let data_dir = desktop::data_dir().ok_or("could not find a home directory for ~/.breeze")?;
            match desktop::load_or_create_token(&data_dir) {
                Ok(token) => {
                    let conn = serde_json::json!({ "url": format!("http://{}", desktop::ADDR), "token": token });
                    window = window.initialization_script(format!("window.__BREEZE_CONNECTION__ = Object.freeze({conn});"));
                }
                Err(e) => eprintln!("breeze: could not prepare the API token in {}: {e}", data_dir.display()),
            }

            if !desktop::breezed_already_running() {
                let data_arg = data_dir.to_string_lossy().to_string();
                match app.shell().sidecar("breezed") {
                    Ok(cmd) => match cmd.args(["-addr", desktop::ADDR, "-data", &data_arg, "-exit-with-stdin"]).spawn() {
                        Ok((_rx, child)) => {
                            if let Ok(mut guard) = app.state::<desktop::SidecarState>().0.lock() {
                                *guard = Some(child);
                            }
                        }
                        Err(e) => eprintln!("breeze: failed to start breezed: {e}"),
                    },
                    Err(e) => eprintln!("breeze: breezed sidecar not found: {e}"),
                }
            }
        }

        window.build()?;
        Ok(())
    });

    let app = builder
        .build(tauri::generate_context!())
        .expect("error while building Breeze");

    app.run(|_app_handle, _event| {
        #[cfg(not(mobile))]
        if let tauri::RunEvent::Exit = _event {
            if let Ok(mut guard) = _app_handle.state::<desktop::SidecarState>().0.lock() {
                if let Some(child) = guard.take() {
                    let _ = child.kill();
                }
            }
        }
    });
}
