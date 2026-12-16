//! The implementation of package desktop for Windows: UI Automation reads the
//! selection, SendInput simulates keystrokes, the Win32 clipboard holds what
//! is copied, a region picker of its own captures the screen and
//! Windows.Media.Ocr reads it. macOS uses the Swift implementation instead.
//!
//! Built for another platform, such as Linux under go test, the module has
//! no system: NewSystem reports that it is unsupported.

mod mygo;

/// The Windows implementation, in win/: the desktop, the region picker and
/// OCR.
#[cfg(windows)]
mod win;

/// Helpers that need no Windows API, tested on any platform.
mod text;

use mygo::*;
use std::sync::Arc;

#[cfg(windows)]
pub fn make_system() -> Result<Arc<dyn System>, Error> {
    Ok(Arc::new(win::WinDesktop))
}

#[cfg(not(windows))]
pub fn make_system() -> Result<Arc<dyn System>, Error> {
    Err(Error::Unsupported)
}
