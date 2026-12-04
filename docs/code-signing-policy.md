# Code signing policy

**Free code signing provided by SignPath.io, certificate by SignPath Foundation.**

This policy covers the Windows builds of TransReader. Only binaries built by
the public GitHub Actions workflow in this repository, from the commit a
release tag points at, are submitted for signing. No binary is uploaded or
signed by hand.

## Team roles

The project currently has one maintainer.

| Role | Members |
| --- | --- |
| Committers and reviewers | [@SongRunqi](https://github.com/SongRunqi) |
| Approvers | [@SongRunqi](https://github.com/SongRunqi) |

- All maintainers use multi-factor authentication for GitHub and SignPath.
- Changes from outside contributors arrive as pull requests and are reviewed
  by a committer before they are merged.
- Every signing request is approved manually by an Approver after checking
  the tag, the version in `mygo.json`, the changelog entry, and the artifact
  the workflow produced.
- The approver is the person responsible for the release and owns the source
  repository.

## Build and release process

1. The version in `mygo.json` and the matching `## <version>` section in
   `CHANGELOG.md` are updated and committed.
2. A tag `v<version>` is pushed. `.github/workflows/release.yml` checks that
   the tag, the version and the changelog agree, then creates a draft GitHub
   release.
3. The Windows job runs on a GitHub-hosted `windows-latest` runner and builds
   the app from that tag with:

   ```sh
   go tool mygo build -platform windows/amd64
   ```

   The build produces the application files and the NSIS installer
   `transreader-setup-<version>-amd64.exe`, all named and versioned from
   `mygo.json`.
4. The installer is uploaded as a GitHub Actions artifact with
   `actions/upload-artifact`, so GitHub records the artifact and its origin.
   The workflow submits it to SignPath with
   `signpath/github-action-submit-signing-request`. SignPath verifies that the
   artifact came from this repository and this workflow, and an Approver
   approves the request manually.
5. The signed installer is downloaded and attached to the GitHub release.
   Update archives are signed with the app's own update key, which is
   independent of Authenticode.
6. The draft release is published. Installed apps update from it.

All jobs that lead up to a signing request run on GitHub-hosted runners. The
build does not use self-hosted runners, secrets other than the SignPath API
token and the update key, or binaries committed to the repository.

## What is signed

- `transreader-setup-<version>-amd64.exe`

The application files inside the installer are built from the same tagged
commit. They are not separately Authenticode-signed in the first release;
code signing coverage may be extended to `TransReader.exe` and the Windows
native module in a later release, once the build can sign them before the
installer embeds them.

All signed PE files carry the product name `TransReader` and the same product
version as the release. The SignPath artifact configuration enforces these
metadata values.

## Privacy

See [PRIVACY.md](../PRIVACY.md). The app has no telemetry. Text is sent only
to the provider the user configures, and only when the user asks for a
translation or lookup.

## Contact

Questions about this policy or a release can be opened at
<https://github.com/SongRunqi/transreader-mygo/issues>.
