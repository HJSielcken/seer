// The video, which mpv draws under the page. The page is see-through while it plays and has the
// controls, so they are the same ones as in a browser. web/src/desktop.js is the other side of this.
use crate::mpv::{self, Mpv, Render};
use gtk::gio;
use gtk::glib;
use gtk::prelude::*;
use serde::{Deserialize, Serialize};
use std::cell::RefCell;
use std::ffi::{c_void, CStr};
use std::sync::atomic::{AtomicBool, Ordering};
use std::sync::{Arc, Mutex};
use std::time::{Duration, Instant};
use tauri::Manager;

/// What the page wants to see.
#[derive(Deserialize, Default, Clone)]
pub struct Wish {
    /// The page's number of this video.
    pub n: u32,
    pub url: String,
    #[serde(default)]
    pub start: f64,
    /// The numbers of the tracks in the file, as ffprobe and Jellyfin count them.
    pub audio: Option<i64>,
    pub subtitle: Option<i64>,
}

/// What changes while it plays.
#[derive(Deserialize, Default)]
pub struct Change {
    pub paused: Option<bool>,
    pub position: Option<f64>,
    pub volume: Option<f64>,
    pub muted: Option<bool>,
    pub fill: Option<bool>,
}

/// How the video is doing, for the page.
#[derive(Serialize, Default, Clone, PartialEq)]
struct State {
    n: u32,
    ready: bool,
    waiting: bool,
    paused: bool,
    ended: bool,
    error: String,
    time: f64,
    duration: f64,
    buffered: f64,
    width: f64,
    height: f64,
    frames: u64,
    dropped: u64,
    /// How the graphics card decodes it, "" when the processor does.
    decoder: String,
}

impl State {
    /// What can wait for a moment, as it changes with every picture.
    fn calm(&self) -> State {
        State { time: 0.0, buffered: 0.0, ..self.clone() }
    }
}

pub struct Player {
    mpv: Arc<Mpv>,
    wish: Arc<Mutex<Wish>>,
    pub version: String,
}

thread_local! {
    // GTK's things live on the main thread.
    static AREA: RefCell<Option<gtk::GLArea>> = const { RefCell::new(None) };
    static RENDER: RefCell<Option<Render>> = const { RefCell::new(None) };
    static AWAKE: RefCell<Option<(gio::DBusConnection, u32)>> = const { RefCell::new(None) };
}

impl Player {
    pub fn start(app: tauri::AppHandle) -> Result<Player, String> {
        // What mpv thinks of a file, for when one doesn't play: SEER_MPV_LOG=/tmp/mpv.log seer
        let log = std::env::var("SEER_MPV_LOG").unwrap_or_default();
        let mpv = Mpv::new(&[
            ("log-file", &log),
            // For the processor alone the fine way is too much, and its scaling can stay black.
            ("profile", if graphics_card() { "default" } else { "fast" }),
            ("vo", "libmpv"),
            ("hwdec", "auto-safe"),
            // Nothing of the mpv that somebody uses by itself.
            ("config", "no"),
            ("load-scripts", "no"),
            ("ytdl", "no"),
            ("terminal", "no"),
            ("osc", "no"),
            ("osd-level", "0"),
            ("input-default-bindings", "no"),
            // It stays on the last picture, so you can go back from there.
            ("idle", "yes"),
            ("keep-open", "yes"),
            // The page writes the subtitles that are text.
            ("sid", "no"),
            ("sub-auto", "no"),
            ("audio-file-auto", "no"),
            // Jellyfin can take a while before the first piece of a conversion is there.
            ("network-timeout", "120"),
            ("tls-verify", "yes"),
            ("tls-ca-file", "/etc/ssl/certs/ca-certificates.crt"),
            // Not reconnect_streamed: it takes the end of every playlist for a broken connection.
            ("stream-lavf-o", "reconnect=1,reconnect_delay_max=5"),
            ("demuxer-max-bytes", "256MiB"),
            ("cache-secs", "120"),
            ("hls-bitrate", "max"),
            ("audio-client-name", "seer"),
            ("video-timing-offset", "0"),
            ("volume-max", "100"),
        ])?;
        let version = mpv.get("mpv-version").unwrap_or_default();
        let mpv = Arc::new(mpv);
        let wish = Arc::new(Mutex::new(Wish::default()));
        for (name, format) in [
            ("time-pos", mpv::DOUBLE), ("duration", mpv::DOUBLE), ("demuxer-cache-time", mpv::DOUBLE), ("dwidth", mpv::DOUBLE), ("dheight", mpv::DOUBLE),
            ("pause", mpv::FLAG), ("paused-for-cache", mpv::FLAG), ("seeking", mpv::FLAG), ("eof-reached", mpv::FLAG),
        ] {
            mpv.observe(name, format);
        }
        mpv.hook("on_preloaded");
        let (m, w) = (mpv.clone(), wish.clone());
        std::thread::Builder::new().name("mpv".into()).spawn(move || follow(app, m, w)).map_err(|e| e.to_string())?;
        Ok(Player { mpv, wish, version })
    }

    /// Whether it shows Dolby Vision that has no HDR10 below it. libmpv does since 0.42;
    /// before that the colours are wrong, so Jellyfin has to convert those files.
    pub fn dolby_vision(&self) -> bool {
        let mut numbers = self.version.trim_start_matches(|c: char| !c.is_ascii_digit()).split(|c: char| !c.is_ascii_digit()).map(|n| n.parse().unwrap_or(0));
        (numbers.next().unwrap_or(0), numbers.next().unwrap_or(0)) >= (0, 42)
    }

    /// On the main thread, as it shows the place for the video first.
    pub fn load(&self, wish: Wish, paused: bool) {
        AREA.with_borrow(|a| a.as_ref().map(|a| { a.show(); a.realize(); }));
        *self.wish.lock().unwrap() = wish.clone();
        self.mpv.set("pause", if paused { "yes" } else { "no" });
        self.mpv.set("start", &format!("{:.3}", wish.start.max(0.0)));
        self.mpv.command(&["loadfile", &wish.url, "replace"]);
    }

    pub fn change(&self, c: Change) {
        let yes = |b| if b { "yes" } else { "no" };
        if let Some(v) = c.volume {
            // mpv's volume goes by how loud it sounds, that of a browser by the signal.
            self.mpv.set("volume", &format!("{:.2}", v.clamp(0.0, 1.0).cbrt() * 100.0));
        }
        if let Some(m) = c.muted {
            self.mpv.set("mute", yes(m));
        }
        if let Some(f) = c.fill {
            self.mpv.set("panscan", if f { "1" } else { "0" });
        }
        if let Some(p) = c.position {
            self.mpv.command(&["seek", &format!("{p:.3}"), "absolute+exact"]);
        }
        if let Some(p) = c.paused {
            self.mpv.set("pause", yes(p));
        }
    }

    /// On the main thread.
    pub fn stop(&self) {
        *self.wish.lock().unwrap() = Wish::default();
        self.mpv.command(&["stop"]);
        AREA.with_borrow(|a| a.as_ref().map(|a| a.hide()));
        stay_awake(false);
    }

    /// Puts the place for the video under the page.
    pub fn attach(&self, page: &webkit2gtk::WebView) -> Result<(), String> {
        use webkit2gtk::WebViewExt;
        let holder = page.parent().and_then(|p| p.downcast::<gtk::Box>().ok()).ok_or("the page is not where it should be")?;
        let area = gtk::GLArea::new();
        area.set_auto_render(false);
        area.set_no_show_all(true);
        let mpv = self.mpv.clone();
        area.connect_realize(move |area| {
            area.make_current();
            if let Some(e) = area.error() {
                eprintln!("seer: no OpenGL: {e}");
                return;
            }
            let (wayland, display) = display();
            // Without a graphics card, as in a virtual machine, libva crashes on Wayland.
            let display = if graphics_card() { display } else { std::ptr::null_mut() };
            match Render::new(&mpv, wayland, display, on_update) {
                Ok(r) => RENDER.set(Some(r)),
                Err(e) => eprintln!("seer: mpv can't draw: {e}"),
            }
        });
        area.connect_unrealize(|area| {
            area.make_current();
            RENDER.set(None);
        });
        area.connect_render(|area, _| {
            let (wayland, _) = display();
            let scale = area.scale_factor();
            let (w, h) = (area.allocated_width() * scale, area.allocated_height() * scale);
            RENDER.with_borrow(|r| r.as_ref().map(|r| mpv::with_framebuffer(wayland, |fbo| r.draw(fbo, w, h))));
            glib::Propagation::Stop
        });
        // The picture is drawn again for another size, also while it is paused.
        area.connect_resize(|area, _, _| area.queue_render());
        let overlay = gtk::Overlay::new();
        holder.remove(page);
        overlay.add(&area);
        overlay.add_overlay(page);
        holder.pack_start(&overlay, true, true, 0);
        overlay.show();
        page.show();
        page.set_background_color(&gtk::gdk::RGBA::new(0.0, 0.0, 0.0, 0.0));
        AREA.set(Some(area));
        Ok(())
    }
}

fn graphics_card() -> bool {
    std::path::Path::new("/dev/dri").exists()
}

/// Whether this is Wayland, and mpv's way to it.
fn display() -> (bool, *mut c_void) {
    extern "C" {
        fn gdk_wayland_display_get_wl_display(d: *mut c_void) -> *mut c_void;
        fn gdk_x11_display_get_xdisplay(d: *mut c_void) -> *mut c_void;
    }
    let Some(d) = gtk::gdk::Display::default() else { return (false, std::ptr::null_mut()) };
    let p: *mut c_void = glib::translate::ToGlibPtr::<*mut gtk::gdk::ffi::GdkDisplay>::to_glib_none(&d).0.cast();
    let wayland = d.type_().name().contains("Wayland");
    (wayland, unsafe { if wayland { gdk_wayland_display_get_wl_display(p) } else { gdk_x11_display_get_xdisplay(p) } })
}

/// mpv says on some thread of its own that there may be a new picture.
unsafe extern "C" fn on_update(_: *mut c_void) {
    static ASKED: AtomicBool = AtomicBool::new(false);
    if ASKED.swap(true, Ordering::SeqCst) {
        return;
    }
    glib::MainContext::default().invoke_with_priority(glib::Priority::HIGH_IDLE, || {
        ASKED.store(false, Ordering::SeqCst);
        if RENDER.with_borrow(|r| r.as_ref().is_some_and(|r| r.update())) {
            AREA.with_borrow(|a| a.as_ref().map(|a| a.queue_render()));
        }
    });
}

/// Tells the page how the video is doing, on a thread of its own.
fn follow(app: tauri::AppHandle, mpv: Arc<Mpv>, wish: Arc<Mutex<Wish>>) {
    let mut s = State::default();
    let (mut seeking, mut hungry, mut awake) = (false, false, false);
    let mut told = (s.clone(), Instant::now());
    loop {
        let e = mpv.wait();
        match e.id {
            mpv::SHUTDOWN => return,
            mpv::START_FILE => {
                let w = wish.lock().unwrap().clone();
                if mpv.get("path").as_deref() == Some(&w.url) {
                    s = State { n: w.n, waiting: true, paused: s.paused, time: w.start, ..State::default() };
                }
            }
            mpv::HOOK => {
                // The file is open and nothing plays yet: the moment to choose the tracks.
                let w = wish.lock().unwrap().clone();
                choose(&mpv, "audio", "aid", w.audio, "auto");
                choose(&mpv, "sub", "sid", w.subtitle, "no");
                mpv.hook_done(unsafe { &*e.data.cast::<mpv::EventHook>() }.id);
            }
            mpv::RESTART => s.ready = true,
            mpv::END_FILE => {
                let end = unsafe { &*e.data.cast::<mpv::EventEndFile>() };
                if end.reason == mpv::ENDED_BY_ERROR {
                    s.error = mpv::error(end.error);
                }
            }
            mpv::PROPERTY_CHANGE => {
                let p = unsafe { &*e.data.cast::<mpv::EventProperty>() };
                let name = unsafe { CStr::from_ptr(p.name) }.to_bytes();
                let number = if p.format == mpv::DOUBLE { unsafe { *p.data.cast::<f64>() } } else { 0.0 };
                let yes = p.format == mpv::FLAG && unsafe { *p.data.cast::<i32>() } != 0;
                match name {
                    b"time-pos" => if p.format == mpv::DOUBLE { s.time = number },
                    b"duration" => s.duration = number,
                    b"demuxer-cache-time" => s.buffered = number,
                    b"dwidth" => s.width = number,
                    b"dheight" => s.height = number,
                    b"pause" => s.paused = yes,
                    b"eof-reached" => s.ended = yes,
                    b"seeking" => seeking = yes,
                    b"paused-for-cache" => hungry = yes,
                    _ => {}
                }
            }
            _ => continue,
        }
        s.waiting = s.n > 0 && s.error.is_empty() && !s.ended && (!s.ready || seeking || hungry);
        let changed = s.calm() != told.0.calm();
        if !changed && (s == told.0 || told.1.elapsed() < Duration::from_millis(100)) {
            continue;
        }
        told = (s.clone(), Instant::now());
        let plays = s.n > 0 && s.ready && !s.paused && !s.ended && s.error.is_empty();
        if plays != awake {
            awake = plays;
            glib::MainContext::default().invoke(move || stay_awake(plays));
        }
        if s.n > 0 {
            let count = |name: &str| mpv.get(name).and_then(|v| v.parse().ok()).unwrap_or(0);
            let decoder = mpv.get("hwdec-current").filter(|d| d != "no").unwrap_or_default();
            let all = State { frames: count("estimated-frame-number"), dropped: count("frame-drop-count"), decoder, ..s.clone() };
            tell(&app, "video", &all);
        }
    }
}

/// Picks the track with this number in the file.
fn choose(mpv: &Mpv, kind: &str, property: &str, wanted: Option<i64>, otherwise: &str) {
    let id = wanted.and_then(|index| {
        let count: usize = mpv.get("track-list/count")?.parse().ok()?;
        let of = |i: usize, what: &str| mpv.get(&format!("track-list/{i}/{what}"));
        let found = (0..count).find(|&i| of(i, "type").as_deref() == Some(kind) && of(i, "ff-index") == Some(index.to_string())).and_then(|i| of(i, "id"));
        if found.is_none() {
            eprintln!("seer: the file has no {kind} track {index}");
        }
        found
    });
    mpv.set(property, id.as_deref().unwrap_or(otherwise));
}

/// Calls what the page gave for this (see page.js).
pub fn tell(app: &tauri::AppHandle, what: &str, value: &impl Serialize) {
    if let (Some(w), Ok(json)) = (app.get_webview_window("main"), serde_json::to_string(value)) {
        let _ = w.eval(format!("window.seerDesktop?.on?.{what}?.({json})"));
    }
}

/// Keeps the screen on, as every desktop does for who asks this way.
fn stay_awake(on: bool) {
    let call = |bus: &gio::DBusConnection, method: &str, body: glib::Variant| {
        bus.call_sync(Some("org.freedesktop.ScreenSaver"), "/org/freedesktop/ScreenSaver", "org.freedesktop.ScreenSaver", method, Some(&body), None, gio::DBusCallFlags::NONE, 1000, gio::Cancellable::NONE)
    };
    AWAKE.with_borrow_mut(|held| {
        if let (false, Some((bus, cookie))) = (on, held.as_ref()) {
            let _ = call(bus, "UnInhibit", (cookie,).to_variant());
            *held = None;
        }
        if on && held.is_none() {
            let Ok(bus) = gio::bus_get_sync(gio::BusType::Session, gio::Cancellable::NONE) else { return };
            match call(&bus, "Inhibit", ("seer", "A video plays").to_variant()) {
                Ok(answer) => *held = answer.child_value(0).get::<u32>().map(|cookie| (bus, cookie)),
                Err(e) => eprintln!("seer: the screen may go off: {e}"),
            }
        }
    });
}
