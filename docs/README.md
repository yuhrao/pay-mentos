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

The current live workspace is `wk_QiQzXXj8Rs` (`yaak workspace list`). Leave
imports to the sync task below — importing into an existing workspace with
`yaak import` duplicates everything it doesn't recognize (yaak 2026.9.1);
`docs:yaak:sync` reconciles via the CLI instead.

Workspace layout: one top-level folder per application (`Auth`, `Wallet`,
`Gateway`), `Gateway` holds one subfolder per service it proxies
(`Gateway/Auth`, `Gateway/Wallet`) plus its own Health Check at the root, and
`Wallet` nests `Error Examples`.

## Live sync: file → Yaak

Sync the JSON into the live workspace (reconciles in place via the `yaak` CLI:
creates missing requests/folders/environments, updates changed ones, deletes
extras — matching by folder path + name):

```
mise run docs:yaak:sync [workspace_id]
```

To keep Yaak in sync while editing the JSON, run the watcher:

```
mise run docs:yaak:watch [workspace_id]
```

The sync targets the live workspace by default (`wk_QiQzXXj8Rs`). Note that
`yaak import` cannot do this job — re-importing an export into its own
workspace duplicates every request (yaak 2026.9.1) — hence the CLI reconcile
in `scripts/yaak-sync.py`. Renaming a request counts as delete + create; its
chainers keep pointing at the old request's ID until it is recreated.

The opposite direction is manual: changes made in the Yaak client don't touch
the JSON — re-export as above to keep the file as source of truth.
## Refreshing the source of truth

Change requests in your local Yaak, then export from the current Pay-mentos
workspace (find its ID with `yaak workspace list`):

```
yaak export docs/yaak-paymentos.json <workspace_id> --include-private-environments
```

Note: the export contains the workspace's environment variables, so don't store
real secrets in Yaak environments.
