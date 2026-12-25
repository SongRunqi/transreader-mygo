//! The Windows desktop: windows and processes, UI Automation, SendInput and
//! the clipboard.

use crate::mygo::*;
use crate::text;
use std::ffi::c_void;
use std::sync::Arc;
use std::thread::sleep;
use std::time::{Duration, Instant};

use windows::core::{Interface, BOOL, BSTR, PCWSTR, PWSTR};
use windows::Win32::Foundation::{CloseHandle, HANDLE, HGLOBAL, HWND, LPARAM, RECT};
use windows::Win32::Graphics::Dwm::{
    DwmGetWindowAttribute, DWMWA_CLOAKED, DWMWA_EXTENDED_FRAME_BOUNDS,
};
use windows::Win32::Storage::FileSystem::{
    GetFileVersionInfoSizeW, GetFileVersionInfoW, VerQueryValueW,
};
use windows::Win32::System::Com::{
    CoCreateInstance, CoInitializeEx, CLSCTX_INPROC_SERVER, COINIT_MULTITHREADED,
};
use windows::Win32::System::DataExchange::{
    CloseClipboard, EmptyClipboard, GetClipboardData, GetClipboardSequenceNumber, OpenClipboard,
    SetClipboardData,
};
use windows::Win32::System::Memory::{GlobalAlloc, GlobalLock, GlobalUnlock, GMEM_MOVEABLE};
use windows::Win32::System::Ole::CF_UNICODETEXT;
use windows::Win32::System::Threading::{
    GetCurrentProcessId, OpenProcess, QueryFullProcessImageNameW, PROCESS_NAME_WIN32,
    PROCESS_QUERY_LIMITED_INFORMATION,
};
use windows::Win32::System::Variant::VARIANT;
use windows::Win32::UI::Accessibility::*;
use windows::Win32::UI::HiDpi::GetDpiForWindow;
use windows::Win32::UI::Input::KeyboardAndMouse::{
    GetAsyncKeyState, SendInput, INPUT, INPUT_0, INPUT_KEYBOARD, KEYBDINPUT, KEYBD_EVENT_FLAGS,
    KEYEVENTF_KEYUP, KEYEVENTF_UNICODE, VIRTUAL_KEY, VK_CONTROL, VK_LBUTTON, VK_LWIN, VK_MENU,
    VK_RBUTTON, VK_RETURN, VK_RWIN, VK_SHIFT, VK_TAB,
};
use windows::Win32::UI::WindowsAndMessaging::{
    EnumWindows, GetForegroundWindow, GetSystemMetrics, GetWindow, GetWindowLongW,
    GetWindowTextLengthW, GetWindowTextW, GetWindowThreadProcessId, IsWindowVisible, GWL_EXSTYLE,
    GW_OWNER, SM_SWAPBUTTON, WS_EX_TOOLWINDOW,
};

const VK_A: VIRTUAL_KEY = VIRTUAL_KEY(0x41);
const VK_C: VIRTUAL_KEY = VIRTUAL_KEY(0x43);
const VK_V: VIRTUAL_KEY = VIRTUAL_KEY(0x56);

pub struct WinDesktop;

fn no_target() -> Error {
    DesktopError::NoTarget.into()
}

fn win_err(what: &str, e: windows::core::Error) -> Error {
    Error::other(format!("{what}: {e}"))
}

// MARK: COM and UI Automation

/// com makes this thread a member of the multithreaded apartment: Go calls
/// the module from threads of its own, which COM knows nothing about.
fn com() {
    unsafe {
        // S_FALSE (already in it) and RPC_E_CHANGED_MODE (an STA thread)
        // both leave COM usable.
        let _ = CoInitializeEx(None, COINIT_MULTITHREADED);
    }
}

thread_local! {
    static AUTOMATION: std::cell::RefCell<Option<IUIAutomation>> = const { std::cell::RefCell::new(None) };
}

/// automation returns the UI Automation client of this thread, which waits
/// at most three seconds for a busy app, as the macOS implementation does.
fn automation() -> Result<IUIAutomation, Error> {
    com();
    AUTOMATION.with(|cell| {
        if let Some(a) = cell.borrow().as_ref() {
            return Ok(a.clone());
        }
        let a: IUIAutomation =
            unsafe { CoCreateInstance(&CUIAutomation, None, CLSCTX_INPROC_SERVER) }
                .map_err(|e| win_err("CoCreateInstance(CUIAutomation)", e))?;
        if let Ok(a2) = a.cast::<IUIAutomation2>() {
            unsafe {
                let _ = a2.SetConnectionTimeout(3000);
                let _ = a2.SetTransactionTimeout(3000);
            }
        }
        *cell.borrow_mut() = Some(a.clone());
        Ok(a)
    })
}

/// Element is a UI Automation element that crosses threads: Go may read a
/// target on one thread and replace its text on another. UI Automation's
/// objects live in the multithreaded apartment, which allows that.
struct Element(IUIAutomationElement);
unsafe impl Send for Element {}
unsafe impl Sync for Element {}

fn control_type(el: &IUIAutomationElement) -> UIA_CONTROLTYPE_ID {
    unsafe { el.CurrentControlType() }.unwrap_or_default()
}

#[allow(non_upper_case_globals)]
fn role_name(id: UIA_CONTROLTYPE_ID) -> String {
    let name = match id {
        UIA_EditControlTypeId => "Edit",
        UIA_DocumentControlTypeId => "Document",
        UIA_TextControlTypeId => "Text",
        UIA_PaneControlTypeId => "Pane",
        UIA_WindowControlTypeId => "Window",
        UIA_ComboBoxControlTypeId => "ComboBox",
        UIA_ListItemControlTypeId => "ListItem",
        UIA_CustomControlTypeId => "Custom",
        UIA_GroupControlTypeId => "Group",
        UIA_ToolBarControlTypeId => "ToolBar",
        _ => return format!("UIA{}", id.0),
    };
    name.to_string()
}

/// selected_text reads the selection through the text pattern.
fn selected_text(el: &IUIAutomationElement) -> Option<String> {
    unsafe {
        let pattern: IUIAutomationTextPattern = el.GetCurrentPatternAs(UIA_TextPatternId).ok()?;
        let ranges = pattern.GetSelection().ok()?;
        let n = ranges.Length().ok()?;
        let mut parts = Vec::new();
        for i in 0..n {
            if let Ok(range) = ranges.GetElement(i) {
                if let Ok(text) = range.GetText(-1) {
                    let s = text.to_string();
                    if !s.is_empty() {
                        parts.push(s);
                    }
                }
            }
        }
        if parts.is_empty() {
            None
        } else {
            Some(parts.join("\n"))
        }
    }
}

fn value_of(el: &IUIAutomationElement) -> Option<String> {
    unsafe {
        let pattern: IUIAutomationValuePattern = el.GetCurrentPatternAs(UIA_ValuePatternId).ok()?;
        Some(pattern.CurrentValue().ok()?.to_string())
    }
}

/// in_toolbar reports whether the element sits in a toolbar, as a browser's
/// address bar does.
fn in_toolbar(el: &IUIAutomationElement) -> bool {
    let Ok(a) = automation() else { return false };
    let Ok(walker) = (unsafe { a.ControlViewWalker() }) else {
        return false;
    };
    let mut current = el.clone();
    for _ in 0..8 {
        if control_type(&current) == UIA_ToolBarControlTypeId {
            return true;
        }
        match unsafe { walker.GetParentElement(&current) } {
            Ok(p) => current = p,
            Err(_) => return false,
        }
    }
    false
}

struct UiaTarget {
    el: Element,
}

impl Target for UiaTarget {
    fn text(&self) -> Result<Text, Error> {
        let el = &self.el.0;
        let role = self.role();
        let toolbar = in_toolbar(el);
        if let Some(s) = selected_text(el) {
            if !s.trim().is_empty() {
                return Ok(Text {
                    value: s,
                    whole_value: false,
                    role,
                    in_toolbar: toolbar,
                });
            }
        }
        if let Some(v) = value_of(el) {
            if !v.trim().is_empty() {
                return Ok(Text {
                    value: v,
                    whole_value: true,
                    role,
                    in_toolbar: toolbar,
                });
            }
        }
        Err(no_target())
    }

    fn role(&self) -> String {
        com();
        role_name(control_type(&self.el.0))
    }

    fn replace(&self, text: String, whole_value: bool) -> Result<(), Error> {
        com();
        // UI Automation sets a whole value only; a selection is replaced by
        // typing or pasting, which Go falls back to.
        if !whole_value {
            return Err(Error::other("UI Automation cannot replace a selection"));
        }
        unsafe {
            let pattern: IUIAutomationValuePattern = self
                .el
                .0
                .GetCurrentPatternAs(UIA_ValuePatternId)
                .map_err(|e| win_err("value pattern", e))?;
            if pattern
                .CurrentIsReadOnly()
                .map(|b| b.as_bool())
                .unwrap_or(true)
            {
                return Err(Error::other("the element is read-only"));
            }
            pattern
                .SetValue(&BSTR::from(text))
                .map_err(|e| win_err("SetValue", e))
        }
    }

    fn select_all(&self) -> Result<(), Error> {
        send_chord(VK_CONTROL, VK_A)
    }
}

// MARK: Processes and windows

/// exe_path is the full path of a process's executable.
fn exe_path(pid: u32) -> Option<String> {
    unsafe {
        let h = OpenProcess(PROCESS_QUERY_LIMITED_INFORMATION, false, pid).ok()?;
        let mut buf = vec![0u16; 1024];
        let mut size = buf.len() as u32;
        let ok =
            QueryFullProcessImageNameW(h, PROCESS_NAME_WIN32, PWSTR(buf.as_mut_ptr()), &mut size)
                .is_ok();
        let _ = CloseHandle(h);
        if !ok {
            return None;
        }
        Some(String::from_utf16_lossy(&buf[..size as usize]))
    }
}

fn wide(s: &str) -> Vec<u16> {
    s.encode_utf16().chain(std::iter::once(0)).collect()
}

/// file_description is the name an executable gives itself, as "Google
/// Chrome" for chrome.exe: what Task Manager shows.
fn file_description(path: &str) -> Option<String> {
    unsafe {
        let wpath = wide(path);
        let size = GetFileVersionInfoSizeW(PCWSTR(wpath.as_ptr()), None);
        if size == 0 {
            return None;
        }
        let mut data = vec![0u8; size as usize];
        GetFileVersionInfoW(
            PCWSTR(wpath.as_ptr()),
            None,
            size,
            data.as_mut_ptr() as *mut c_void,
        )
        .ok()?;
        let mut ptr: *mut c_void = std::ptr::null_mut();
        let mut len = 0u32;
        let key = wide("\\VarFileInfo\\Translation");
        let mut langs: Vec<(u16, u16)> = Vec::new();
        if VerQueryValueW(
            data.as_ptr() as *const c_void,
            PCWSTR(key.as_ptr()),
            &mut ptr,
            &mut len,
        )
        .as_bool()
            && len >= 4
        {
            let pairs = std::slice::from_raw_parts(ptr as *const u16, (len / 2) as usize);
            for pair in pairs.chunks(2) {
                if pair.len() == 2 {
                    langs.push((pair[0], pair[1]));
                }
            }
        }
        langs.push((0x0409, 0x04B0));
        langs.push((0x0409, 0x04E4));
        for (lang, cp) in langs {
            let key = wide(&format!(
                "\\StringFileInfo\\{lang:04x}{cp:04x}\\FileDescription"
            ));
            let mut p: *mut c_void = std::ptr::null_mut();
            let mut n = 0u32;
            if VerQueryValueW(
                data.as_ptr() as *const c_void,
                PCWSTR(key.as_ptr()),
                &mut p,
                &mut n,
            )
            .as_bool()
                && n > 1
            {
                let s = std::slice::from_raw_parts(p as *const u16, n as usize);
                let end = s.iter().position(|&c| c == 0).unwrap_or(s.len());
                let name = String::from_utf16_lossy(&s[..end]).trim().to_string();
                if !name.is_empty() {
                    return Some(name);
                }
            }
        }
        None
    }
}

/// app_info is the app a process is: its name as the user knows it, and its
/// executable's file name, as "chrome.exe", in place of a bundle identifier.
fn app_info(pid: u32) -> App {
    let path = exe_path(pid).unwrap_or_default();
    let exe = path.rsplit(['\\', '/']).next().unwrap_or("").to_string();
    let stem = exe
        .strip_suffix(".exe")
        .or_else(|| exe.strip_suffix(".EXE"))
        .unwrap_or(&exe)
        .to_string();
    let name = if path.is_empty() {
        None
    } else {
        file_description(&path)
    }
    .unwrap_or(stem);
    App {
        pid: pid as i64,
        name,
        bundle_id: exe.to_ascii_lowercase(),
    }
}

fn window_pid(hwnd: HWND) -> u32 {
    let mut pid = 0u32;
    unsafe { GetWindowThreadProcessId(hwnd, Some(&mut pid)) };
    pid
}

fn window_title(hwnd: HWND) -> String {
    unsafe {
        let n = GetWindowTextLengthW(hwnd);
        if n <= 0 {
            return String::new();
        }
        let mut buf = vec![0u16; n as usize + 1];
        let got = GetWindowTextW(hwnd, &mut buf);
        String::from_utf16_lossy(&buf[..got.max(0) as usize])
    }
}

/// app_window reports whether a top-level window is one the taskbar shows:
/// visible, not owned, not a tool window, and not cloaked, as the windows
/// of suspended Store apps are.
fn app_window(hwnd: HWND) -> bool {
    unsafe {
        if !IsWindowVisible(hwnd).as_bool() {
            return false;
        }
        if let Ok(owner) = GetWindow(hwnd, GW_OWNER) {
            if !owner.is_invalid() {
                return false;
            }
        }
        if GetWindowLongW(hwnd, GWL_EXSTYLE) as u32 & WS_EX_TOOLWINDOW.0 != 0 {
            return false;
        }
        let mut cloaked = 0u32;
        if DwmGetWindowAttribute(
            hwnd,
            DWMWA_CLOAKED,
            &mut cloaked as *mut u32 as *mut c_void,
            4,
        )
        .is_ok()
            && cloaked != 0
        {
            return false;
        }
    }
    unsafe { GetWindowTextLengthW(hwnd) > 0 }
}

/// top_windows lists the windows the taskbar shows, front to back.
fn top_windows() -> Vec<HWND> {
    unsafe extern "system" fn collect(hwnd: HWND, lparam: LPARAM) -> BOOL {
        let list = &mut *(lparam.0 as *mut Vec<HWND>);
        if app_window(hwnd) {
            list.push(hwnd);
        }
        BOOL(1)
    }
    let mut list: Vec<HWND> = Vec::new();
    unsafe {
        let _ = EnumWindows(Some(collect), LPARAM(&mut list as *mut Vec<HWND> as isize));
    }
    list
}

/// frame is a window's rectangle on screen without its invisible resize
/// borders, in physical pixels.
fn frame(hwnd: HWND) -> Option<RECT> {
    let mut r = RECT::default();
    unsafe {
        DwmGetWindowAttribute(
            hwnd,
            DWMWA_EXTENDED_FRAME_BOUNDS,
            &mut r as *mut RECT as *mut c_void,
            std::mem::size_of::<RECT>() as u32,
        )
        .ok()?;
    }
    Some(r)
}

/// main_window is the frontmost window of a process the taskbar shows.
fn main_window(pid: u32) -> Option<HWND> {
    let fg = unsafe { GetForegroundWindow() };
    if !fg.is_invalid() && window_pid(fg) == pid {
        return Some(fg);
    }
    top_windows().into_iter().find(|&h| window_pid(h) == pid)
}

// MARK: Simulated input

fn key(vk: VIRTUAL_KEY, up: bool) -> INPUT {
    INPUT {
        r#type: INPUT_KEYBOARD,
        Anonymous: INPUT_0 {
            ki: KEYBDINPUT {
                wVk: vk,
                wScan: 0,
                dwFlags: if up {
                    KEYEVENTF_KEYUP
                } else {
                    KEYBD_EVENT_FLAGS(0)
                },
                time: 0,
                dwExtraInfo: 0,
            },
        },
    }
}

fn unicode(unit: u16, up: bool) -> INPUT {
    INPUT {
        r#type: INPUT_KEYBOARD,
        Anonymous: INPUT_0 {
            ki: KEYBDINPUT {
                wVk: VIRTUAL_KEY(0),
                wScan: unit,
                dwFlags: if up {
                    KEYEVENTF_UNICODE | KEYEVENTF_KEYUP
                } else {
                    KEYEVENTF_UNICODE
                },
                time: 0,
                dwExtraInfo: 0,
            },
        },
    }
}

fn send(inputs: &[INPUT]) -> Result<(), Error> {
    let sent = unsafe { SendInput(inputs, std::mem::size_of::<INPUT>() as i32) };
    if sent as usize != inputs.len() {
        // UIPI refuses input to apps running as administrator.
        return Err(Error::other(
            "SendInput was refused (is the app running as administrator?)",
        ));
    }
    Ok(())
}

/// send_chord presses a key with a modifier, as Ctrl+C.
fn send_chord(modifier: VIRTUAL_KEY, k: VIRTUAL_KEY) -> Result<(), Error> {
    send(&[
        key(modifier, false),
        key(k, false),
        key(k, true),
        key(modifier, true),
    ])
}

fn pressed(vk: VIRTUAL_KEY) -> bool {
    unsafe { GetAsyncKeyState(vk.0 as i32) as u16 & 0x8000 != 0 }
}

// MARK: The clipboard

/// open_clipboard opens the clipboard, which another app may hold for a
/// moment.
fn open_clipboard() -> Result<(), Error> {
    for _ in 0..20 {
        if unsafe { OpenClipboard(None) }.is_ok() {
            return Ok(());
        }
        sleep(Duration::from_millis(10));
    }
    Err(Error::other("the clipboard is in use"))
}

fn read_clipboard_text() -> Option<String> {
    open_clipboard().ok()?;
    let text = unsafe {
        match GetClipboardData(CF_UNICODETEXT.0 as u32) {
            Ok(h) if !h.is_invalid() => {
                let g = HGLOBAL(h.0);
                let p = GlobalLock(g) as *const u16;
                if p.is_null() {
                    None
                } else {
                    let mut n = 0usize;
                    while *p.add(n) != 0 {
                        n += 1;
                    }
                    let s = String::from_utf16_lossy(std::slice::from_raw_parts(p, n));
                    let _ = GlobalUnlock(g);
                    Some(s)
                }
            }
            _ => None,
        }
    };
    unsafe {
        let _ = CloseClipboard();
    }
    text
}

fn write_clipboard_text(text: &str) -> Result<(), Error> {
    let units: Vec<u16> = text.encode_utf16().chain(std::iter::once(0)).collect();
    open_clipboard()?;
    let result = unsafe {
        (|| -> Result<(), Error> {
            EmptyClipboard().map_err(|e| win_err("EmptyClipboard", e))?;
            let g = GlobalAlloc(GMEM_MOVEABLE, units.len() * 2)
                .map_err(|e| win_err("GlobalAlloc", e))?;
            let p = GlobalLock(g) as *mut u16;
            if p.is_null() {
                return Err(Error::other("GlobalLock failed"));
            }
            std::ptr::copy_nonoverlapping(units.as_ptr(), p, units.len());
            let _ = GlobalUnlock(g);
            // The clipboard owns the memory once this succeeds.
            SetClipboardData(CF_UNICODETEXT.0 as u32, Some(HANDLE(g.0)))
                .map_err(|e| win_err("SetClipboardData", e))?;
            Ok(())
        })()
    };
    unsafe {
        let _ = CloseClipboard();
    }
    result
}

// MARK: Browsers

/// address_bar reads the address a browser window shows, from its first
/// edit field, which is the address bar in Chrome, Edge and Firefox.
fn address_bar(hwnd: HWND) -> Option<String> {
    let a = automation().ok()?;
    unsafe {
        let root = a.ElementFromHandle(hwnd).ok()?;
        let cond = a
            .CreatePropertyCondition(
                UIA_ControlTypePropertyId,
                &VARIANT::from(UIA_EditControlTypeId.0),
            )
            .ok()?;
        let edit = root.FindFirst(TreeScope_Descendants, &cond).ok()?;
        let url = text::address_url(&value_of(&edit)?);
        if url.is_empty() {
            None
        } else {
            Some(url)
        }
    }
}

// MARK: System

impl System for WinDesktop {
    // Windows asks no permission to read other apps or simulate input.
    fn trusted(&self, _p: Permission) -> bool {
        true
    }

    fn request_access(&self, _p: Permission) -> Result<bool, Error> {
        Ok(true)
    }

    fn focused_app(&self) -> Result<App, Error> {
        let hwnd = unsafe { GetForegroundWindow() };
        if hwnd.is_invalid() {
            return Err(no_target());
        }
        let pid = window_pid(hwnd);
        if pid == 0 {
            return Err(no_target());
        }
        Ok(app_info(pid))
    }

    fn running_apps(&self) -> Result<Vec<App>, Error> {
        let own = unsafe { GetCurrentProcessId() };
        let mut apps: Vec<App> = Vec::new();
        for hwnd in top_windows() {
            let pid = window_pid(hwnd);
            if pid == 0 || pid == own || apps.iter().any(|a| a.pid == pid as i64) {
                continue;
            }
            let app = app_info(pid);
            // Browsers and editors run several processes: list the app once.
            if app.name.is_empty()
                || apps
                    .iter()
                    .any(|a| !a.bundle_id.is_empty() && a.bundle_id == app.bundle_id)
            {
                continue;
            }
            apps.push(app);
        }
        apps.sort_by_key(|a| a.name.to_lowercase());
        Ok(apps)
    }

    fn find_app(&self, bundle_id: String) -> Result<App, Error> {
        let want = bundle_id.to_ascii_lowercase();
        self.running_apps()?
            .into_iter()
            .find(|a| a.bundle_id == want)
            .ok_or_else(no_target)
    }

    fn window_bounds(&self, pid: i64) -> Result<Bounds, Error> {
        if pid <= 0 {
            return Err(no_target());
        }
        let hwnd = main_window(pid as u32).ok_or_else(no_target)?;
        let r = frame(hwnd).ok_or_else(no_target)?;
        // Pixels to device-independent pixels, which MyGo places windows in.
        let dpi = unsafe { GetDpiForWindow(hwnd) };
        let scale = if dpi == 0 { 1.0 } else { dpi as f64 / 96.0 };
        Ok(Bounds {
            x: r.left as f64 / scale,
            y: r.top as f64 / scale,
            width: (r.right - r.left) as f64 / scale,
            height: (r.bottom - r.top) as f64 / scale,
        })
    }

    fn focused_target(&self, pid: i64) -> Result<Arc<dyn Target>, Error> {
        if pid <= 0 {
            return Err(no_target());
        }
        let a = automation()?;
        // Three tries with a short pause: the app may still be handling the
        // key press that asked for this.
        for attempt in 0..3 {
            if attempt > 0 {
                sleep(Duration::from_millis(100));
            }
            if let Ok(el) = unsafe { a.GetFocusedElement() } {
                return Ok(Arc::new(UiaTarget { el: Element(el) }));
            }
        }
        // Nothing focused: the window itself may answer for a selection.
        let hwnd = main_window(pid as u32).ok_or_else(no_target)?;
        let el = unsafe { a.ElementFromHandle(hwnd) }.map_err(|_| no_target())?;
        Ok(Arc::new(UiaTarget { el: Element(el) }))
    }

    fn copy_selection(&self, _pid: i64) -> Result<String, Error> {
        let before = unsafe { GetClipboardSequenceNumber() };
        send_chord(VK_CONTROL, VK_C)?;
        // Wait for the copy to land: the app may take a moment.
        let deadline = Instant::now() + Duration::from_millis(1500);
        while Instant::now() < deadline {
            if unsafe { GetClipboardSequenceNumber() } != before {
                if let Some(text) = read_clipboard_text() {
                    if !text.is_empty() {
                        return Ok(text);
                    }
                }
            }
            sleep(Duration::from_millis(30));
        }
        Err(DesktopError::NoCopy.into())
    }

    fn type_text(&self, _pid: i64, text: String) -> Result<(), Error> {
        let mut inputs: Vec<INPUT> = Vec::new();
        for ch in text.chars() {
            match ch {
                '\r' => continue,
                // Apps take a line break and a tab as keys, not characters.
                '\n' => {
                    inputs.push(key(VK_RETURN, false));
                    inputs.push(key(VK_RETURN, true));
                }
                '\t' => {
                    inputs.push(key(VK_TAB, false));
                    inputs.push(key(VK_TAB, true));
                }
                _ => {
                    let mut buf = [0u16; 2];
                    for &unit in ch.encode_utf16(&mut buf).iter() {
                        inputs.push(unicode(unit, false));
                        inputs.push(unicode(unit, true));
                    }
                }
            }
        }
        // In chunks, as the macOS implementation types, so a long text does
        // not flood the app's input queue. A chunk boundary never splits a
        // surrogate pair: each pair is two downs then two ups.
        for chunk in inputs.chunks(40) {
            send(chunk)?;
            sleep(Duration::from_millis(4));
        }
        Ok(())
    }

    fn paste_text(&self, _pid: i64, text: String) -> Result<(), Error> {
        write_clipboard_text(&text)?;
        sleep(Duration::from_millis(20));
        send_chord(VK_CONTROL, VK_V)
    }

    fn select_all(&self, _pid: i64) -> Result<(), Error> {
        send_chord(VK_CONTROL, VK_A)
    }

    fn document_url(&self, pid: i64) -> String {
        if pid <= 0 {
            return String::new();
        }
        let app = app_info(pid as u32);
        if !text::is_browser(&app.bundle_id) {
            return String::new();
        }
        main_window(pid as u32)
            .and_then(address_bar)
            .unwrap_or_default()
    }

    fn browser_pages(&self) -> Result<Vec<BrowserPage>, Error> {
        // Windows has no AppleScript to list every tab: each browser window
        // gives the page of its current tab.
        let mut pages = Vec::new();
        for hwnd in top_windows() {
            let app = app_info(window_pid(hwnd));
            if !text::is_browser(&app.bundle_id) {
                continue;
            }
            if let Some(url) = address_bar(hwnd) {
                let title = text::page_title(&window_title(hwnd), &app.name);
                if !pages.iter().any(|p: &BrowserPage| p.url == url) {
                    pages.push(BrowserPage {
                        app: app.name.clone(),
                        title,
                        url,
                    });
                }
            }
        }
        Ok(pages)
    }

    fn mouse_down(&self) -> bool {
        // GetAsyncKeyState reads the physical buttons: with them swapped,
        // the primary one is the right.
        let primary = if unsafe { GetSystemMetrics(SM_SWAPBUTTON) } != 0 {
            VK_RBUTTON
        } else {
            VK_LBUTTON
        };
        pressed(primary)
    }

    fn modifiers_down(&self) -> bool {
        [VK_CONTROL, VK_MENU, VK_SHIFT, VK_LWIN, VK_RWIN]
            .into_iter()
            .any(pressed)
    }

    fn screenshot_active(&self) -> bool {
        // The Snipping Tool's overlay is not told apart yet.
        false
    }

    fn ocr_image(&self, path: String) -> Result<String, Error> {
        com();
        super::ocr::recognize(&path)
    }

    fn screen_capture(&self, path: String) -> Result<(), Error> {
        super::capture::select_region(&path)
    }
}
