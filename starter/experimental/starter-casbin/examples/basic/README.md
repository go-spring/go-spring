# starter-casbin Example

RBAC access control for starter-casbin.

## Features

- **Policy File Loading**: Load RBAC policies from `model.conf` and `policy.csv`
- **Permission Enforcement**: Check whether subject/object/action is allowed via the injected enforcer
- **Policy Hot Reload**: Watch policy file changes via Watcher

## Manual Testing

```bash
cd starter/experimental/starter-casbin/examples/basic
go run . -manual
```

The example has no HTTP server. `-manual` skips the self-test and keeps the application running; press Ctrl+C to exit. Without `-manual`, `runTest()` runs the RBAC and hot-reload assertions automatically and exits.

## Smoke Test

```bash
./check.sh
```

`check.sh` runs the example and waits for self-test to complete, exit code 0 means pass.