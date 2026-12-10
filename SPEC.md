# NetbirdWatcher — Spec (v1)

A tiny cross-platform tray utility that warns before a NetBird VPN session expires.

## Session detection
- **Primary:** query the NetBird daemon gRPC API (`unix:///var/run/netbird.sock`, `npipe` on Windows),
  `Status` → `sessionExpiresAt` (available in NetBird ≥ 0.82). Poll every 30s plus on wake, and treat
  a changed `sessionExpiresAt` as a new session / extension.
- **Fallback (older NetBird / field absent):** detect a disconnected→connected transition and assume
  `session_length` (default 36h, configurable).
- Respects the active NetBird profile (multi-profile aware).

## Reminders
- Defaults: 60m, 30m, 5m before expiry; list is fully configurable.
- Escalating style per reminder (configurable): `banner` → `banner+sound` → `persistent` (stays until dismissed).
- Actions: **Extend session now** (`RequestExtendAuthSession` / `netbird login --extend` → SSO in browser) and **Snooze** (configurable minutes).
  - Extension may be disabled by corporate management servers — **unverified, must test**. Capability is
    detected (RPC error / `sessionExpiresAt` unchanged after extend ⇒ unsupported, cached per profile+mgmt URL).
  - If unsupported: button becomes **Re-login now** (`netbird login`; may briefly drop the tunnel).
  - Config `allow_extend = auto | on | off` (default `auto`).
- Coexists with NetBird's built-in session warning (does not dismiss it).
- Sleep/wake aware: re-evaluate on wake; fire a missed reminder immediately when it's still relevant.
- Optional hook commands on each reminder and on expiry (env: `NBW_EVENT`, `NBW_REMAINING_SEC`, `NBW_EXPIRES_AT`).

## Tray
- Bird + binoculars logo. Icon color: normal → amber (<1h) → red (<5m) → grey (disconnected/expired).
- Menu: time remaining / expires-at, Extend session, Snooze, Reminders…, Session length…, Launch at login, Open config, Quit.

## CLI
`netbirdwatcher status | extend | snooze <dur> | config get/set | reminders add/rm/list | run (headless)`
- CLI talks to the running tray instance through a local socket, or works standalone.

## Non-functional
- Go, single static binary, ~6–8 MB disk, ~10–15 MB RSS. No runtime dependencies.
- Config: TOML/JSON in the OS config dir; hot-reloaded.
- Launch at login: macOS LaunchAgent, Windows Run key, Linux XDG autostart.

## Distribution (public open-source)
- GitHub Actions release builds: macOS universal `.dmg`, Windows `.zip`/installer, Linux `AppImage` + `.deb`/`.rpm`, Homebrew cask.
- Unsigned initially; signing/notarization pipeline stubbed for later.
