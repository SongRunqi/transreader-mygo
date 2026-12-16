//! Everything that calls Windows: built only for Windows. The rest of the
//! crate (the generated bindings and the text helpers) builds anywhere.

mod capture;
mod desktop;
mod ocr;

pub use desktop::WinDesktop;
