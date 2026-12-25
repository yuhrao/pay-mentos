import { useState } from "react"
import { Plus, Search, Send, WalletCards } from "lucide-react"

import { MoneyText } from "@/components/atoms/money-text"
import { Button } from "@/components/atoms/ui/button"
import { CopyValue } from "@/components/molecules/copy-value"
import { EmptyState } from "@/components/molecules/empty-state"
import { PageHeader } from "@/components/molecules/page-header"
import { WalletCard } from "@/components/molecules/wallet-card"
import { TransferDialog } from "@/components/organisms/transfer-center"
import {
  CreateWalletDialog,
  DepositDialog,
  LookupWalletDialog,
} from "@/components/organisms/wallet-actions"
import { useGateway } from "@/hooks/use-gateway"
import { formatDate, type Wallet } from "@/lib/gateway-types"
import { pageMeta } from "@/lib/navigation"

export function WalletsPage() {
  const { wallets } = useGateway()
  const [createOpen, setCreateOpen] = useState(false)
  const [lookupOpen, setLookupOpen] = useState(false)
  const [transferOpen, setTransferOpen] = useState(false)
  const [depositWallet, setDepositWallet] = useState<Wallet | null>(null)

  return (
    <div className="space-y-8">
      <PageHeader
        eyebrow="Ledger / Accounts"
        title={pageMeta.wallets.title}
        description={pageMeta.wallets.description}
        actions={
          <>
            <Button variant="outline" onClick={() => setLookupOpen(true)}>
              <Search /> Find by ID
            </Button>
            <Button onClick={() => setCreateOpen(true)}>
              <Plus /> Open wallet
            </Button>
          </>
        }
      />
      {wallets.length === 0 ? (
        <div className="bg-card ring-1 ring-border">
          <EmptyState
            icon={WalletCards}
            title="No wallets in this workspace"
            description="Open a currency wallet or find one of your existing wallets by ID."
            action={
              <Button onClick={() => setCreateOpen(true)}>
                <Plus /> Open wallet
              </Button>
            }
          />
        </div>
      ) : (
        <div className="grid gap-4 md:grid-cols-2 2xl:grid-cols-3">
          {wallets.map((wallet) => (
            <WalletCard
              key={wallet.id}
              wallet={wallet}
              onDeposit={setDepositWallet}
            />
          ))}
        </div>
      )}
      <section className="bg-card ring-1 ring-border">
        <div className="flex flex-col justify-between gap-4 border-b border-border p-5 sm:flex-row sm:items-center sm:px-6">
          <div>
            <h2 className="text-sm font-semibold">Wallet register</h2>
            <p className="mt-1 text-xs text-muted-foreground">
              Gateway identifiers and opening dates.
            </p>
          </div>
          <Button
            size="sm"
            onClick={() => setTransferOpen(true)}
            disabled={wallets.length === 0}
          >
            <Send /> Send from a wallet
          </Button>
        </div>
        <div className="divide-y divide-border">
          {wallets.map((wallet) => (
            <div
              key={wallet.id}
              className="grid gap-3 px-5 py-4 text-xs sm:grid-cols-[1fr_1fr_auto] sm:items-center sm:px-6"
            >
              <CopyValue value={wallet.id} full />
              <div className="text-muted-foreground">
                {wallet.currency} · opened {formatDate(wallet.created_at)}
              </div>
              <MoneyText
                amount={wallet.balance}
                currency={wallet.currency}
                className="font-semibold"
              />
            </div>
          ))}
        </div>
      </section>
      <CreateWalletDialog open={createOpen} onOpenChange={setCreateOpen} />
      <LookupWalletDialog open={lookupOpen} onOpenChange={setLookupOpen} />
      <DepositDialog
        wallet={depositWallet}
        onClose={() => setDepositWallet(null)}
      />
      <TransferDialog open={transferOpen} onOpenChange={setTransferOpen} />
    </div>
  )
}
