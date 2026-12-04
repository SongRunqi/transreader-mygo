# Privacy policy

TransReader is a local desktop application. It has no account system, no
analytics, no crash reporting, and no telemetry. This policy describes the
data the app stores on your computer and the network requests it makes.

## Data stored on your computer

Everything below stays in `~/.transreader/` on macOS and Linux, or
`%USERPROFILE%\.transreader\` on Windows, unless you delete it:

- `config.json`: your provider choice, API keys, model names, shortcuts,
  display mode, proxy settings and monitored or excluded apps and URLs.
- `vocab.canvas`: the words you saved.
- `translations.db`: translations, lookups and reading history (SQLite), plus
  the learning records the CLI writes: diagnoses, lessons, quizzes, answers and,
  when you turn it on in settings, grammar corrections made by the writing assist.
- `app.log`: a local diagnostic log, rotated when it grows past 4 MB.
- `~/.agents/skills/transreader-coach/` (and links from your agent
  directories): the bundled skill, installed only when you run `transreader
  setup` or the menu command.
- `~/.transreader/skill-state.json` and `skill-backups/`: the last skill update
  check, a pin, and the previous skill version kept for rollback.

API keys are stored in plain text in `config.json`, as the previous Python
version did. Protect the file with the permissions of your user account.

## Network requests

TransReader only contacts another system when you ask it to do something:

| Destination | When | What is sent |
| --- | --- | --- |
| The AI provider you chose (DeepSeek, MiniMax, GLM, Kimi or a custom OpenAI-compatible endpoint) | You translate text, look up a word that the dictionary does not answer, or run the writing assist | The text you selected or typed, and the app's prompt. Screenshots are **not** uploaded; only the recognized text is sent. |
| Youdao dictionary | You look up a word | The word being looked up |
| GitHub Releases (`github.com/SongRunqi/transreader-mygo`) | The app checks for updates | Standard HTTP request metadata; no text from your documents |
| GitHub (`raw.githubusercontent.com` and release assets) | You run `transreader skill check` or `skill update` | The request for the skill manifest or archive; no history or text |
| Your proxy, if you enable one | Any of the requests above | The same request, routed through the proxy you configured |

The provider's own privacy policy applies to the text it receives. Do not
translate confidential text with a provider you do not trust.

## Screenshots and OCR

Region capture and OCR run locally: macOS uses Vision, and Windows uses
`Windows.Media.Ocr`. The image stays in the system temporary directory and
is not uploaded. Only the text produced by OCR is sent to the provider, and
only when you ask for a translation.

## Clipboard

When you enable clipboard translation, the selection monitor polls the
clipboard and translates new text it finds. When selection monitoring needs a
fallback after you select text, the app sends the target app's copy shortcut
and reads the copied text. The app does not read the clipboard for any other
purpose, and it does not keep a history of clipboard contents.

## Command line

The same executable can run as `transreader`. It reads and writes the same
local files, prints JSON to the terminal, and makes the same provider requests
as the window. It has no network listener.

## Local HTTP API

The app serves `127.0.0.1` on the port in your settings (15487 by default)
for the PopClip extension and for `transreader://` links. The endpoints can
translate text and report status. They are bound to the loopback interface
and are not reachable from other machines; any program running as your user
can call them.

## Notifications and permissions

Notifications are local system notifications. macOS accessibility and screen
recording permissions are used only to read selected text, write text back,
and capture the region you select. Windows does not require a comparable
permission for these features.

## Children

The app is a general-purpose reading and translation tool and is not directed
at children.

## Changes and contact

Changes to this policy are published in this repository. Questions can be
opened as an issue at
<https://github.com/SongRunqi/transreader-mygo/issues>.
