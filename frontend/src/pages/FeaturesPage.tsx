import { useState } from "react"
import { useNavigate } from "@tanstack/react-router"
import {
  ArrowLeftRight,
  ArrowUpRight,
  BookOpen,
  Coins,
  KeyRound,
  Search,
  UserRoundCog,
  WalletCards,
  Webhook,
} from "lucide-react"

import { Badge } from "@/components/atoms/ui/badge"
import { Button } from "@/components/atoms/ui/button"
import { Input } from "@/components/atoms/ui/input"
import { EmptyState } from "@/components/molecules/empty-state"
import { PageHeader } from "@/components/molecules/page-header"
import { pathFor, pageMeta, type PageId } from "@/lib/navigation"

const groups: {
  title: string
  description: string
  icon: typeof KeyRound
  page: PageId
  routes: [string, string, string][]
}[] = [
  {
    title: "Authentication",
    description:
      "Account registration, sessions, token rotation, and identity.",
    icon: KeyRound,
    page: "overview",
    routes: [
      ["POST", "/v1/auth/register", "Register an account"],
      ["POST", "/v1/auth/login", "Start a session"],
      ["POST", "/v1/auth/refresh", "Rotate access and refresh tokens"],
      ["POST", "/v1/auth/logout", "Revoke the session family"],
      ["GET", "/v1/auth/me", "Read the current user"],
    ],
  },
  {
    title: "Wallets",
    description: "Currency accounts, exact ledger balances, and deposits.",
    icon: WalletCards,
    page: "wallets",
    routes: [
      ["POST", "/v1/wallets", "Open a currency wallet"],
      ["GET", "/v1/wallets/{id}", "Read a wallet"],
      ["GET", "/v1/wallets/{id}/balance", "Read the ledger balance"],
      ["POST", "/v1/wallets/{id}/deposits", "Deposit external funds"],
    ],
  },
  {
    title: "Transfers",
    description: "Idempotent money movement with asynchronous saga status.",
    icon: ArrowLeftRight,
    page: "transfers",
    routes: [
      ["POST", "/v1/transfers", "Submit a transfer"],
      ["GET", "/v1/transfers/{id}", "Read transfer state"],
    ],
  },
  {
    title: "Currency exchange",
    description: "Expiring quotes and one-time, idempotent conversions.",
    icon: Coins,
    page: "fx",
    routes: [
      ["POST", "/v1/fx/quotes", "Price a conversion"],
      ["POST", "/v1/fx/conversions", "Use a quote once"],
    ],
  },
  {
    title: "Webhooks",
    description: "Signed transfer events, delivery history, and replay.",
    icon: Webhook,
    page: "webhooks",
    routes: [
      ["POST", "/v1/webhooks/endpoints", "Create an endpoint"],
      ["GET", "/v1/webhooks/endpoints", "List endpoints"],
      ["DELETE", "/v1/webhooks/endpoints/{id}", "Delete an endpoint"],
      ["GET", "/v1/webhooks/deliveries", "List endpoint deliveries"],
      ["POST", "/v1/webhooks/deliveries/{id}/replay", "Replay a delivery"],
    ],
  },
  {
    title: "User administration",
    description: "Admin-only user creation, directory, and impersonation.",
    icon: UserRoundCog,
    page: "users",
    routes: [
      ["GET", "/v1/auth/users", "List all users"],
      ["POST", "/v1/auth/users", "Create a user"],
      [
        "POST",
        "/v1/auth/users/{id}/impersonate",
        "Issue a target-user session",
      ],
    ],
  },
]

export function FeaturesPage() {
  const [query, setQuery] = useState("")
  const routerNavigate = useNavigate()
  const visible = groups
    .map((group) => ({
      ...group,
      routes: group.routes.filter((route) =>
        `${group.title} ${route.join(" ")}`
          .toLowerCase()
          .includes(query.toLowerCase())
      ),
    }))
    .filter((group) => group.routes.length > 0)
  const routeCount = groups.reduce(
    (count, group) => count + group.routes.length,
    0
  )

  return (
    <div className="space-y-8">
      <PageHeader
        eyebrow="Gateway / Capabilities"
        title={pageMeta.features.title}
        description={pageMeta.features.description}
        actions={
          <Badge variant="secondary" className="h-8 gap-2 px-3">
            <BookOpen />
            {routeCount} routes
          </Badge>
        }
      />
      <div className="relative max-w-lg">
        <Search className="absolute top-1/2 left-0 size-4 -translate-y-1/2 text-muted-foreground" />
        <Input
          value={query}
          onChange={(event) => setQuery(event.target.value)}
          placeholder="Search routes, features, or methods"
          className="h-11 pl-7"
          aria-label="Search system features"
        />
      </div>
      {visible.length === 0 ? (
        <div className="bg-card ring-1 ring-border">
          <EmptyState
            icon={Search}
            title="No matching capability"
            description="Try “transfer”, “wallet”, “POST”, or “webhook”."
          />
        </div>
      ) : (
        <div className="grid items-start gap-5 xl:grid-cols-2">
          {visible.map((group) => (
            <section key={group.title} className="bg-card ring-1 ring-border">
              <div className="flex items-start gap-4 border-b border-border p-5 sm:p-6">
                <span className="grid size-9 shrink-0 place-items-center bg-primary/10 text-primary">
                  <group.icon className="size-4" />
                </span>
                <div className="min-w-0 flex-1">
                  <h2 className="text-sm font-semibold">{group.title}</h2>
                  <p className="mt-1 text-xs leading-5 text-muted-foreground">
                    {group.description}
                  </p>
                </div>
                <Button
                  variant="ghost"
                  size="icon-sm"
                  onClick={() =>
                    void routerNavigate({ to: pathFor(group.page) })
                  }
                  aria-label={`Open ${group.title}`}
                >
                  <ArrowUpRight />
                </Button>
              </div>
              <div className="divide-y divide-border">
                {group.routes.map(([method, path, description]) => (
                  <div key={`${method}-${path}`} className="px-5 py-4 sm:px-6">
                    <div className="flex items-center gap-3">
                      <Badge className="w-14 font-mono text-[9px]">
                        {method}
                      </Badge>
                      <code className="min-w-0 flex-1 truncate text-[11px] text-muted-foreground">
                        {path}
                      </code>
                    </div>
                    <p className="mt-2 pl-[68px] text-xs">{description}</p>
                  </div>
                ))}
              </div>
            </section>
          ))}
        </div>
      )}
    </div>
  )
}
