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
    use std::io::{ErrorKind, Read, Write};
    use std::net::TcpStream;
    use std::path::PathBuf;
    use std::sync::Mutex;
    use std::time::Duration;

    use tauri_plugin_shell::process::CommandChild;

    pub const ADDR: &str = "127.0.0.1:8787";
    const TOKEN_FILE: &str = "token";

    pub struct SidecarState(pub Mutex<Option<CommandChild>>);

    // A port collision should never silently hand our connection to a
    // different local application. Probe without the bearer token.
    pub fn breezed_already_running() -> std::io::Result<bool> {
        let mut stream =
            match TcpStream::connect_timeout(&ADDR.parse().unwrap(), Duration::from_millis(300)) {
                Ok(stream) => stream,
                Err(e) if e.kind() == ErrorKind::ConnectionRefused => return Ok(false),
                Err(e) => return Err(e),
            };
        let timeout = Some(Duration::from_secs(2));
        stream.set_read_timeout(timeout)?;
        stream.set_write_timeout(timeout)?;
        write!(
            stream,
            "GET /api/health HTTP/1.0\r\nHost: {ADDR}\r\nConnection: close\r\n\r\n"
        )?;
        let mut response = String::new();
        stream.take(8192).read_to_string(&mut response)?;
        if let Some((headers, body)) = response.split_once("\r\n\r\n") {
            let health: serde_json::Value = serde_json::from_str(body).unwrap_or_default();
            if headers.split_whitespace().nth(1) == Some("200")
                && health["service"] == "breezed"
                && health["ok"] == true
            {
                return Ok(true);
            }
        }
        Err(std::io::Error::new(
            ErrorKind::AddrInUse,
            "Another application is using Breeze's port 8787",
        ))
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
        getrandom::fill(&mut bytes)
            .map_err(|e| std::io::Error::new(ErrorKind::Other, e.to_string()))?;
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
            Err(e) if e.kind() == ErrorKind::AlreadyExists => {
                Ok(fs::read_to_string(&path)?.trim().to_string())
            }
            Err(e) => Err(e),
        }
    }
}

// OAuth must use the system browser. Never navigate the token-bearing WebView
// to a provider or grant unrestricted shell-open permissions to the frontend.
#[cfg(not(mobile))]
#[tauri::command]
fn open_sign_in(window: tauri::WebviewWindow, url: String) -> Result<(), String> {
    use tauri_plugin_shell::ShellExt;
    if window.label() != "main"
        || !(url.starts_with("https://accounts.google.com/o/oauth2/v2/auth?")
            || url.starts_with("https://github.com/login/oauth/authorize?")
            || url.starts_with("https://auth.openai.com/api/accounts/authorize?")
            || url == "https://chatgpt.com/settings/usage"
            || url == "https://developers.google.com/workspace/guides/configure-mcp-servers")
    {
        return Err("Invalid sign-in URL".into());
    }
    #[allow(deprecated)]
    window
        .shell()
        .open(url, None)
        .map_err(|_| "Could not open browser".into())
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
        .invoke_handler(tauri::generate_handler![open_sign_in])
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

            if !desktop::breezed_already_running()? {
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

        let main_window = window.build()?;

        #[cfg(not(mobile))]
        {
            use tauri::menu::{Menu, MenuItem};
            use tauri::tray::{MouseButton, MouseButtonState, TrayIconBuilder, TrayIconEvent};
            use tauri::Emitter;

            let show_item = MenuItem::with_id(app, "show", "Show Breeze", true, None::<&str>)?;
            let today_item = MenuItem::with_id(app, "today", "Open Today", true, None::<&str>)?;
            let quit_item = MenuItem::with_id(app, "quit", "Quit Breeze", true, None::<&str>)?;
            let menu = Menu::with_items(app, &[&show_item, &today_item, &quit_item])?;

            let mut tray_builder = TrayIconBuilder::with_id("breeze-tray")
                .menu(&menu)
                .tooltip("Breeze")
                .show_menu_on_left_click(false)
                .on_menu_event(|app, event| match event.id.as_ref() {
                    "show" => {
                        if let Some(w) = app.get_webview_window("main") {
                            let _ = w.show();
                            let _ = w.unminimize();
                            let _ = w.set_focus();
                        }
                    }
                    "today" => {
                        if let Some(w) = app.get_webview_window("main") {
                            let _ = w.show();
                            let _ = w.unminimize();
                            let _ = w.set_focus();
                            let _ = w.emit("breeze:navigate", "today");
                        }
                    }
                    "quit" => {
                        app.exit(0);
                    }
                    _ => {}
                })
                .on_tray_icon_event(|tray, event| {
                    if let TrayIconEvent::Click {
                        button: MouseButton::Left,
                        button_state: MouseButtonState::Up,
                        ..
                    } = event
                    {
                        if let Some(w) = tray.app_handle().get_webview_window("main") {
                            let _ = w.show();
                            let _ = w.unminimize();
                            let _ = w.set_focus();
                        }
                    }
                });
            if let Some(icon) = app.default_window_icon() {
                tray_builder = tray_builder.icon(icon.clone());
            }
            // Only hide-to-tray on close when the tray icon is actually available.
            if tray_builder.build(app).is_ok() {
                let win_handle = main_window.clone();
                main_window.on_window_event(move |event| {
                    if let tauri::WindowEvent::CloseRequested { api, .. } = event {
                        api.prevent_close();
                        let _ = win_handle.hide();
                    }
                });
            }
        }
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
