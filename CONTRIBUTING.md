# Contributing to NetbirdWatcher

Thanks for helping! Bug reports, platform test reports and pull requests are all welcome.

## Most wanted: Windows and Linux testers

NetbirdWatcher has so far only been tested by hand on **macOS**. The Windows and Linux builds
compile and pass the automated tests in CI, but nobody has yet confirmed the tray icon,
notifications, dialogs and NetBird connection work on a real machine. If you can try it, please
file a **Platform test report** issue — even "it all worked" is valuable.

### Testing checklist

With NetBird connected:

1. Start the app (`netbirdwatcher`). Does the bird appear in the tray? Does the menu open?
2. `netbirdwatcher status` — does "Session" match `netbird status` ("Session expires")?
3. `netbirdwatcher test banner`, `test sound`, `test alert`, `test expired` — does each appear?
   Do the alert buttons work (Snooze; Extend opens your SSO sign-in)?
4. Tray menu: change a reminder style and the session length; are they saved
   (`netbirdwatcher config show`)?
5. Settings → Launch at login: toggle on, log out and back in. Does it start?
6. Quit from the menu while a `test alert` dialog is open — does the dialog close too?

Include your OS version, desktop environment (Linux), NetBird version, and
`netbirdwatcher status --json` output (it contains no secrets; remove the profile name if you like).
Logs: `%LocalAppData%\netbirdwatcher\netbirdwatcher.log` or `~/.cache/netbirdwatcher/netbirdwatcher.log`.

## Building from source

You need **Go 1.27+** (no C compiler for Linux/Windows builds; macOS needs Xcode command-line tools).

```sh
git clone https://github.com/gmezo-ux/netbirdwatcher
cd netbirdwatcher
go test ./...                                   # unit tests
go build -o netbirdwatcher ./cmd/netbirdwatcher # Linux/macOS binary for this machine
```

Windows (native, PowerShell):

```powershell
go build -ldflags "-H windowsgui" -o netbirdwatcher.exe ./cmd/netbirdwatcher
```

Cross-compiling from macOS or Linux works for Linux and Windows:

```sh
GOOS=windows GOARCH=amd64 go build -ldflags "-H windowsgui" -o netbirdwatcher.exe ./cmd/netbirdwatcher
GOOS=linux   GOARCH=amd64 CGO_ENABLED=0 go build -o netbirdwatcher ./cmd/netbirdwatcher
```

Packages: `make dmg`, `make linux` (needs nfpm / appimagetool for deb/rpm/AppImage),
`make windows`. To try a build without touching your real settings, point it at a scratch
config directory: `NETBIRDWATCHER_CONFIG_DIR=$(mktemp -d) ./netbirdwatcher`.

## Pull requests

- Keep changes focused; one topic per PR.
- Run `go vet ./...` and `go test ./...` before pushing. CI runs them on macOS, Windows and Linux.
- If you change dependencies, run `scripts/gen-notices.sh` and commit `THIRD_PARTY_NOTICES.md`
  (CI checks it is up to date).
- If you change icons, edit `scripts/gen-icons.py` and run `make icons` (needs librsvg).
- Footprint matters: please discuss before adding a new dependency.
- By contributing you agree your contribution is licensed under the MIT License.

## Project layout

```
cmd/netbirdwatcher/   CLI entry point and commands
internal/app/         engine: polling, events, actions, persistence
internal/scheduler/   pure reminder logic (well tested)
internal/netbird/     minimal gRPC client for the NetBird daemon
internal/notify/      per-OS notifications, dialogs, prompts
internal/tray/        tray icon and menu
internal/ipc/         local control socket used by the CLI
internal/autostart/   launch at login per OS
```
