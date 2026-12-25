# Frontend (AGENTS.md)

Rules for anything under `frontend/`.

## Toolchain: Vite+ (vp), pnpm, Ox — always

- Vite+ (`vp` v1.12+) handles dev/build/preview, linting (Oxlint), and formatting (Oxfmt). Package manager is pnpm (pinned in `packageManager`); never run npm/yarn in `frontend/`.
- Run everything through the pnpm scripts: `pnpm run dev | build | preview | lint | format | typecheck`. Inside a pnpm script, bare `vp …` is fine; outside, use `vp` only if v1.12+ resolves local tools (prefer the pnpm scripts).
- Do not add ESLint, Prettier, or standalone Vite/Vitest deps — Ox and vp cover them; migrate stray configs into `vite.config.ts` instead.
- Lockfile is `pnpm-lock.yaml`; never commit `package-lock.json`.
## Atomic design — always

Structure components in atomic layers under `src/`:

- `src/components/atoms/ui/` — shadcn primitives, generated, not hand-edited (`components.json` alias `ui` points here; installs with `pnpm shadcn add <component>` land in `atoms/ui/`)
- `src/components/atoms/` — smallest reusable pieces (one element, no business logic)
- `src/components/molecules/` — small compositions of atoms
- `src/components/organisms/` — large self-contained UI sections
- `src/pages/` (or routes) — full screens composed of organisms
- State, styles, and logic lift upward: atoms don't import organisms or pages, and components never reach across layers or skip one (no atom directly composing an organism; go through molecules)

Add a component at the smallest layer it fits — never a grab-bag of everything in one big file.

## Skills: shadcn and uisdk — always

When working under `frontend/`, always load and follow the `shadcn` and `uisdk` skills before writing or editing UI code — they are the source of truth for component usage, registry conventions, and SDK integration. Never implement a UI component or SDK call without consulting them; if a skill is missing from the environment, stop and say so instead of proceeding.

## shadcn first — always

- Prefer existing or addable shadcn components for every UI element; check `components.json` registries before writing custom markup.
- Install with `pnpm shadcn add <component>` from `frontend/`.
- Do not hand-edit generated files in `src/components/ui/`; if a component needs different behavior, compose it at the molecule/organism level instead.
- When no shadcn component fits (or the need is custom enough that one doesn't exist), stop and tell the user which part can't be covered and why, so they can suggest a component — don't silently hand-roll a replacement.
