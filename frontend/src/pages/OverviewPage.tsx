import { useState } from "react"
import { Plus, Send } from "lucide-react"

import { Button } from "@/components/atoms/ui/button"
import { PageHeader } from "@/components/molecules/page-header"
import {
  QuickActions,
  WalletOverview,
} from "@/components/organisms/overview-sections"
import {
  TransferBoard,
  TransferDialog,
} from "@/components/organisms/transfer-center"
import {
  CreateWalletDialog,
  DepositDialog,
} from "@/components/organisms/wallet-actions"
import { useGateway } from "@/hooks/use-gateway"
import { displayName, type Wallet } from "@/lib/gateway-types"
import { pageMeta } from "@/lib/navigation"

export function OverviewPage() {
  const { session, wallets } = useGateway()
  const [transferOpen, setTransferOpen] = useState(false)
  const [createOpen, setCreateOpen] = useState(false)
  const [depositWallet, setDepositWallet] = useState<Wallet | null>(null)
  const firstName = displayName(session?.user.email ?? "").split(" ")[0]

  return (
    <div className="space-y-8">
      <PageHeader
        eyebrow="Operations / Overview"
        title={`Welcome back, ${firstName}.`}
        description={pageMeta.overview.description}
        actions={
          <>
            <Button
              variant="outline"
              onClick={() => setDepositWallet(wallets[0] ?? null)}
              disabled={wallets.length === 0}
            >
              <Plus /> Add funds
            </Button>
            <Button
              onClick={() => setTransferOpen(true)}
              disabled={wallets.length === 0}
            >
              <Send /> New transfer
            </Button>
          </>
        }
      />
      <WalletOverview
        onDeposit={setDepositWallet}
        onCreate={() => setCreateOpen(true)}
      />
      <div className="grid items-start gap-5 xl:grid-cols-[minmax(0,1fr)_310px]">
        <TransferBoard limit={5} />
        <QuickActions
          onTransfer={() => setTransferOpen(true)}
          onDeposit={() => setDepositWallet(wallets[0] ?? null)}
          onCreateWallet={() => setCreateOpen(true)}
        />
      </div>
      <TransferDialog open={transferOpen} onOpenChange={setTransferOpen} />
      <CreateWalletDialog open={createOpen} onOpenChange={setCreateOpen} />
      <DepositDialog
        wallet={depositWallet}
        onClose={() => setDepositWallet(null)}
      />
    </div>
  )
}
