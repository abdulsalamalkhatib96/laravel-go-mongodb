# MongoDB v0.11.0-beta.1

**Beta for evaluation.** The Laravel Go integration targets `go.laravel.com v0.3.0`. Verification uses Go 1.27.5.

Managed transactions now check ownership and session state before running after-commit callbacks. The driver rejects unacknowledged connections and redacts service diagnostics. Migrations distinguish an existing collection from one created by the current operation and support reconciliation after a lost acknowledgement.

## Installation

```sh
go get github.com/abdulsalamalkhatib96/laravel-go-mongodb@v0.11.0-beta.1
```

## Before upgrading

Use acknowledged writes. Rehearse migrations with the target role grants and migration history on staging. After-commit callbacks are process-local. MongoDB 7 and 8 are the integration targets with Go driver v2.10.1.

The previous v0.10.0 beta targets Laravel Go v0.2.0. Select the exact version when testing this prerelease.
