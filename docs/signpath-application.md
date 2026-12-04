# Applying to SignPath Foundation

This document is the working file for TransReader's application to
[SignPath Foundation](https://signpath.org/). It records the answers to the
application form, the repository changes the application depends on, and the
steps to take after approval. It is not itself the application; the form is
submitted by the maintainer at <https://signpath.org/apply>.

## Current status

| Requirement | Status |
| --- | --- |
| Public source repository | Yes: <https://github.com/SongRunqi/transreader-mygo> |
| OSI-approved license for all components | Added `LICENSE` (MIT). Dependencies are MIT, BSD and Apache-2.0; icons are Bootstrap Icons (MIT). |
| No proprietary components | The app is self-contained Go, with a Swift module for macOS and a Rust module planned for Windows. The legacy Python version is not part of the build. |
| Actively maintained | Yes; commits and releases are recent. |
| Already released in the form to be signed | **Not yet for Windows.** macOS releases exist (v0.1.0–v0.1.2); a Windows build is the next milestone. |
| Documented | `README.md`, `PRIVACY.md`, and `docs/code-signing-policy.md`. |
| Verifiable build | The release workflow builds from a tag on GitHub-hosted runners; no binaries are committed. |
| Reputation | The app has a public download page and three macOS releases, but the repository is new and has few stars. |
| MFA | The maintainer must confirm that GitHub 2FA is enabled before applying. |

**Recommendation:** finish the Windows milestone and publish at least one
public Windows prerelease first. SignPath explicitly asks for a project that
is already released in the form to be signed, and for executables it also
looks for verifiable reputation. Applying on day one of the Windows port is
likely to be declined; applying right after the first Windows release has a
much better chance. The repository work below can be done now.

## Application form answers

Use these values when filling in <https://signpath.org/apply>:

| Field | Value |
| --- | --- |
| Project name | TransReader |
| Project website / home page | <https://github.com/SongRunqi/transreader-mygo> |
| Source repository | <https://github.com/SongRunqi/transreader-mygo> |
| License | MIT (third-party notices: `icons/LICENSE`; Go modules are MIT, BSD and Apache-2.0) |
| Primary maintainer | SongRunqi (<https://github.com/SongRunqi>) |
| Code signing policy URL | <https://github.com/SongRunqi/transreader-mygo/blob/main/docs/code-signing-policy.md> |
| Privacy policy URL | <https://github.com/SongRunqi/transreader-mygo/blob/main/PRIVACY.md> |
| Download page | <https://github.com/SongRunqi/transreader-releases> |
| Build system | GitHub Actions, GitHub-hosted runners (`windows-latest`) |
| Artifacts to sign | Windows installer `transreader-setup-<version>-amd64.exe`; later `TransReader.exe` and `Desktop.dll` |
| Release process | Tag `v<version>`; workflow checks the tag, `mygo.json` version and `CHANGELOG.md`; builds, submits to SignPath, publishes only signed artifacts |

Short description for the form:

> TransReader is a free, open-source macOS and Windows reading assistant. It
> translates selected text, explains sentence structure, looks up words, and
> helps users write in English. The app is written in Go with a native UI; it
> has no telemetry and stores all user data locally. Windows builds are new
> and currently show SmartScreen warnings, which is why we are applying for
> OSS code signing.

## Before submitting

1. Push `LICENSE`, `PRIVACY.md`, `docs/code-signing-policy.md` and the README
   section to `main`.
2. Add the same “Code signing policy” link to the download page
   (`SongRunqi/transreader-releases` README), because SignPath asks for it on
   the home page and on download/release pages.
3. Enable GitHub 2FA for the maintainer account, and enable it for SignPath
   after approval.
4. Finish the Windows build (at least the text core) and publish a Windows
   prerelease with a working installer. The release should be built by the
   public workflow, not uploaded by hand.
5. Check that the Windows executable carries `ProductName=TransReader` and a
   `ProductVersion` equal to `mygo.json`'s version. MyGo writes these for the
   app executable; a Rust DLL needs a `VERSIONINFO` resource (see below).
6. Add a build workflow that uploads the unsigned artifact with
   `actions/upload-artifact` before submitting it, since SignPath verifies the
   artifact's origin through GitHub.

## After approval

SignPath will provide an organization ID and the slugs for the project,
signing policy and artifact configuration. Store them as repository variables,
and the API token as a secret:

| Name | Kind | Value |
| --- | --- | --- |
| `SIGNPATH_API_TOKEN` | secret | API token for a user with submitter permission |
| `SIGNPATH_ORGANIZATION_ID` | variable | organization ID |
| `SIGNPATH_PROJECT_SLUG` | variable | project slug |
| `SIGNPATH_SIGNING_POLICY_SLUG` | variable | signing policy slug |
| `SIGNPATH_ARTIFACT_CONFIGURATION_SLUG` | variable | artifact configuration slug |

Then add a Windows job to `.github/workflows/release.yml` along these lines:

```yaml
build-windows:
  needs: draft
  runs-on: windows-latest
  steps:
    - uses: actions/checkout@v7
    - uses: actions/setup-go@v7
      with: { go-version-file: go.mod, cache: true }
    - uses: dtolnay/rust-toolchain@stable
    - run: go tool mygo build -platform windows/amd64

    - name: Upload unsigned installer
      id: upload-unsigned
      uses: actions/upload-artifact@v4
      with:
        name: transreader-windows-unsigned
        path: build/windows-amd64/transreader-setup-*.exe

    - name: Sign with SignPath
      uses: signpath/github-action-submit-signing-request@v3
      with:
        api-token: ${{ secrets.SIGNPATH_API_TOKEN }}
        organization-id: ${{ vars.SIGNPATH_ORGANIZATION_ID }}
        project-slug: ${{ vars.SIGNPATH_PROJECT_SLUG }}
        signing-policy-slug: ${{ vars.SIGNPATH_SIGNING_POLICY_SLUG }}
        artifact-configuration-slug: ${{ vars.SIGNPATH_ARTIFACT_CONFIGURATION_SLUG }}
        github-artifact-id: ${{ steps.upload-unsigned.outputs.artifact-id }}
        wait-for-completion: true
        output-artifact-directory: build/windows-amd64/signed

    - name: Upload signed installer
      env:
        GH_TOKEN: ${{ github.token }}
      run: gh release upload "$GITHUB_REF_NAME" build/windows-amd64/signed/*.exe --clobber
```

The workflow permissions need `actions: read` and `contents: write` for the
artifact download and the release upload.

### Artifact configuration

Start with the installer alone. SignPath cannot sign a file inside an NSIS
installer, so the first configuration is a single PE file:

```xml
<artifact-configuration xmlns="http://signpath.io/artifact-configuration/v1">
  <zip-file>
    <pe-file path="*-setup-*.exe" product-name="TransReader" product-version="${version}">
      <authenticode-sign />
    </pe-file>
  </zip-file>
</artifact-configuration>
```

The GitHub artifact is a ZIP, hence the `<zip-file>` root. Pass `version` as a
signing-request parameter from the workflow.

Signing `TransReader.exe` and `Desktop.dll` as well needs a second pass: they
must be signed **before** the installer embeds them, otherwise the copies
inside the installer are unsigned. MyGo signs files during the build through
`windows.signCommand`, which is a synchronous command per file; the SignPath
GitHub action is a per-workflow step, not a per-file command. Two practical
options are:

1. Ship and sign only the installer first (recommended for the first
   release). SmartScreen checks the downloaded installer, which is what users
   double-click.
2. Add a small `signCommand` wrapper that calls the SignPath PowerShell
   `Submit-SigningRequest` for each file during `mygo build`. This needs
   confirmation from SignPath that API-based uploads are allowed for the OSS
   subscription; the GitHub connector path is the one their OSS policy
   describes.

For option 2, the Rust `Desktop.dll` also needs a `VERSIONINFO` resource with
the same product name and version; add it in `build.rs` (`winres` or
`embed-resource`) before listing the DLL in the artifact configuration.

## If the application is declined

SignPath's acceptance is discretionary, especially for a new executable
project with little public reputation. The fallbacks are:

- **Certum Open Source Code Signing** (about €25–49/year, free for selected
  projects), with the certificate issued to the project.
- **Certum individual OV** (about ¥600–800/year through a Chinese reseller),
  which is the simplest paid route for a China-based individual.
- Ship unsigned with a clear SmartScreen note in the download page, plus
  SHA-256 checksums, and reapply to SignPath after the project has more
  releases and users.
