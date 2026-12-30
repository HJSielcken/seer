// The little of libmpv that seer uses (client.h, render.h and render_gl.h of mpv).
#![allow(non_camel_case_types)]
use std::ffi::{c_char, c_int, c_void, CStr, CString};
use std::ptr::null_mut;

#[repr(C)]
pub struct Event {
    pub id: c_int,
    pub error: c_int,
    pub userdata: u64,
    pub data: *mut c_void,
}

#[repr(C)]
pub struct EventProperty {
    pub name: *const c_char,
    pub format: c_int,
    pub data: *mut c_void,
}

#[repr(C)]
pub struct EventEndFile {
    pub reason: c_int,
    pub error: c_int,
}

#[repr(C)]
pub struct EventHook {
    pub name: *const c_char,
    pub id: u64,
}

#[repr(C)]
struct RenderParam {
    kind: c_int,
    data: *mut c_void,
}

#[repr(C)]
struct GLInit {
    address: unsafe extern "C" fn(*mut c_void, *const c_char) -> *mut c_void,
    ctx: *mut c_void,
}

#[repr(C)]
struct Fbo {
    fbo: c_int,
    w: c_int,
    h: c_int,
    format: c_int,
}

pub const END_FILE: c_int = 7;
pub const SHUTDOWN: c_int = 1;
pub const START_FILE: c_int = 6;
pub const RESTART: c_int = 21;
pub const PROPERTY_CHANGE: c_int = 22;
pub const HOOK: c_int = 25;
pub const ENDED_BY_ERROR: c_int = 4;
pub const FLAG: c_int = 3;
pub const DOUBLE: c_int = 5;

type H = *mut c_void;
extern "C" {
    fn mpv_create() -> H;
    fn mpv_initialize(h: H) -> c_int;
    fn mpv_error_string(e: c_int) -> *const c_char;
    fn mpv_set_option_string(h: H, name: *const c_char, value: *const c_char) -> c_int;
    fn mpv_set_property_string(h: H, name: *const c_char, value: *const c_char) -> c_int;
    fn mpv_get_property_string(h: H, name: *const c_char) -> *mut c_char;
    fn mpv_free(p: *mut c_void);
    fn mpv_command_async(h: H, id: u64, args: *const *const c_char) -> c_int;
    fn mpv_observe_property(h: H, id: u64, name: *const c_char, format: c_int) -> c_int;
    fn mpv_hook_add(h: H, id: u64, name: *const c_char, priority: c_int) -> c_int;
    fn mpv_hook_continue(h: H, id: u64) -> c_int;
    fn mpv_wait_event(h: H, timeout: f64) -> *mut Event;
    fn mpv_render_context_create(out: *mut H, h: H, params: *mut RenderParam) -> c_int;
    fn mpv_render_context_set_update_callback(r: H, f: Option<unsafe extern "C" fn(*mut c_void)>, ctx: *mut c_void);
    fn mpv_render_context_update(r: H) -> u64;
    fn mpv_render_context_render(r: H, params: *mut RenderParam) -> c_int;
    fn mpv_render_context_free(r: H);
}

pub fn error(e: c_int) -> String {
    unsafe { CStr::from_ptr(mpv_error_string(e)) }.to_string_lossy().into_owned()
}

fn check(e: c_int) -> Result<(), String> {
    if e < 0 { Err(error(e)) } else { Ok(()) }
}

fn c(s: &str) -> CString {
    CString::new(s.replace('\0', "")).unwrap()
}

/// A player. mpv lets every thread use it.
pub struct Mpv(H);
unsafe impl Send for Mpv {}
unsafe impl Sync for Mpv {}

impl Mpv {
    pub fn new(options: &[(&str, &str)]) -> Result<Mpv, String> {
        // mpv reads numbers with a dot, whatever the language of the desktop.
        unsafe { libc::setlocale(libc::LC_NUMERIC, c"C".as_ptr()) };
        let h = unsafe { mpv_create() };
        if h.is_null() {
            return Err("mpv did not start".into());
        }
        for (name, value) in options {
            // An older mpv may not know one.
            if let Err(e) = check(unsafe { mpv_set_option_string(h, c(name).as_ptr(), c(value).as_ptr()) }) {
                eprintln!("seer: mpv's option {name}: {e}");
            }
        }
        check(unsafe { mpv_initialize(h) })?;
        Ok(Mpv(h))
    }

    pub fn set(&self, name: &str, value: &str) {
        if let Err(e) = check(unsafe { mpv_set_property_string(self.0, c(name).as_ptr(), c(value).as_ptr()) }) {
            eprintln!("seer: mpv's {name}: {e}");
        }
    }

    pub fn get(&self, name: &str) -> Option<String> {
        unsafe {
            let p = mpv_get_property_string(self.0, c(name).as_ptr());
            if p.is_null() {
                return None;
            }
            let s = CStr::from_ptr(p).to_string_lossy().into_owned();
            mpv_free(p.cast());
            Some(s)
        }
    }

    pub fn command(&self, args: &[&str]) {
        let args: Vec<CString> = args.iter().map(|a| c(a)).collect();
        let mut list: Vec<*const c_char> = args.iter().map(|a| a.as_ptr()).collect();
        list.push(std::ptr::null());
        unsafe { mpv_command_async(self.0, 0, list.as_ptr()) };
    }

    pub fn observe(&self, name: &str, format: c_int) {
        unsafe { mpv_observe_property(self.0, 0, c(name).as_ptr(), format) };
    }

    pub fn hook(&self, name: &str) {
        unsafe { mpv_hook_add(self.0, 0, c(name).as_ptr(), 0) };
    }

    pub fn hook_done(&self, id: u64) {
        unsafe { mpv_hook_continue(self.0, id) };
    }

    /// The next thing that happens. For one thread only: it is gone at the next call.
    pub fn wait(&self) -> &Event {
        unsafe { &*mpv_wait_event(self.0, -1.0) }
    }
}

/// Draws the video with the OpenGL context that is current.
pub struct Render(H);

impl Render {
    /// display is that of Wayland or X11, for decoding on the graphics card, or null.
    pub fn new(mpv: &Mpv, wayland: bool, display: *mut c_void, update: unsafe extern "C" fn(*mut c_void)) -> Result<Render, String> {
        let mut init = GLInit { address, ctx: library(wayland) };
        let mut params = [
            RenderParam { kind: 1, data: c"opengl".as_ptr() as *mut c_void },
            RenderParam { kind: 2, data: (&mut init as *mut GLInit).cast() },
            // The list ends here without one.
            RenderParam { kind: if display.is_null() { 0 } else if wayland { 9 } else { 8 }, data: display },
            RenderParam { kind: 0, data: null_mut() },
        ];
        let mut r = null_mut();
        check(unsafe { mpv_render_context_create(&mut r, mpv.0, params.as_mut_ptr()) })?;
        unsafe { mpv_render_context_set_update_callback(r, Some(update), null_mut()) };
        Ok(Render(r))
    }

    /// Whether there is a new picture.
    pub fn update(&self) -> bool {
        unsafe { mpv_render_context_update(self.0) & 1 != 0 }
    }

    pub fn draw(&self, fbo: i32, w: i32, h: i32) {
        let mut target = Fbo { fbo, w, h, format: 0 };
        let (mut flip, mut wait): (c_int, c_int) = (1, 0);
        let mut params = [
            RenderParam { kind: 3, data: (&mut target as *mut Fbo).cast() },
            RenderParam { kind: 4, data: (&mut flip as *mut c_int).cast() },
            RenderParam { kind: 12, data: (&mut wait as *mut c_int).cast() },
            RenderParam { kind: 0, data: null_mut() },
        ];
        unsafe { mpv_render_context_render(self.0, params.as_mut_ptr()) };
    }
}

impl Drop for Render {
    fn drop(&mut self) {
        unsafe { mpv_render_context_free(self.0) };
    }
}

/// GTK draws with EGL on Wayland and with GLX on X11. Each has a function that finds the others.
fn library(wayland: bool) -> *mut c_void {
    let (file, name) = if wayland { (c"libEGL.so.1", c"eglGetProcAddress") } else { (c"libGL.so.1", c"glXGetProcAddressARB") };
    unsafe {
        let lib = libc::dlopen(file.as_ptr(), libc::RTLD_LAZY);
        if lib.is_null() { null_mut() } else { libc::dlsym(lib, name.as_ptr()) }
    }
}

unsafe extern "C" fn address(find: *mut c_void, name: *const c_char) -> *mut c_void {
    if find.is_null() {
        return null_mut();
    }
    let find: unsafe extern "C" fn(*const c_char) -> *mut c_void = std::mem::transmute(find);
    find(name)
}

/// Runs draw with the framebuffer that is in use now, a GtkGLArea's own, and puts that back,
/// as mpv leaves another one and GTK shows whatever is in use after.
pub fn with_framebuffer(wayland: bool, draw: impl FnOnce(i32)) {
    type Get = unsafe extern "C" fn(u32, *mut c_int);
    type Bind = unsafe extern "C" fn(u32, u32);
    static FOUND: std::sync::OnceLock<Option<(Get, Bind)>> = std::sync::OnceLock::new();
    let found = FOUND.get_or_init(|| unsafe {
        let find = library(wayland);
        let (get, bind) = (address(find, c"glGetIntegerv".as_ptr()), address(find, c"glBindFramebuffer".as_ptr()));
        (!get.is_null() && !bind.is_null()).then(|| (std::mem::transmute::<*mut c_void, Get>(get), std::mem::transmute::<*mut c_void, Bind>(bind)))
    });
    let Some((get, bind)) = *found else { return };
    let mut fbo = 0;
    unsafe { get(0x8CA6, &mut fbo) }; // GL_DRAW_FRAMEBUFFER_BINDING
    draw(fbo);
    unsafe { bind(0x8D40, fbo as u32) }; // GL_FRAMEBUFFER
}
