# Wallet & Auth API collections

`yaak-paymentos.json` is the **source of truth** for the Pay-mentos Yaak
workspace (`wallet_base_url` = `http://localhost:8081`,
`auth_base_url` = `http://localhost:8082`). One folder per service:
`Wallet`, `Auth` (plus `Error Examples`, nested in Wallet).

## Open it on any Yaak client (CLI or desktop)

```
yaak import docs/yaak-paymentos.json
```

The import creates its own copy of the workspace with fresh IDs — but Yaak's
importer rewrites the response-chaining templates to the new IDs, so requests
like Transfer, Refresh, Logout and Me stay fully linked. Verified by roundtrip.

Careful: importing while a workspace of the same name already exists **replaces
it** (that's how the old `wk_KjjGaKip8w` copy went away — one import, one
living workspace; delete a stray duplicate in the client first if you have one).

```
yaak import --workspace-id wk_QiQzXXj8Rs docs/yaak-paymentos.json
```

The current live workspace is `wk_QiQzXXj8Rs` (`yaak workspace list`).
Importing **into** an existing workspace diffs by content: unchanged requests
are skipped, edits land with fresh IDs, and both directions roundtrip.

## Live sync: file → Yaak

```
mise run docs:yaak:sync
```

Watches `docs/yaak-paymentos.json` and imports it into the live workspace
(`watchexec` 2.7.0) on every change, so edits to the JSON show up in Yaak right
away. Note the opposite direction is manual: changes made in the Yaak client
don't touch the JSON — re-export as above to keep the file as source of truth.
## Refreshing the source of truth

Change requests in your local Yaak, then export from the current Pay-mentos
workspace (find its ID with `yaak workspace list`):

```
yaak export docs/yaak-paymentos.json <workspace_id> --include-private-environments
```

Note: the export contains the workspace's environment variables, so don't store
real secrets in Yaak environments.
