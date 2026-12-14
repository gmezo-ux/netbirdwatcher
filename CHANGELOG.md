# Changelog

## 0.1.4 — 2026-12-14

- **About NetbirdWatcher…** menu item: version, author, license, and a button to open the
  project page. It replaces the greyed-out version line.

## 0.1.3 — 2026-12-14

- Launch at login survives upgrades: `brew upgrade` deletes the LaunchAgent, so the app now
  restores it on every start unless you turned launch at login off.

## 0.1.2 — 2026-12-10

- Alerts close themselves when they become stale: a new or extended session closes an open
  warning, a newer alert replaces an older one, and quitting closes any open dialog.
- `netbirdwatcher test expired` (and tray *Test a reminder → Session expired*) shows the expiry alert.
- `status` shows NetBird's live deadline even when the app is not running.
- Third-party license notices included in every package.
- Contributor docs: CONTRIBUTING, SECURITY, issue/PR templates.

## 0.1.1 — 2026-12-10

First public release. macOS tested by hand; Windows and Linux builds are untested on real
machines (see README → Platform status).
