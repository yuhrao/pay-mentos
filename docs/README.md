# Wallet API collections

`yaak-wallet.json` is the **source of truth** for the Pay-mentos Yaak workspace
(`wallet_base_url` = `http://localhost:8081`).

## Open it on any Yaak client (CLI or desktop)

```
yaak import docs/yaak-wallet.json
```

The import creates its own copy of the workspace with fresh IDs — but Yaak's
importer rewrites the response-chaining templates to the new IDs, so requests
like Transfer stay fully linked. Verified by roundtrip.

Careful: importing while a workspace of the same name already exists **replaces
it** (that's how the old `wk_KjjGaKip8w` copy went away — one import, one
living workspace; delete a stray duplicate in the client first if you have one).

## Refreshing the source of truth

Change requests in your local Yaak, then export from the current Pay-mentos
workspace (find its ID with `yaak workspace list`):

```
yaak export docs/yaak-wallet.json <workspace_id> --include-private-environments
```

Note: the export contains the workspace's environment variables, so don't store
real secrets in Yaak environments.
