# Security policy

This is a pre-1.0 beta. Do not treat it as independently audited. Report issues affecting the latest published beta version.

Report vulnerabilities privately using GitHub private vulnerability reporting
if enabled, or contact the repository owner privately. Do not include real
credentials, financial records or customer documents in public issues.

## Trust boundaries

- All BSON predicates, field names, update operators, pipelines, migrations and
  index definitions are trusted application inputs. Do not pass HTTP JSON
  through directly. Allowlist fields, operators and relation discriminators.
- Global scopes are not authorization. Inserts, Raw and arbitrary aggregation
  stages can bypass visibility. Explicitly enforce tenant identity on every path.
- Use TLS, least privilege, and a separate deployment role for DDL.
- Do not log observer documents or connection URIs. Bound read sizes and use
  cancellation/deadlines. Do not share Mongo sessions across goroutines.
- After-commit callbacks are not durable; use outbox/idempotency for side effects.
- Recover migration locks only after proving the old runner and its server
  operations stopped. Back up before destructive rollback.
