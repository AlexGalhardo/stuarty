//! The only module with `unsafe`: the few Win32 calls the robot needs.

use std::ffi::c_void;
use std::fs::File;
use std::io::Write as _;
use std::path::Path;

use anyhow::{Result, bail};

#[repr(C)]
#[derive(Clone, Copy, Default)]
pub struct Point {
    pub x: i32,
    pub y: i32,
}

#[repr(C)]
#[derive(Clone, Copy, Default)]
struct WinRect {
    left: i32,
    top: i32,
    right: i32,
    bottom: i32,
}

#[repr(C)]
#[derive(Default)]
struct BitmapHeader {
    size: u32,
    width: i32,
    height: i32,
    planes: u16,
    bits: u16,
    compression: u32,
    image_size: u32,
    x_per_meter: i32,
    y_per_meter: i32,
    used: u32,
    important: u32,
}

type EnumProc = unsafe extern "system" fn(isize, isize) -> i32;

#[link(name = "user32")]
unsafe extern "system" {
    fn SetProcessDPIAware() -> i32;
    fn EnumWindows(callback: EnumProc, data: isize) -> i32;
    fn GetWindowThreadProcessId(window: isize, process: *mut u32) -> u32;
    fn IsWindowVisible(window: isize) -> i32;
    fn ShowWindow(window: isize, command: i32) -> i32;
    fn SetForegroundWindow(window: isize) -> i32;
    fn GetForegroundWindow() -> isize;
    fn WindowFromPoint(point: Point) -> isize;
    fn GetClientRect(window: isize, rect: *mut WinRect) -> i32;
    fn ClientToScreen(window: isize, point: *mut Point) -> i32;
    fn GetCursorPos(point: *mut Point) -> i32;
    fn PostMessageW(window: isize, message: u32, wparam: usize, lparam: isize) -> i32;
    fn SendMessageW(window: isize, message: u32, wparam: usize, lparam: isize) -> isize;
    fn GetAsyncKeyState(key: i32) -> i16;
    fn PrintWindow(window: isize, context: isize, flags: u32) -> i32;
    fn GetDC(window: isize) -> isize;
    fn ReleaseDC(window: isize, context: isize) -> i32;
}

#[link(name = "gdi32")]
unsafe extern "system" {
    fn CreateCompatibleDC(context: isize) -> isize;
    fn CreateCompatibleBitmap(context: isize, width: i32, height: i32) -> isize;
    fn SelectObject(context: isize, object: isize) -> isize;
    fn GetDIBits(
        context: isize,
        bitmap: isize,
        start: u32,
        lines: u32,
        bits: *mut c_void,
        info: *mut BitmapHeader,
        usage: u32,
    ) -> i32;
    fn DeleteObject(object: isize) -> i32;
    fn DeleteDC(context: isize) -> i32;
}

pub const WM_KEYDOWN: u32 = 0x0100;
pub const WM_KEYUP: u32 = 0x0101;
pub const WM_CHAR: u32 = 0x0102;
pub const WM_MOUSEMOVE: u32 = 0x0200;
pub const WM_LBUTTONDOWN: u32 = 0x0201;
pub const WM_LBUTTONUP: u32 = 0x0202;
pub const WM_MOUSEWHEEL: u32 = 0x020A;

pub fn set_dpi_aware() {
    // SAFETY: takes no argument and only changes how this process is scaled.
    unsafe {
        SetProcessDPIAware();
    }
}

struct Search {
    process: u32,
    found: isize,
}

unsafe extern "system" fn visit(window: isize, data: isize) -> i32 {
    // SAFETY: `data` is the `&mut Search` that `window_of` passes, alive for the whole enumeration.
    let search = unsafe { &mut *(data as *mut Search) };
    let mut owner = 0;
    // SAFETY: `window` comes from the enumeration and `owner` is a valid output.
    let visible = unsafe {
        GetWindowThreadProcessId(window, &mut owner);
        IsWindowVisible(window) != 0
    };

    if owner == search.process && visible {
        let (w, h) = client_size(window);
        if w > 100 && h > 100 {
            search.found = window;
            return 0;
        }
    }

    1
}

/// The visible top-level window of a process.
pub fn window_of(process: u32) -> Option<isize> {
    let mut search = Search { process, found: 0 };
    // SAFETY: the callback only uses the pointer during this call.
    unsafe {
        EnumWindows(visit, std::ptr::from_mut(&mut search) as isize);
    }

    (search.found != 0).then_some(search.found)
}

pub fn maximize(window: isize) {
    // SAFETY: a stale handle makes this call fail without effect.
    unsafe {
        ShowWindow(window, 3);
    }
}

/// Brings the window to the front, where the real mouse and keyboard reach it.
pub fn foreground(window: isize) {
    // SAFETY: a stale handle makes this call fail without effect.
    unsafe {
        SetForegroundWindow(window);
    }
}

/// Restores and maximizes again: the redraw publishes the accessibility tree after UI Automation turns it on.
pub fn redraw(window: isize) {
    // SAFETY: a stale handle makes these calls fail without effect.
    unsafe {
        ShowWindow(window, 9);
        ShowWindow(window, 3);
    }
}

pub fn client_size(window: isize) -> (i32, i32) {
    let mut rect = WinRect::default();
    // SAFETY: `rect` is a valid output.
    unsafe {
        GetClientRect(window, &mut rect);
    }

    (rect.right - rect.left, rect.bottom - rect.top)
}

/// The screen position of the top-left corner of the client area.
pub fn client_origin(window: isize) -> Point {
    let mut point = Point::default();
    // SAFETY: `point` is a valid input and output.
    unsafe {
        ClientToScreen(window, &mut point);
    }

    point
}

pub fn cursor() -> Point {
    let mut point = Point::default();
    // SAFETY: `point` is a valid output.
    unsafe {
        GetCursorPos(&mut point);
    }

    point
}

pub fn post(window: isize, message: u32, wparam: usize, lparam: isize) {
    // SAFETY: every message posted here carries plain numbers, never a pointer.
    unsafe {
        PostMessageW(window, message, wparam, lparam);
    }
}

pub fn process_of(window: isize) -> u32 {
    let mut process = 0;
    // SAFETY: `process` is a valid output; a stale handle leaves it at zero.
    unsafe {
        GetWindowThreadProcessId(window, &mut process);
    }

    process
}

/// The process whose window is at a point of the screen: who a real click there would reach.
pub fn process_at(point: Point) -> u32 {
    // SAFETY: takes the point by value; no window there gives a null handle.
    let window = unsafe { WindowFromPoint(point) };

    process_of(window)
}

/// Whether the window in front belongs to the process: its dialogs count as the app too.
pub fn foreground_is(process: u32) -> bool {
    // SAFETY: takes no argument.
    let front = unsafe { GetForegroundWindow() };

    process != 0 && process_of(front) == process
}

/// Replaces the text of a Windows edit control by selecting it all and typing over it: the file dialog only takes a
/// name that arrives as typing.
pub fn set_text(control: isize, text: &str) {
    // SAFETY: EM_SETSEL and WM_CHAR carry plain numbers; a stale handle makes them fail without effect.
    unsafe {
        SendMessageW(control, 0x00B1, 0, -1);

        for unit in text.encode_utf16() {
            SendMessageW(control, WM_CHAR, usize::from(unit), 1);
        }
    }
}

/// Packs two coordinates the way mouse messages carry them.
pub fn packed(x: i32, y: i32) -> isize {
    (((y as u32 & 0xffff) << 16) | (x as u32 & 0xffff)) as isize
}

/// Ctrl+Shift+F held anywhere, or the real pointer in the top-left corner of the screen.
pub fn stop_requested(watch_corner: bool) -> bool {
    // SAFETY: reads the state of a key.
    let held = |key: i32| unsafe { GetAsyncKeyState(key) } < 0;
    let hotkey = held(0x11) && held(0x10) && held(0x46);
    let corner = watch_corner && {
        let point = cursor();
        point.x == 0 && point.y == 0
    };

    hotkey || corner
}

/// Saves the client area of the window as a 24-bit BMP, even when it is covered.
pub fn screenshot(window: isize, path: &Path) -> Result<()> {
    let (width, height) = client_size(window);

    if width <= 0 || height <= 0 {
        bail!("the window has no area to capture");
    }

    let stride = (width as usize * 3).next_multiple_of(4);
    let mut pixels = vec![0_u8; stride * height as usize];
    let mut header = BitmapHeader {
        size: size_of::<BitmapHeader>() as u32,
        width,
        height,
        planes: 1,
        bits: 24,
        ..BitmapHeader::default()
    };
    // SAFETY: every object created here is released below; `pixels` holds `height` rows of `stride` bytes, the size
    // GetDIBits writes for a 24-bit bitmap of these dimensions.
    let copied = unsafe {
        let screen = GetDC(0);
        let memory = CreateCompatibleDC(screen);
        let bitmap = CreateCompatibleBitmap(screen, width, height);
        let previous = SelectObject(memory, bitmap);
        // PW_CLIENTONLY | PW_RENDERFULLCONTENT: the second one captures a GPU-drawn window.
        let drawn = PrintWindow(window, memory, 3);
        SelectObject(memory, previous);
        let lines = GetDIBits(
            memory,
            bitmap,
            0,
            height as u32,
            pixels.as_mut_ptr().cast(),
            &mut header,
            0,
        );
        DeleteObject(bitmap);
        DeleteDC(memory);
        ReleaseDC(0, screen);
        drawn != 0 && lines == height
    };

    if !copied {
        bail!("Windows did not copy the window");
    }

    let mut file = File::create(path)?;
    let data = 14 + size_of::<BitmapHeader>();
    file.write_all(b"BM")?;
    file.write_all(&((data + pixels.len()) as u32).to_le_bytes())?;
    file.write_all(&0_u32.to_le_bytes())?;
    file.write_all(&(data as u32).to_le_bytes())?;

    for value in [header.size, width as u32, height as u32] {
        file.write_all(&value.to_le_bytes())?;
    }

    file.write_all(&1_u16.to_le_bytes())?;
    file.write_all(&24_u16.to_le_bytes())?;
    file.write_all(&[0; 24])?;
    file.write_all(&pixels)?;

    Ok(())
}
