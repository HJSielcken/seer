// seer in a window of its own. It asks for the address of seer, once, and opens the web app
// there, as the app for LG TVs does (webos/). So everything but the player is the web app's, and
// new with every update of the server. The videos play in mpv (player.rs).
mod mpv;
mod player;

use player::{Change, Player, Wish};
use soup::prelude::*;
use std::collections::HashSet;
use std::sync::Mutex;
use tauri::ipc::CapabilityBuilder;
use tauri::{Manager, Url, WebviewUrl, WebviewWindow, WebviewWindowBuilder};

/// What the pages of seer may ask, and no other page.
const FOR_SEER: [&str; 5] = ["allow-load", "allow-set", "allow-stop", "allow-full-screen", "allow-other-address"];

#[derive(Default)]
struct Seer {
    /// Where it is: https://seer.example.com
    origin: Mutex<Option<Url>>,
    /// The addresses whose pages may ask something.
    let_in: Mutex<HashSet<String>>,
}

#[derive(serde::Serialize)]
struct Start {
    address: String,
    words: serde_json::Value,
}

/// For the first page: the address of last time and its texts.
#[tauri::command]
fn start(app: tauri::AppHandle) -> Start {
    let address = kept(&app).and_then(|f| std::fs::read_to_string(f).ok()).unwrap_or_default().trim().to_owned();
    Start { address, words: serde_json::from_str(include_str!(concat!(env!("OUT_DIR"), "/words.json"))).unwrap() }
}

/// Looks for seer at what somebody typed, and gives its address.
#[tauri::command]
async fn find(address: String, app: tauri::AppHandle) -> Option<Url> {
    for candidate in candidates(&address) {
        if let Some(origin) = look(&app, candidate).await {
            return Some(origin);
        }
    }
    None
}

/// Opens the address that find gave, now and the next time.
#[tauri::command]
fn open(origin: Url, app: tauri::AppHandle) -> tauri::Result<()> {
    if let Some(file) = kept(&app) {
        let _ = file.parent().map(std::fs::create_dir_all);
        let _ = std::fs::write(file, origin.as_str());
    }
    let seer = app.state::<Seer>();
    if seer.let_in.lock().unwrap().insert(origin.to_string()) {
        let rights = CapabilityBuilder::new(format!("seer-{}", seer.let_in.lock().unwrap().len())).local(false).window("main").remote(format!("{origin}*"));
        app.add_capability(FOR_SEER.iter().fold(rights, |r, p| r.permission(*p)))?;
    }
    *seer.origin.lock().unwrap() = Some(origin.clone());
    match app.get_webview_window("main") {
        Some(w) => w.navigate(origin),
        None => Ok(()),
    }
}

/// Where the address is kept.
fn kept(app: &tauri::AppHandle) -> Option<std::path::PathBuf> {
    app.path().app_config_dir().ok().map(|d| d.join("address"))
}

/// The addresses to try for what somebody typed, the same as in webos/main.js.
fn candidates(typed: &str) -> Vec<Url> {
    let t = typed.trim().trim_end_matches('/');
    let lower = t.to_lowercase();
    let list = if t.is_empty() {
        vec![]
    } else if lower.starts_with("http://") || lower.starts_with("https://") {
        vec![t.to_owned()]
    } else {
        vec![format!("https://{t}"), format!("http://{t}"), format!("http://{t}:8484")]
    };
    let mut out: Vec<Url> = vec![];
    for u in list.iter().filter_map(|u| Url::parse(u).ok()).filter(|u| u.has_host()) {
        if !out.contains(&u) {
            out.push(u);
        }
    }
    out
}

/// Looks whether seer is there. It gives the address it sends you on to, such as from http to https.
async fn look(app: &tauri::AppHandle, at: Url) -> Option<Url> {
    let (tx, mut rx) = tauri::async_runtime::channel(1);
    let ask = move || {
        gtk::glib::MainContext::default().spawn_local(async move {
            let found = async {
                let session = soup::Session::new();
                session.set_timeout(6);
                let question = soup::Message::new("GET", at.join("/manifest.webmanifest").ok()?.as_str()).ok()?;
                let answer = session.send_and_read_future(&question, gtk::glib::Priority::DEFAULT).await.ok()?;
                let json: serde_json::Value = serde_json::from_slice(&answer).ok()?;
                (json["name"] == "seer").then_some(())?;
                Url::parse(&question.uri()?.to_str()).ok()?.join("/").ok()
            };
            let _ = tx.send(found.await).await;
        });
    };
    app.run_on_main_thread(ask).ok()?;
    rx.recv().await.flatten()
}

/// Back to the page that asks where seer is.
#[tauri::command]
fn other_address(app: tauri::AppHandle, window: WebviewWindow) -> tauri::Result<()> {
    *app.state::<Seer>().origin.lock().unwrap() = None;
    window.navigate(Url::parse("tauri://localhost/index.html?other").unwrap())
}

#[tauri::command]
fn load(mut wish: Wish, paused: bool, player: tauri::State<Player>, seer: tauri::State<Seer>) -> Result<(), String> {
    // Only what seer itself sends: mpv could open any file.
    let origin = seer.origin.lock().unwrap().clone().ok_or("no seer")?;
    let url = origin.join(&wish.url).map_err(|e| e.to_string())?;
    if url.origin() != origin.origin() || !url.path().starts_with("/play/") {
        return Err("this is no video of seer".into());
    }
    wish.url = url.into();
    player.load(wish, paused);
    Ok(())
}

#[tauri::command]
fn set(change: Change, player: tauri::State<Player>) {
    player.change(change);
}

#[tauri::command]
fn stop(player: tauri::State<Player>) {
    player.stop();
}

/// WebKit's own full screen only fills the window.
#[tauri::command]
fn full_screen(on: bool, window: WebviewWindow) -> tauri::Result<()> {
    window.set_fullscreen(on)
}

/// Opens a link out of seer in the browser.
fn outside(url: &Url) {
    if matches!(url.scheme(), "http" | "https" | "mailto") {
        if let Err(e) = gtk::gio::AppInfo::launch_default_for_uri(url.as_str(), None::<&gtk::gio::AppLaunchContext>) {
            eprintln!("seer: {url} did not open: {e}");
        }
    }
}

fn hostname() -> String {
    std::fs::read_to_string("/proc/sys/kernel/hostname").unwrap_or_default().trim().to_owned()
}

fn main() {
    // By this name the desktop finds the icon of the window: seer-desktop.desktop.
    gtk::glib::set_prgname(Some("seer-desktop"));
    tauri::Builder::default()
        .plugin(tauri_plugin_single_instance::init(|app, _, _| {
            if let Some(w) = app.get_webview_window("main") {
                let _ = w.unminimize();
                let _ = w.set_focus();
            }
        }))
        .plugin(tauri_plugin_window_state::Builder::default().with_state_flags(tauri_plugin_window_state::StateFlags::all() - tauri_plugin_window_state::StateFlags::FULLSCREEN).build())
        .manage(Seer::default())
        .invoke_handler(tauri::generate_handler![start, find, open, other_address, load, set, stop, full_screen])
        .setup(|app| {
            let player = Player::start(app.handle().clone())?;
            let about = serde_json::json!({ "version": app.package_info().version.to_string(), "computer": hostname(), "player": player.version, "dolbyVision": player.dolby_vision() });
            app.manage(player);
            let window = WebviewWindowBuilder::new(app, "main", WebviewUrl::App("index.html".into()))
                .title("seer")
                .inner_size(1280.0, 800.0)
                .min_inner_size(360.0, 480.0)
                .background_color(tauri::window::Color(20, 23, 31, 255))
                .initialization_script(include_str!("page.js").replace("__ABOUT__", &about.to_string()))
                .on_new_window(|url, _| {
                    outside(&url);
                    tauri::webview::NewWindowResponse::Deny
                })
                // A page that goes away can't say so itself.
                .on_page_load(|w, load| {
                    if load.event() == tauri::webview::PageLoadEvent::Started {
                        let app = w.app_handle().clone();
                        let _ = w.run_on_main_thread(move || app.state::<Player>().stop());
                    }
                })
                .build()?;
            // While developing, each line on stdin runs in the page.
            #[cfg(debug_assertions)]
            if std::env::var_os("SEER_STDIN").is_some() {
                let w = window.clone();
                std::thread::spawn(move || std::io::stdin().lines().map_while(Result::ok).for_each(|line| drop(w.eval(line))));
            }
            let handle = app.handle().clone();
            window.with_webview(move |w| {
                if let Err(e) = handle.state::<Player>().attach(&w.inner()) {
                    eprintln!("seer: {e}");
                }
            })?;
            Ok(())
        })
        .on_window_event(|w, event| {
            if let tauri::WindowEvent::Resized(_) = event {
                player::tell(w.app_handle(), "full", &w.is_fullscreen().unwrap_or(false));
            }
        })
        .run(tauri::generate_context!())
        .expect("seer did not start");
}

#[cfg(test)]
mod tests {
    #[test]
    fn tries_the_usual_addresses() {
        let of = |t: &str| super::candidates(t).iter().map(|u| u.to_string()).collect::<Vec<_>>();
        assert_eq!(of(" seer.example.com/ "), ["https://seer.example.com/", "http://seer.example.com/", "http://seer.example.com:8484/"]);
        assert_eq!(of("nas:8484"), ["https://nas:8484/", "http://nas:8484/"]);
        assert_eq!(of("HTTP://nas:8484"), ["http://nas:8484/"]);
        assert!(of("").is_empty());
        assert!(of("file:///etc/passwd").iter().all(|u| u.starts_with("http")));
    }
}
