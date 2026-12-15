<p align="center"><img src="assets/appicon-1024.png" width="160" alt="NetbirdWatcher logo"></p>

# NetbirdWatcher

> Unofficial community tool — not affiliated with or endorsed by NetBird (netbird.io).

> **Platform status:** tested by hand on **macOS** only. The **Windows and Linux builds have not
> yet been tested on real machines.** They compile and pass the automated tests, but the tray,
> notifications and NetBird connection are unverified there. Reports welcome:
> [Platform test report](https://github.com/gmezo-ux/netbirdwatcher/issues/new?template=platform_test.yml).

A tiny tray utility that warns you **before your NetBird VPN session expires** — so the
connection never drops on you mid-meeting.

- Reads the real session deadline from the NetBird daemon (NetBird **0.82+**), so it's
  accurate no matter when NetbirdWatcher started. Falls back to a configurable session length
  (default 36h) for older NetBird versions or accounts that don't report one.
- Reminders at **1h / 30m / 5m** by default; fully customisable, each with its own loudness:
  quiet **banner**, banner + **sound**, or an **alert** dialog that stays until dismissed.
- **Extend session** in one click (SSO in your browser, tunnel stays up) — when your NetBird
  admin allows it. NetbirdWatcher detects whether it's allowed and adapts.
- **Snooze**, **Reconnect** after expiry, sleep/wake aware, multi-profile aware.
- Colour-coded tray bird: normal → amber (< 1h) → red (< 5m) → grey (disconnected).
- Full **CLI**, **hook commands** for your own automations, launch at login.
- One small native binary per OS (~7 MB, ~14 MB memory). No runtime, no Electron.

## Quick install

**macOS (Homebrew):**

```sh
brew tap gmezo-ux/tap && brew trust gmezo-ux/tap
brew install --cask netbirdwatcher
```

Then open **NetbirdWatcher** from Applications. Look for the bird in your menu bar.

**First launch (unsigned build):** macOS shows a "could not verify" warning, even when you just
run `netbirdwatcher` in Terminal. Click **Done** (**not** *Move to Trash*), then go to
**System Settings → Privacy & Security** and click **Open Anyway**. You only need to do this once.

**Windows / Linux / manual macOS:** download from the
[latest release](https://github.com/gmezo-ux/netbirdwatcher/releases/latest) (see [Install](#install)).

## Install

| OS | Download | Notes |
|----|----------|-------|
| macOS 13+ (Intel & Apple Silicon) | `NetbirdWatcher-<ver>.dmg` or `.pkg` | DMG: drag to Applications. PKG: also installs the `netbirdwatcher` command. Unsigned builds: right-click → **Open** the first time. |
| Windows 10/11 | `NetbirdWatcher-<ver>-windows-<arch>.zip` | Unzip anywhere and run `netbirdwatcher.exe`. SmartScreen: **More info → Run anyway**. |
| Linux | `.deb`, `.rpm`, `.AppImage`, or `.tar.gz` | Needs a StatusNotifier tray (KDE, XFCE, Cinnamon…; GNOME needs the *AppIndicator* extension). `notify-send` and `zenity`/`kdialog` recommended. |

**Homebrew (macOS):** `brew tap gmezo-ux/tap && brew trust gmezo-ux/tap && brew install --cask netbirdwatcher`.
This installs the app and the `netbirdwatcher` command, and `brew upgrade` keeps it up to date.

NetbirdWatcher registers itself to start at login, and restores that after upgrades unless you
turned it off (toggle in **Settings**, or `netbirdwatcher autostart off`).

### Command line

- macOS: Homebrew and the `.pkg` set this up for you. With the DMG: `sudo ln -s /Applications/NetbirdWatcher.app/Contents/MacOS/netbirdwatcher /usr/local/bin/netbirdwatcher`
- Windows: add the folder with `netbirdwatcher.exe` to `PATH`.
- Linux packages install `/usr/bin/netbirdwatcher`.

## Platform status and known limitations

| Platform | Status |
|----------|--------|
| macOS 13+ | Tested by hand against NetBird 0.82: deadline matches `netbird status`, reminders, alerts, snooze, session extension, CLI, hooks. |
| Windows 10/11 | **Untested on real machines.** Builds and passes unit tests in CI. |
| Linux | **Untested on real machines.** Builds and passes unit tests in CI. |

Known limitations:

- **Not yet tested anywhere:** what happens when a session actually expires (the
  *expired → Reconnect → sign in* flow), sleep/wake on real hardware, and switching NetBird profiles.
- **Unsigned builds:** macOS shows a "could not verify" warning on first launch, Windows shows SmartScreen.
- **Notification sender:** on macOS banners appear as coming from *Script Editor* (and need it to be
  allowed to notify); on Windows from *Windows PowerShell*. Proper native notifications need a signed app.
- **Double warnings:** if NetBird's own desktop app is running, it may show its own session warnings
  in addition to NetbirdWatcher's.

See [CONTRIBUTING.md](CONTRIBUTING.md#testing-checklist) to help test.

## How it works

NetbirdWatcher polls the local NetBird daemon every 30 s over its control socket
(`unix:///var/run/netbird.sock`, or the `npipe://netbird` named pipe on Windows). NetBird's
`Status` response includes `sessionExpiresAt` — the absolute moment the management server
will expire your SSO login. NetbirdWatcher schedules reminders against that deadline, and
notices immediately when it changes (new login or extension).

If NetBird reports no deadline, NetbirdWatcher **estimates** one: session length counted from
when it sees you sign in. If you were already connected when NetbirdWatcher started, correct the
estimate with **Set sign-in time…** in the menu or `netbirdwatcher reset --at 09:15`.

Reminders survive restarts (state is persisted) and never repeat. After sleep, only the most
urgent missed reminder fires. Reminders only fire while the tunnel is up.

### Session extension

NetBird 0.82+ supports extending an SSO session without dropping the tunnel. **Your
organisation's management server may not allow it.** NetbirdWatcher finds out the first time you
press *Extend*: if the server says the peer isn't eligible, the button is replaced by an
explanation and you'll be offered *Reconnect* at expiry instead. Override with
`allow_extend` (`auto` / `on` / `off`).

To test manually: connect, then `netbirdwatcher extend` (or `netbird login --extend`) and check
`netbirdwatcher status` — the end time should move.

## Configuration

Everything is editable from the tray menu. The file lives at:

- macOS: `~/Library/Application Support/netbirdwatcher/config.json`
- Windows: `%AppData%\netbirdwatcher\config.json`
- Linux: `~/.config/netbirdwatcher/config.json`

```json
{
  "session_length": "36h",
  "reminders": [
    { "before": "1h",  "style": "banner" },
    { "before": "30m", "style": "sound" },
    { "before": "5m",  "style": "alert" }
  ],
  "snooze": "10m",
  "allow_extend": "auto",
  "notify_on_start": true,
  "notify_on_expiry": true,
  "menu_bar_time": true,
  "poll_interval": "30s",
  "daemon_addr": "",
  "netbird_path": "",
  "hooks": {
    "session_start": "",
    "reminder": "",
    "expired": ""
  }
}
```

Durations accept `30s`, `5m`, `1h30m`, `36h`, `7d`. Changes are picked up automatically.
`menu_bar_time` (macOS) shows the time left next to the menu-bar icon; `false` shows it only in the last hour.

### Hooks

Shell commands (`/bin/sh -c` or `cmd /C`) run with these environment variables:
`NBW_EVENT` (`session_start`/`reminder`/`expired`), `NBW_REMAINING_SEC`, `NBW_EXPIRES_AT`
(RFC 3339), `NBW_SOURCE` (`netbird`/`estimated`), `NBW_THRESHOLD_SEC`, `NBW_EXTENDED`.

```sh
netbirdwatcher config set hooks.reminder 'say "VPN ends in $((NBW_REMAINING_SEC/60)) minutes"'
```

## CLI

```
netbirdwatcher                         start the tray app
netbirdwatcher run [--headless]        foreground; --headless = no tray (servers, tiling WMs)
netbirdwatcher status [--json]
netbirdwatcher extend | reconnect
netbirdwatcher snooze [10m]
netbirdwatcher reset [--at 09:15 | --ago 2h]
netbirdwatcher test [banner|sound|alert|expired]
netbirdwatcher reminders [add 45m alert | rm 45m]
netbirdwatcher config [path|show|edit|get KEY|set KEY VALUE]
netbirdwatcher autostart [on|off|status]
netbirdwatcher quit | version
```

Commands talk to the running instance over a per-user local socket; `status`, `extend`,
`reset` and `reconnect` also work when it isn't running.

Logs: `~/Library/Caches/netbirdwatcher/netbirdwatcher.log` (macOS),
`%LocalAppData%\netbirdwatcher\netbirdwatcher.log` (Windows), `~/.cache/netbirdwatcher/` (Linux).

## Building

Anyone can build and test their own binaries. Full instructions, including native Windows builds,
are in [CONTRIBUTING.md](CONTRIBUTING.md#building-from-source). Quick version (Go 1.27+):

```sh
git clone https://github.com/gmezo-ux/netbirdwatcher && cd netbirdwatcher
go test ./...
go build -o netbirdwatcher ./cmd/netbirdwatcher
```

Make targets (`librsvg` only if you regenerate icons):

```sh
make test          # vet + unit tests (incl. wire tests against NetBird's official gRPC server)
make build         # dist/netbirdwatcher for this machine
make dmg           # universal macOS .app + .dmg       (macOS only)
make linux         # tar.gz (+ deb/rpm with nfpm, AppImage with appimagetool)
make windows       # zipped .exe with embedded icon    (cross-compiles from anywhere)
make icons         # regenerate all icons from scripts/gen-icons.py
```

Pushing a `v*` tag runs `.github/workflows/release.yml`, which builds every package and
publishes a GitHub release with checksums. Code signing / notarization activate when the
corresponding repository secrets are set (see the workflow).

### Design notes

- **Small:** NetBird's gRPC API is spoken directly with the Go standard library (HTTP/2 over the
  socket + four hand-written protobuf messages) instead of grpc-go, halving binary size. Tests
  verify these codecs against NetBird's generated code.
- **Reliable:** fresh connection per poll (daemon restarts need no recovery logic), wall-clock
  deadline maths (correct across sleep), atomic config/state writes, single-instance lock,
  macOS LaunchAgent restarts it if it ever crashes.
- **Safe:** on Windows only NetBird's admin-protected pipe is trusted (a squatted pipe could
  otherwise inject a phishing login URL); login URLs must be http(s); user text is never
  interpolated into scripts.

## Contributing

Issues and pull requests are welcome; see [CONTRIBUTING.md](CONTRIBUTING.md). Security
problems: please report privately (see [SECURITY.md](SECURITY.md)).

## License

MIT. Bundled third-party components and their licenses are listed in
[THIRD_PARTY_NOTICES.md](THIRD_PARTY_NOTICES.md).
