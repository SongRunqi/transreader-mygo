//! Text helpers of the Windows implementation that need no Windows API.

/// join_lines merges the lines OCR read, undoing the hyphenation of words
/// broken across lines, as the Swift implementation does.
#[allow(dead_code)]
pub fn join_lines<I: IntoIterator<Item = String>>(lines: I) -> String {
    let mut merged: Vec<String> = Vec::new();
    let mut carry = String::new();
    for raw in lines {
        let mut line = raw.trim().to_string();
        if line.is_empty() {
            continue;
        }
        if !carry.is_empty() {
            let lower = line
                .chars()
                .next()
                .map(|c| c.is_lowercase())
                .unwrap_or(false);
            line = if lower {
                format!("{carry}{line}")
            } else {
                format!("{carry}-{line}")
            };
            carry.clear();
        }
        if line.ends_with('-') && !line.ends_with("--") {
            line.pop();
            carry = line;
        } else {
            merged.push(line);
        }
    }
    if !carry.is_empty() {
        merged.push(carry);
    }
    merged.join("\n")
}

/// address_url turns what a browser's address bar shows into a URL: Chrome
/// and Edge leave out "https://", which the URL exclusion patterns may name.
#[allow(dead_code)]
pub fn address_url(shown: &str) -> String {
    let s = shown.trim();
    if s.is_empty() || s.contains(char::is_whitespace) {
        return String::new();
    }
    if s.contains("://") || s.starts_with("about:") || s.starts_with("file:") {
        return s.to_string();
    }
    // A bare host or path, as "github.com/x": what a search would be has no
    // dot before its first slash.
    let host = s.split('/').next().unwrap_or("");
    if !host.contains('.') && !host.starts_with("localhost") {
        return String::new();
    }
    format!("https://{s}")
}

/// page_title takes the browser's name off a window title, as
/// "Docs - Google Chrome" or "Docs and 3 more pages - Personal - Microsoft Edge".
#[allow(dead_code)]
pub fn page_title(window_title: &str, browser: &str) -> String {
    let mut t = window_title.trim();
    for suffix in [
        "Google Chrome",
        "Microsoft Edge",
        "Mozilla Firefox",
        browser,
        "Brave",
        "Vivaldi",
        "Opera",
    ] {
        if suffix.is_empty() {
            continue;
        }
        if let Some(rest) = t.strip_suffix(suffix) {
            t = rest.trim_end().trim_end_matches(['-', '—', '–']).trim_end();
            break;
        }
    }
    t.to_string()
}

/// is_browser reports whether an executable is a browser whose address bar
/// UI Automation reads.
#[allow(dead_code)]
pub fn is_browser(exe: &str) -> bool {
    matches!(
        exe.to_ascii_lowercase().as_str(),
        "chrome.exe"
            | "msedge.exe"
            | "brave.exe"
            | "vivaldi.exe"
            | "opera.exe"
            | "chromium.exe"
            | "firefox.exe"
            | "arc.exe"
            | "thorium.exe"
    )
}

#[cfg(test)]
mod tests {
    use super::*;

    #[test]
    fn joins_hyphenated_words() {
        let lines = ["The quick bro-", "wn fox", "", "self-", "Made"].map(String::from);
        assert_eq!(join_lines(lines), "The quick brown fox\nself-Made");
    }

    #[test]
    fn address_bar_values() {
        assert_eq!(
            address_url("github.com/SongRunqi"),
            "https://github.com/SongRunqi"
        );
        assert_eq!(address_url("http://x.org"), "http://x.org");
        assert_eq!(address_url("how to cook rice"), "");
        assert_eq!(address_url("localhost:3000/a"), "https://localhost:3000/a");
        assert_eq!(address_url(""), "");
    }

    #[test]
    fn titles() {
        assert_eq!(page_title("Docs - Google Chrome", "Google Chrome"), "Docs");
        assert_eq!(page_title("Rust — Mozilla Firefox", "Firefox"), "Rust");
        assert_eq!(page_title("Plain", "Microsoft Edge"), "Plain");
    }
}
