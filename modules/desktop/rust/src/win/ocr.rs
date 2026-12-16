//! Reading text off an image with Windows.Media.Ocr, the OCR engine Windows
//! ships with.

use crate::mygo::*;
use crate::text::join_lines;
use windows::core::HSTRING;
use windows::Globalization::Language;
use windows::Graphics::Imaging::{BitmapDecoder, BitmapPixelFormat, SoftwareBitmap};
use windows::Media::Ocr::OcrEngine;
use windows::Storage::{FileAccessMode, StorageFile};

fn fail(what: &str, e: windows::core::Error) -> Error {
    Error::other(format!("{what}: {e}"))
}

/// engine is the English engine when Windows has English's OCR, as it does
/// with an English language pack, and otherwise the engine of the user's
/// languages, which reads Latin letters too.
fn engine() -> Result<OcrEngine, Error> {
    if let Ok(lang) = Language::CreateLanguage(&HSTRING::from("en-US")) {
        if OcrEngine::IsLanguageSupported(&lang).unwrap_or(false) {
            if let Ok(e) = OcrEngine::TryCreateFromLanguage(&lang) {
                return Ok(e);
            }
        }
    }
    OcrEngine::TryCreateFromUserProfileLanguages().map_err(|_| {
        Error::other(
            "Windows has no OCR language installed: add English in Settings > Time & language",
        )
    })
}

pub fn recognize(path: &str) -> Result<String, Error> {
    let file = StorageFile::GetFileFromPathAsync(&HSTRING::from(path))
        .and_then(|op| op.get())
        .map_err(|e| fail("open the image", e))?;
    let stream = file
        .OpenAsync(FileAccessMode::Read)
        .and_then(|op| op.get())
        .map_err(|e| fail("read the image", e))?;
    let decoder = BitmapDecoder::CreateAsync(&stream)
        .and_then(|op| op.get())
        .map_err(|e| fail("decode the image", e))?;
    let mut bitmap = decoder
        .GetSoftwareBitmapAsync()
        .and_then(|op| op.get())
        .map_err(|e| fail("decode the image", e))?;
    if bitmap.BitmapPixelFormat().ok() != Some(BitmapPixelFormat::Bgra8) {
        bitmap = SoftwareBitmap::Convert(&bitmap, BitmapPixelFormat::Bgra8)
            .map_err(|e| fail("convert the image", e))?;
    }
    let max = OcrEngine::MaxImageDimension().unwrap_or(10000) as i32;
    let (w, h) = (
        bitmap.PixelWidth().unwrap_or(0),
        bitmap.PixelHeight().unwrap_or(0),
    );
    if w > max || h > max {
        return Err(Error::other(format!(
            "the image is {w}x{h}; OCR reads at most {max} pixels a side"
        )));
    }
    let engine = engine()?;
    let result = engine
        .RecognizeAsync(&bitmap)
        .and_then(|op| op.get())
        .map_err(|e| fail("recognize the text", e))?;
    let lines = result.Lines().map_err(|e| fail("read the lines", e))?;
    let mut texts = Vec::new();
    for line in lines {
        if let Ok(t) = line.Text() {
            texts.push(t.to_string());
        }
    }
    Ok(join_lines(texts))
}
