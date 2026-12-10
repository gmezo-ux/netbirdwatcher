<p align="center"><img src="assets/appicon-1024.png" width="160" alt="NetbirdWatcher logo"></p>

# NetbirdWatcher

> Unofficial community tool — not affiliated with or endorsed by NetBird (netbird.io).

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

On first launch NetbirdWatcher registers itself to start at login (toggle in **Settings**).

### Command line

- macOS: Homebrew and the `.pkg` set this up for you. With the DMG: `sudo ln -s /Applications/NetbirdWatcher.app/Contents/MacOS/netbirdwatcher /usr/local/bin/netbirdwatcher`
- Windows: add the folder with `netbirdwatcher.exe` to `PATH`.
- Linux packages install `/usr/bin/netbirdwatcher`.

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
netbirdwatcher test [banner|sound|alert]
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

Requires Go 1.27+. `librsvg` only if you regenerate icons.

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

## License

MIT
