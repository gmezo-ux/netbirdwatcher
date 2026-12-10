# Security policy

Please report vulnerabilities **privately** using GitHub's
[private vulnerability reporting](https://github.com/gmezo-ux/netbirdwatcher/security/advisories/new)
rather than a public issue. You should get a response within a week.

Areas of particular interest: the local control socket (`internal/ipc`), how SSO login URLs from
the NetBird daemon are opened (`internal/netbird`, `internal/notify`), hook command execution,
and the Windows named-pipe connection.

Only the latest release is supported.
