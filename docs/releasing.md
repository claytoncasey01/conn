# Releasing

A release is made by publishing one on GitHub. Nothing is built or published from a branch, a push
or a pull request.

1. Make sure `main` is what you want to ship and `make check` and `make test` pass.
2. On GitHub, create a release: **Releases > Draft a new release**, choose **Create new tag**, and
   name it `v1.2.3` (a `v`, three numbers, and optionally a suffix such as `-rc.1`). Target `main`.
   Write the notes, then **Publish release**.
3. The `release` workflow (`.github/workflows/release.yml`) starts on the publish. It checks out
   the tag, writes it into `VERSION`, and runs two jobs, each uploading only its own files, so a
   re-run of one does not touch the other's:
   - `build`, on Linux, runs `make test`, builds `conn` for macOS and Linux on amd64 and arm64,
     and attaches `conn_<os>_<arch>.tar.gz` (each holding one file, `conn`), `checksums.txt` and
     `install.sh` as it is at the tag;
   - `app`, on macOS once `build` has passed, builds `Conn.app` (one bundle with an Apple silicon
     and an Intel binary, signed ad hoc), checks it with `scripts/check-app.sh` as CI does, and
     attaches `Conn_darwin_universal.zip` and `checksums-app.txt`.
4. Watch the run under **Actions**.
   - If `build` fails, the release has no files and the install URL finds nothing. Fix the cause
     and re-run the workflow; a re-run replaces the files.
   - If only `app` fails, the release has the command-line tool and no app. `install.sh` then
     installs the command-line tool only and says "this release has no app", and the run's summary
     says so too. Re-running the `app` job adds the app. The same message appears while the job is
     still running.
   - A tag that is wrong is deleted with its release and made again.

`https://github.com/claytoncasey01/conn/releases/latest/download/install.sh` always names the
newest release that is not marked a pre-release. A pre-release is installed with
`CONN_INSTALL_VERSION=v1.2.3-rc.1`.

## Trying it without publishing

```sh
bun run build
printf 'v0.0.1\n' > VERSION            # put it back to "dev" afterwards
scripts/build-release.sh /tmp/conn-release
```

`make test` runs `install.sh` against a fake release server, so a change to the script is checked
there.

To try the app's update notice without a published release:

1. Build the app with a release version in `VERSION`; a `dev` build never checks.
2. Serve an address where `/x/releases/latest` redirects to `/x/releases/tag/v9.9.9`, and
   `/x/releases/download/v9.9.9/checksums-app.txt` answers 200 or a redirect. A 404 there stands
   for a release whose app is not attached yet: the app offers nothing, and says on stderr that it
   is being published.
3. Start the app with `CONN_UPDATE_BASE` set to the part before `/latest`, such as
   `http://127.0.0.1:8000/x/releases`. `CONN_UPDATE_BASE` is for this only; **Release Notes**
   still opens the real release page.

The check starts about 10 seconds after the app has finished starting, which includes reading the
login shell's environment, or at once from **Check for Updates…**.

## Checking the app by hand

The build cannot check how the app looks and behaves on a real Mac. Before a release that changes
the app, do these on a Mac.

1. On a clean Apple-silicon Mac, run `install.sh` and open `~/Applications/Conn.app`. It must open
   without a Gatekeeper warning. To install a build that is not released yet, publish a
   pre-release and install it with `CONN_INSTALL_VERSION=v1.2.3-rc.1`, or serve the files
   `scripts/build-release.sh` and `scripts/build-app.sh` write under `<address>/download/<tag>/`
   and run `install.sh` with `CONN_INSTALL_BASE=<address>` and `CONN_INSTALL_VERSION=<tag>`.
2. Download the zip in a browser, unzip it and open the app. Note the warning, and that
   `xattr -dr com.apple.quarantine Conn.app` clears it.
3. Look at the window: the splash, the error dialog, and the real UI.
   - Change a setting and save it in the app.
   - Click a PR link (My PRs or Reviews) and see it open in the default browser while the window
     stays on Conn; click a link to a page of Conn and see it stay in the window.
   - Close the window, then click the Dock icon.
   - In Settings, App icon, pick Neon and see the Dock icon change. Keep the app in the Dock, quit
     it, and see the Dock keep the Neon icon. Pick Classic and see the classic come back, open and
     closed.
   - Install over an older Conn that is kept in the Dock, and check whether the closed icon
     follows without removing it from the Dock or restarting the Dock. If it does not, say so in
     the release notes.
   - Press Cmd-Q, Cmd-H, Cmd-Opt-H, Cmd-C and Cmd-V, and open the Services menu: the app menu is
     built by hand.
4. Quit with `kill -TERM` while the error dialog is open. Start the app on a port that another
   program holds, with an isolated `CONN_DATA`, so the real data folder is not touched.
5. Kill the server under an attached window and watch the app recover.
6. Run the x86_64 slice (under Rosetta, or on an Intel Mac) and the bundle on macOS 13.
7. Check the update notice against a newer published release:
   - Build an older version: put a version below the published one in `VERSION` (such as
     `v0.0.1`), run `bun run build` and `scripts/build-app.sh <out-folder>`, restore `VERSION` to
     `dev`, unzip `Conn_darwin_universal.zip` and open the app. About 10 seconds after it has
     finished starting, the menu item reads **Update Available: <version>…** and a dialog
     appears, only once per run of the app.
   - In the dialog, **Copy Command** puts the install command on the clipboard, **Release Notes**
     opens the release in the browser, and **Later** closes it.
   - **Check for Updates…** on the newest release says Conn is up to date.
   - A release whose `app` job has not attached the app yet is not offered: while the job runs,
     **Check for Updates…** on an older build says a new release is being published.
   - With `CONN_UPDATE_CHECK=off` the item is gone. An app opened from the Dock or Finder reads
     your login shell's environment, not the terminal's, so set the variable in the shell's
     profile (for zsh, `~/.zprofile`), quit the app, open it again, look once it has finished
     starting, and remove the line afterwards.

If a CI job is renamed or added, update the branch protection's required checks to match, or
merges wait on a check that never reports.

## macOS

The binaries are not signed with a Developer ID or notarized. A file fetched by `curl` does not
carry the quarantine flag that makes Gatekeeper check it, and Go signs the arm64 binary ad hoc,
which is all Apple silicon asks for, so `install.sh` installs a `conn` that runs. A binary
downloaded through a browser does carry the flag, and macOS refuses it until it is cleared
(`xattr -d com.apple.quarantine conn`).

`Conn.app` is signed ad hoc and not notarized, for the same reason. `install.sh` installs it
without a warning; a zip downloaded through a browser carries the flag, and
`xattr -dr com.apple.quarantine Conn.app` clears it.

Signing and notarizing is the fix for browser downloads, and it needs an Apple Developer account.
Once there is one, Developer ID signing and notarization become a step in the `app` job:
`codesign` with the identity, then `notarytool`.
