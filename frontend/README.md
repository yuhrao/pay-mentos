# Pay-mentos frontend

React 19, TypeScript, Vite+, Tailwind, and shadcn/Sera components for the public Pay-mentos gateway.

## Run the demo workspace

```bash
pnpm install
pnpm run dev
```

With no `VITE_GATEWAY_URL`, the app opens a browser-only demo with wallets, transfers, FX, webhooks, user creation, and impersonation. Demo changes reset on reload. The real-component design preview is at `http://localhost:5173/preview`.

## Connect the real gateway

```bash
VITE_GATEWAY_URL=http://localhost:8080 pnpm run dev
```

The app then starts at sign-in and calls the gateway directly. Sessions and the wallet/transfer IDs created or looked up on the device are stored in local storage. The gateway has no wallet-list or transfer-list endpoint, so those IDs are needed to refetch account records after reload.

Apply the auth migration before using user administration:

```bash
mise run migration:up auth
```

Register the first account, grant it the new admin role, then sign in again so its token includes the role:

```bash
docker compose exec -T db psql -U payments -d auth -c \
  "UPDATE users SET roles = array_append(roles, 'admin') WHERE email = 'you@example.com' AND NOT 'admin' = ANY(roles);"
```

Admins can list/create users and impersonate another user. The original admin session is retained locally and restored from the persistent banner; returning also revokes the impersonated refresh session.

## Checks

```bash
pnpm run typecheck
pnpm run lint
pnpm run format
pnpm run build
```

Use `pnpm shadcn add <component>` for generated primitives. Keep application components in the atomic layers described in `AGENTS.md`.
