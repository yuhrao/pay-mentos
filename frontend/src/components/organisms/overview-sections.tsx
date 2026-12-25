import {
  ArrowRight,
  ArrowUpRight,
  Coins,
  Plus,
  Send,
  WalletCards,
  Webhook,
} from "lucide-react"

import { useNavigate } from "@tanstack/react-router"

import { Button } from "@/components/atoms/ui/button"
import { EmptyState } from "@/components/molecules/empty-state"
import { SectionHeader } from "@/components/molecules/section-header"
import { WalletCard } from "@/components/molecules/wallet-card"
import { useGateway } from "@/hooks/use-gateway"
import type { Wallet } from "@/lib/gateway-types"

export function WalletOverview({
  onDeposit,
  onCreate,
}: {
  onDeposit: (wallet: Wallet) => void
  onCreate: () => void
}) {
  const { wallets } = useGateway()
  const routerNavigate = useNavigate()
  return (
    <section>
      <div className="mb-4 flex items-center justify-between">
        <div>
          <h2 className="text-sm font-semibold">Your wallets</h2>
          <p className="mt-1 text-xs text-muted-foreground">
            Exact available balances by currency.
          </p>
        </div>
        <Button
          variant="ghost"
          size="sm"
          onClick={() => void routerNavigate({ to: "/wallets" })}
        >
          View all <ArrowUpRight />
        </Button>
      </div>
      {wallets.length === 0 ? (
        <div className="bg-card ring-1 ring-border">
          <EmptyState
            icon={WalletCards}
            title="Open your first wallet"
            description="A wallet gives you a ledger-backed balance in one currency."
            action={
              <Button onClick={onCreate}>
                <Plus /> Open wallet
              </Button>
            }
          />
        </div>
      ) : (
        <div className="grid gap-4 md:grid-cols-2 2xl:grid-cols-3">
          {wallets.slice(0, 3).map((wallet) => (
            <WalletCard key={wallet.id} wallet={wallet} onDeposit={onDeposit} />
          ))}
        </div>
      )}
    </section>
  )
}

export function QuickActions({
  onTransfer,
  onDeposit,
  onCreateWallet,
}: {
  onTransfer: () => void
  onDeposit: () => void
  onCreateWallet: () => void
}) {
  const { transfers, endpoints } = useGateway()
  const routerNavigate = useNavigate()
  const inFlight = transfers.filter((transfer) =>
    ["pending", "in_review", "funds_held", "compensating"].includes(
      transfer.state
    )
  ).length

  return (
    <aside className="space-y-4">
      <section className="bg-foreground p-5 text-background sm:p-6">
        <p className="font-mono text-[9px] tracking-[0.16em] text-background/60 uppercase">
          Money operations
        </p>
        <h2 className="mt-3 text-xl font-medium tracking-[-0.035em]">
          Move money with a clear trail.
        </h2>
        <p className="mt-2 text-xs leading-5 text-background/60">
          Review every transfer before an idempotent, tracked submission.
        </p>
        <div className="mt-6 grid gap-2">
          <Button
            onClick={onTransfer}
            className="w-full justify-between bg-primary text-primary-foreground hover:bg-primary/85"
          >
            <span className="flex items-center gap-2">
              <Send /> New transfer
            </span>
            <ArrowRight />
          </Button>
          <Button
            variant="outline"
            onClick={onDeposit}
            className="w-full justify-start border-background/20 text-background hover:bg-background/10 hover:text-background"
          >
            <Plus /> Add funds
          </Button>
          <Button
            variant="ghost"
            onClick={onCreateWallet}
            className="w-full justify-start text-background/70 hover:bg-background/10 hover:text-background"
          >
            <WalletCards /> Open a wallet
          </Button>
        </div>
      </section>
      <section className="grid grid-cols-2 bg-card ring-1 ring-border">
        <button
          className="p-5 text-left transition-colors hover:bg-muted/50"
          onClick={() => void routerNavigate({ to: "/transfers" })}
        >
          <span className="block text-2xl font-medium tracking-[-0.04em] tabular-nums">
            {inFlight}
          </span>
          <span className="mt-1 block text-[11px] text-muted-foreground">
            Transfers in flight
          </span>
        </button>
        <button
          className="border-l border-border p-5 text-left transition-colors hover:bg-muted/50"
          onClick={() => void routerNavigate({ to: "/webhooks" })}
        >
          <span className="block text-2xl font-medium tracking-[-0.04em] tabular-nums">
            {endpoints.length}
          </span>
          <span className="mt-1 block text-[11px] text-muted-foreground">
            Active endpoints
          </span>
        </button>
      </section>
      <section className="bg-card ring-1 ring-border">
        <SectionHeader title="Continue with" />
        <div className="divide-y divide-border">
          <button
            className="flex w-full items-center gap-3 px-5 py-4 text-left text-xs hover:bg-muted/50"
            onClick={() => void routerNavigate({ to: "/fx" })}
          >
            <Coins className="size-4 text-primary" /> Exchange currency{" "}
            <ArrowUpRight className="ml-auto size-3.5" />
          </button>
          <button
            className="flex w-full items-center gap-3 px-5 py-4 text-left text-xs hover:bg-muted/50"
            onClick={() => void routerNavigate({ to: "/webhooks" })}
          >
            <Webhook className="size-4 text-primary" /> Connect webhooks{" "}
            <ArrowUpRight className="ml-auto size-3.5" />
          </button>
        </div>
      </section>
    </aside>
  )
}
