<p align="center"><img src="assets/appicon-1024.png" width="160" alt="Birdwatcher logo"></p>

# Birdwatcher

A tiny tray utility that warns you **before your NetBird VPN session expires** — so the
connection never drops on you mid-meeting.

- Reads the real session deadline from the NetBird daemon (NetBird **0.82+**), so it's
  accurate no matter when Birdwatcher started. Falls back to a configurable session length
  (default 36h) for older NetBird versions or accounts that don't report one.
- Reminders at **1h / 30m / 5m** by default; fully customisable, each with its own loudness:
  quiet **banner**, banner + **sound**, or an **alert** dialog that stays until dismissed.
- **Extend session** in one click (SSO in your browser, tunnel stays up) — when your NetBird
  admin allows it. Birdwatcher detects whether it's allowed and adapts.
- **Snooze**, **Reconnect** after expiry, sleep/wake aware, multi-profile aware.
- Colour-coded tray bird: normal → amber (< 1h) → red (< 5m) → grey (disconnected).
- Full **CLI**, **hook commands** for your own automations, launch at login.
- One small native binary per OS (~7 MB, ~14 MB memory). No runtime, no Electron.

## Install

| OS | Download | Notes |
|----|----------|-------|
| macOS 13+ (Intel & Apple Silicon) | `Birdwatcher-<ver>.dmg` | Drag to Applications. Unsigned builds: right-click → **Open** the first time. |
| Windows 10/11 | `Birdwatcher-<ver>-windows-<arch>.zip` | Unzip anywhere and run `birdwatcher.exe`. SmartScreen: **More info → Run anyway**. |
| Linux | `.deb`, `.rpm`, `.AppImage`, or `.tar.gz` | Needs a StatusNotifier tray (KDE, XFCE, Cinnamon…; GNOME needs the *AppIndicator* extension). `notify-send` and `zenity`/`kdialog` recommended. |

Homebrew (once a tap is published): `brew install --cask birdwatcher`.

On first launch Birdwatcher registers itself to start at login (toggle in **Settings**).

### Command line

- macOS: `sudo ln -s /Applications/Birdwatcher.app/Contents/MacOS/birdwatcher /usr/local/bin/birdwatcher`
- Windows: add the folder with `birdwatcher.exe` to `PATH`.
- Linux packages install `/usr/bin/birdwatcher`.

## How it works

Birdwatcher polls the local NetBird daemon every 30 s over its control socket
(`unix:///var/run/netbird.sock`, or the `npipe://netbird` named pipe on Windows). NetBird's
`Status` response includes `sessionExpiresAt` — the absolute moment the management server
will expire your SSO login. Birdwatcher schedules reminders against that deadline, and
notices immediately when it changes (new login or extension).

If NetBird reports no deadline, Birdwatcher **estimates** one: session length counted from
when it sees you sign in. If you were already connected when Birdwatcher started, correct the
estimate with **Set sign-in time…** in the menu or `birdwatcher reset --at 09:15`.

Reminders survive restarts (state is persisted) and never repeat. After sleep, only the most
urgent missed reminder fires. Reminders only fire while the tunnel is up.

### Session extension

NetBird 0.82+ supports extending an SSO session without dropping the tunnel. **Your
organisation's management server may not allow it.** Birdwatcher finds out the first time you
press *Extend*: if the server says the peer isn't eligible, the button is replaced by an
explanation and you'll be offered *Reconnect* at expiry instead. Override with
`allow_extend` (`auto` / `on` / `off`).

To test manually: connect, then `birdwatcher extend` (or `netbird login --extend`) and check
`birdwatcher status` — the end time should move.

## Configuration

Everything is editable from the tray menu. The file lives at:

- macOS: `~/Library/Application Support/birdwatcher/config.json`
- Windows: `%AppData%\birdwatcher\config.json`
- Linux: `~/.config/birdwatcher/config.json`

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
`BW_EVENT` (`session_start`/`reminder`/`expired`), `BW_REMAINING_SEC`, `BW_EXPIRES_AT`
(RFC 3339), `BW_SOURCE` (`netbird`/`estimated`), `BW_THRESHOLD_SEC`, `BW_EXTENDED`.

```sh
birdwatcher config set hooks.reminder 'say "VPN ends in $((BW_REMAINING_SEC/60)) minutes"'
```

## CLI

```
birdwatcher                         start the tray app
birdwatcher run [--headless]        foreground; --headless = no tray (servers, tiling WMs)
birdwatcher status [--json]
birdwatcher extend | reconnect
birdwatcher snooze [10m]
birdwatcher reset [--at 09:15 | --ago 2h]
birdwatcher test [banner|sound|alert]
birdwatcher reminders [add 45m alert | rm 45m]
birdwatcher config [path|show|edit|get KEY|set KEY VALUE]
birdwatcher autostart [on|off|status]
birdwatcher quit | version
```

Commands talk to the running instance over a per-user local socket; `status`, `extend`,
`reset` and `reconnect` also work when it isn't running.

Logs: `~/Library/Caches/birdwatcher/birdwatcher.log` (macOS),
`%LocalAppData%\birdwatcher\birdwatcher.log` (Windows), `~/.cache/birdwatcher/` (Linux).

## Building

Requires Go 1.27+. `librsvg` only if you regenerate icons.

```sh
make test          # vet + unit tests (incl. wire tests against NetBird's official gRPC server)
make build         # dist/birdwatcher for this machine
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
