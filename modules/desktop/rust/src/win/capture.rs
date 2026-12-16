//! A region picker over a still of the screen, as macOS's screencapture -i
//! is: the screen dims, a drag selects a rectangle at full brightness, and
//! letting go saves it as a PNG. Escape, a right click or switching away
//! cancels it.

use crate::mygo::*;
use std::cell::RefCell;
use std::ffi::c_void;

use windows::core::{w, PCWSTR};
use windows::Win32::Foundation::{COLORREF, HWND, LPARAM, LRESULT, RECT, WPARAM};
use windows::Win32::Graphics::Gdi::*;
use windows::Win32::System::LibraryLoader::GetModuleHandleW;
use windows::Win32::UI::HiDpi::{
    SetThreadDpiAwarenessContext, DPI_AWARENESS_CONTEXT_PER_MONITOR_AWARE_V2,
};
use windows::Win32::UI::Input::KeyboardAndMouse::{ReleaseCapture, SetCapture, VK_ESCAPE};
use windows::Win32::UI::WindowsAndMessaging::*;

/// A still of the virtual screen: every display, in physical pixels.
struct Still {
    x: i32,
    y: i32,
    w: i32,
    h: i32,
    /// BGRA, top-down.
    pixels: Vec<u8>,
}

struct State {
    bright: HDC,
    dim: HDC,
    border: HBRUSH,
    anchor: Option<(i32, i32)>,
    sel: Option<RECT>,
    done: bool,
    result: Option<RECT>,
}

thread_local! {
    static STATE: RefCell<Option<State>> = const { RefCell::new(None) };
}

fn grab() -> Result<Still, Error> {
    unsafe {
        let x = GetSystemMetrics(SM_XVIRTUALSCREEN);
        let y = GetSystemMetrics(SM_YVIRTUALSCREEN);
        let w = GetSystemMetrics(SM_CXVIRTUALSCREEN);
        let h = GetSystemMetrics(SM_CYVIRTUALSCREEN);
        if w <= 0 || h <= 0 {
            return Err(Error::other("no display to capture"));
        }
        let screen = GetDC(None);
        let mem = CreateCompatibleDC(Some(screen));
        let bitmap = CreateCompatibleBitmap(screen, w, h);
        let old = SelectObject(mem, bitmap.into());
        let copied = BitBlt(mem, 0, 0, w, h, Some(screen), x, y, SRCCOPY | CAPTUREBLT);
        SelectObject(mem, old);
        let mut info = bitmap_info(w, h);
        let mut pixels = vec![0u8; (w as usize) * (h as usize) * 4];
        let lines = GetDIBits(
            mem,
            bitmap,
            0,
            h as u32,
            Some(pixels.as_mut_ptr() as *mut c_void),
            &mut info,
            DIB_RGB_COLORS,
        );
        let _ = DeleteObject(bitmap.into());
        let _ = DeleteDC(mem);
        ReleaseDC(None, screen);
        copied.map_err(|e| Error::other(format!("capture the screen: {e}")))?;
        if lines == 0 {
            return Err(Error::other("capture the screen: GetDIBits failed"));
        }
        Ok(Still { x, y, w, h, pixels })
    }
}

fn bitmap_info(w: i32, h: i32) -> BITMAPINFO {
    BITMAPINFO {
        bmiHeader: BITMAPINFOHEADER {
            biSize: std::mem::size_of::<BITMAPINFOHEADER>() as u32,
            biWidth: w,
            biHeight: -h, // top-down
            biPlanes: 1,
            biBitCount: 32,
            biCompression: BI_RGB.0,
            ..Default::default()
        },
        ..Default::default()
    }
}

/// memory_dc is a device context holding pixels, to paint the window from.
fn memory_dc(w: i32, h: i32, pixels: &[u8]) -> Result<(HDC, HBITMAP), Error> {
    unsafe {
        let screen = GetDC(None);
        let dc = CreateCompatibleDC(Some(screen));
        ReleaseDC(None, screen);
        let info = bitmap_info(w, h);
        let mut bits: *mut c_void = std::ptr::null_mut();
        let bitmap = CreateDIBSection(Some(dc), &info, DIB_RGB_COLORS, &mut bits, None, 0)
            .map_err(|e| Error::other(format!("CreateDIBSection: {e}")))?;
        std::ptr::copy_nonoverlapping(pixels.as_ptr(), bits as *mut u8, pixels.len());
        SelectObject(dc, bitmap.into());
        Ok((dc, bitmap))
    }
}

fn lparam_point(l: LPARAM) -> (i32, i32) {
    (
        (l.0 & 0xffff) as u16 as i16 as i32,
        ((l.0 >> 16) & 0xffff) as u16 as i16 as i32,
    )
}

fn rect_of(a: (i32, i32), b: (i32, i32)) -> RECT {
    RECT {
        left: a.0.min(b.0),
        top: a.1.min(b.1),
        right: a.0.max(b.0) + 1,
        bottom: a.1.max(b.1) + 1,
    }
}

fn grow(r: RECT, by: i32) -> RECT {
    RECT {
        left: r.left - by,
        top: r.top - by,
        right: r.right + by,
        bottom: r.bottom + by,
    }
}

fn union(a: Option<RECT>, b: Option<RECT>) -> Option<RECT> {
    match (a, b) {
        (Some(a), Some(b)) => Some(RECT {
            left: a.left.min(b.left),
            top: a.top.min(b.top),
            right: a.right.max(b.right),
            bottom: a.bottom.max(b.bottom),
        }),
        (a, None) => a,
        (None, b) => b,
    }
}

fn finish(hwnd: HWND, result: Option<RECT>) {
    STATE.with(|s| {
        if let Some(st) = s.borrow_mut().as_mut() {
            st.done = true;
            st.result = result;
        }
    });
    unsafe {
        let _ = ReleaseCapture();
        let _ = ShowWindow(hwnd, SW_HIDE);
    }
}

unsafe extern "system" fn wndproc(hwnd: HWND, msg: u32, wparam: WPARAM, lparam: LPARAM) -> LRESULT {
    match msg {
        WM_ERASEBKGND => LRESULT(1),
        WM_PAINT => {
            let mut ps = PAINTSTRUCT::default();
            let hdc = BeginPaint(hwnd, &mut ps);
            let area = ps.rcPaint;
            STATE.with(|s| {
                if let Some(st) = s.borrow().as_ref() {
                    let (w, h) = (area.right - area.left, area.bottom - area.top);
                    if let Some(sel) = st.sel {
                        let saved = SaveDC(hdc);
                        ExcludeClipRect(hdc, sel.left, sel.top, sel.right, sel.bottom);
                        let _ = BitBlt(
                            hdc,
                            area.left,
                            area.top,
                            w,
                            h,
                            Some(st.dim),
                            area.left,
                            area.top,
                            SRCCOPY,
                        );
                        let _ = RestoreDC(hdc, saved);
                        let _ = BitBlt(
                            hdc,
                            sel.left,
                            sel.top,
                            sel.right - sel.left,
                            sel.bottom - sel.top,
                            Some(st.bright),
                            sel.left,
                            sel.top,
                            SRCCOPY,
                        );
                        FrameRect(hdc, &grow(sel, 1), st.border);
                    } else {
                        let _ = BitBlt(
                            hdc,
                            area.left,
                            area.top,
                            w,
                            h,
                            Some(st.dim),
                            area.left,
                            area.top,
                            SRCCOPY,
                        );
                    }
                }
            });
            let _ = EndPaint(hwnd, &ps);
            LRESULT(0)
        }
        WM_LBUTTONDOWN => {
            let p = lparam_point(lparam);
            STATE.with(|s| {
                if let Some(st) = s.borrow_mut().as_mut() {
                    st.anchor = Some(p);
                    st.sel = None;
                }
            });
            SetCapture(hwnd);
            LRESULT(0)
        }
        WM_MOUSEMOVE => {
            let p = lparam_point(lparam);
            let dirty = STATE.with(|s| {
                let mut b = s.borrow_mut();
                let st = b.as_mut()?;
                let anchor = st.anchor?;
                let old = st.sel;
                let new = rect_of(anchor, p);
                st.sel = Some(new);
                union(old, Some(new)).map(|r| grow(r, 3))
            });
            if let Some(r) = dirty {
                let _ = InvalidateRect(Some(hwnd), Some(&r), false);
            }
            LRESULT(0)
        }
        WM_LBUTTONUP => {
            let sel = STATE.with(|s| s.borrow().as_ref().and_then(|st| st.sel));
            match sel {
                // A click without a drag selects nothing.
                Some(r) if r.right - r.left > 3 && r.bottom - r.top > 3 => finish(hwnd, Some(r)),
                _ => finish(hwnd, None),
            }
            LRESULT(0)
        }
        WM_RBUTTONDOWN => {
            finish(hwnd, None);
            LRESULT(0)
        }
        WM_KEYDOWN if wparam.0 == VK_ESCAPE.0 as usize => {
            finish(hwnd, None);
            LRESULT(0)
        }
        WM_ACTIVATE if (wparam.0 & 0xffff) as u32 == WA_INACTIVE => {
            finish(hwnd, None);
            LRESULT(0)
        }
        _ => DefWindowProcW(hwnd, msg, wparam, lparam),
    }
}

/// select_region lets the user pick a part of the screen and saves it at
/// path as a PNG.
pub fn select_region(path: &str) -> Result<(), Error> {
    // Physical pixels throughout: the still, the window and the mouse.
    let previous =
        unsafe { SetThreadDpiAwarenessContext(DPI_AWARENESS_CONTEXT_PER_MONITOR_AWARE_V2) };
    let result = pick(path);
    unsafe {
        if !previous.is_invalid() {
            SetThreadDpiAwarenessContext(previous);
        }
    }
    result
}

fn pick(path: &str) -> Result<(), Error> {
    let still = grab()?;
    let dimmed: Vec<u8> = still
        .pixels
        .chunks_exact(4)
        .flat_map(|p| {
            [
                (p[0] as u16 * 9 / 20) as u8,
                (p[1] as u16 * 9 / 20) as u8,
                (p[2] as u16 * 9 / 20) as u8,
                255,
            ]
        })
        .collect();
    let (bright, bright_bmp) = memory_dc(still.w, still.h, &still.pixels)?;
    let (dim, dim_bmp) = memory_dc(still.w, still.h, &dimmed)?;
    drop(dimmed);

    let picked = unsafe {
        let instance =
            GetModuleHandleW(None).map_err(|e| Error::other(format!("GetModuleHandle: {e}")))?;
        let class = w!("TransReaderRegionPicker");
        let wc = WNDCLASSEXW {
            cbSize: std::mem::size_of::<WNDCLASSEXW>() as u32,
            lpfnWndProc: Some(wndproc),
            hInstance: instance.into(),
            hCursor: LoadCursorW(None, IDC_CROSS).unwrap_or_default(),
            lpszClassName: class,
            ..Default::default()
        };
        // A second capture finds the class registered by the first.
        RegisterClassExW(&wc);

        STATE.with(|s| {
            *s.borrow_mut() = Some(State {
                bright,
                dim,
                border: CreateSolidBrush(COLORREF(0x00FF840A)), // #0A84FF, as BGR
                anchor: None,
                sel: None,
                done: false,
                result: None,
            })
        });

        let hwnd = CreateWindowExW(
            WS_EX_TOPMOST | WS_EX_TOOLWINDOW,
            class,
            PCWSTR::null(),
            WS_POPUP,
            still.x,
            still.y,
            still.w,
            still.h,
            None,
            None,
            Some(instance.into()),
            None,
        );
        let picked = match hwnd {
            Ok(hwnd) => {
                let _ = ShowWindow(hwnd, SW_SHOW);
                let _ = SetForegroundWindow(hwnd);
                let mut msg = MSG::default();
                loop {
                    let done =
                        STATE.with(|s| s.borrow().as_ref().map(|st| st.done).unwrap_or(true));
                    if done {
                        break;
                    }
                    if GetMessageW(&mut msg, None, 0, 0).0 <= 0 {
                        break;
                    }
                    let _ = TranslateMessage(&msg);
                    DispatchMessageW(&msg);
                }
                let _ = DestroyWindow(hwnd);
                Ok(STATE.with(|s| s.borrow().as_ref().and_then(|st| st.result)))
            }
            Err(e) => Err(Error::other(format!("CreateWindowEx: {e}"))),
        };
        if let Some(st) = STATE.with(|s| s.borrow_mut().take()) {
            let _ = DeleteObject(st.border.into());
        }
        let _ = DeleteDC(bright);
        let _ = DeleteDC(dim);
        let _ = DeleteObject(bright_bmp.into());
        let _ = DeleteObject(dim_bmp.into());
        picked?
    };

    let Some(r) = picked else {
        return Err(DesktopError::CaptureCanceled.into());
    };
    save_png(&still, r, path)
}

fn save_png(still: &Still, r: RECT, path: &str) -> Result<(), Error> {
    let left = r.left.clamp(0, still.w);
    let top = r.top.clamp(0, still.h);
    let right = r.right.clamp(0, still.w);
    let bottom = r.bottom.clamp(0, still.h);
    let (w, h) = ((right - left) as u32, (bottom - top) as u32);
    if w == 0 || h == 0 {
        return Err(DesktopError::CaptureCanceled.into());
    }
    let mut rgb = Vec::with_capacity((w * h * 3) as usize);
    for y in top..bottom {
        let row = (y as usize * still.w as usize + left as usize) * 4;
        for px in still.pixels[row..row + w as usize * 4].chunks_exact(4) {
            rgb.extend_from_slice(&[px[2], px[1], px[0]]);
        }
    }
    let file =
        std::fs::File::create(path).map_err(|e| Error::other(format!("create {path}: {e}")))?;
    let mut enc = png::Encoder::new(std::io::BufWriter::new(file), w, h);
    enc.set_color(png::ColorType::Rgb);
    enc.set_depth(png::BitDepth::Eight);
    let mut writer = enc
        .write_header()
        .map_err(|e| Error::other(format!("PNG: {e}")))?;
    writer
        .write_image_data(&rgb)
        .map_err(|e| Error::other(format!("PNG: {e}")))?;
    Ok(())
}
