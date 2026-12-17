# OverhaulAxis v0.1.0 — pilot

Portable shutdown execution app, Go + SQLite. The repository does not contain actual factory data. The Windows executable creates the database and a one-time local bootstrap password in its own directory. Default loopback only. On LAN use exact CIDRs, HTTPS certificate/key and corresponding allowed origins. Do not use a public bind or share the bootstrap password. Keep data on local disk; SQLite WAL is enabled. For backup stop the app and copy the entire data folder. Run the exe beside config.yaml; first run opens no browser automatically: visit http://127.0.0.1:8097. Use the password file and change the password. Delete the password file after change.

## Build
Go 1.23+; run go mod tidy, go test ./..., then with CGO_ENABLED=0 GOOS=windows GOARCH=amd64 run go build -trimpath -ldflags="-s -w" -o overhaulaxis.exe . . Windows 10/11 acceptance testing still required.

## Import
Admin imports a normalized JSON bundle through UI, or run overhaulaxis.exe --import C:\\path\\bundle.json with server stopped. Each source hash is idempotent. Projects are source revisions, not consolidated truth. Date ranges are stored per package. New blank forms import capacities and calendars, not fake jobs. Original binary XLS files require a local conversion step; direct native Excel import and formatted XLSX export are not implemented in this release. CSV export and browser printing are available. Imported raw numeric daily values are allocations, not unique headcount; nonnumeric notes retained. Blank cells are no record, not zero. Historical physical progress remains null; no derived completion. Cloning shifts plans by days, not actuals/progress/contract reference; review duration and assignment before approval.

## IAM
Vendored Go SDK from plantops/iam-kit at blob 88a465f92712ad4a83eac08c1498e87ecf617f8c. Embedded single-app issuer, EdDSA access JWT (15 min), bcrypt passwords, SQL session verification, role policy, origin guard and security headers. No central IdP, refresh rotation, MFA, passkeys or full conformance certification yet. Account scope is comma-separated department codes RM,KILN,ELEC,WHPG,MEC. Admin unrestricted; director/deputy global read and approval; manager department plan and execution; supervisor/staff department execution. Create individual accounts. Pilot: do not expose to public networks. Security review and account lifecycle/rate limiting required prior to wider deployment.

## Boundaries
This is an initial functional pilot, not a complete production CMMS. Baseline state gates plan editing; reopening approved project currently possible for director/deputy/admin and is audited, but immutable baseline revisions are not implemented. Audit records sensitive writes but not full before/after diffs. No tray or service wrapper, scheduled backups, attachment management, critical path or direct XLS import yet. Resource references are text on jobs; contractor/contract registers are independently managed. Existing resource labels imported verbatim (do not infer internal/external force without confirmation). Do not use for binding approvals until user acceptance.

## Source
Internal IAM SDK: https://github.com/plantops/iam-kit/tree/main/sdk/go

## Repository migration
Canonical repository: https://github.com/ngtrthanh/overhaulaxis. Migrated source snapshot from `plantops/overhaul-project` commit `712be8768fa33ab2b54aa33cdbbe4157d2ec07b5`. Operational workbooks, SQLite databases and credentials remain outside Git.
