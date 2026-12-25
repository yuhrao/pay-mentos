import { useState } from "react"
import { RefreshCw, Send } from "lucide-react"

import { Button } from "@/components/atoms/ui/button"
import { PageHeader } from "@/components/molecules/page-header"
import {
  TransferBoard,
  TransferDialog,
} from "@/components/organisms/transfer-center"
import { useGateway } from "@/hooks/use-gateway"
import { pageMeta } from "@/lib/navigation"

const steps = [
  ["Pending", "Request accepted with its idempotency key."],
  ["Funds held", "Source funds are reserved by the ledger."],
  ["In review", "Risk checks require a reviewer before settlement."],
  ["Completed", "The destination wallet has been credited."],
]

export function TransfersPage() {
  const { wallets, transfers, refreshAccount, loadingAccount } = useGateway()
  const [open, setOpen] = useState(false)

  return (
    <div className="space-y-8">
      <PageHeader
        eyebrow="Payments / Sagas"
        title={pageMeta.transfers.title}
        description={pageMeta.transfers.description}
        actions={
          <>
            <Button
              variant="outline"
              onClick={() => void refreshAccount()}
              disabled={loadingAccount}
            >
              <RefreshCw className={loadingAccount ? "animate-spin" : ""} />{" "}
              Refresh
            </Button>
            <Button
              onClick={() => setOpen(true)}
              disabled={wallets.length === 0}
            >
              <Send /> New transfer
            </Button>
          </>
        }
      />
      <TransferBoard />
      <section className="grid gap-px bg-border ring-1 ring-border sm:grid-cols-2 xl:grid-cols-4">
        {steps.map(([title, description], index) => (
          <div key={title} className="bg-card p-5">
            <span className="font-mono text-[9px] text-primary">
              0{index + 1}
            </span>
            <h2 className="mt-3 text-xs font-semibold">{title}</h2>
            <p className="mt-2 text-xs leading-5 text-muted-foreground">
              {description}
            </p>
          </div>
        ))}
      </section>
      <p className="text-xs text-muted-foreground">
        {transfers.length} known transfer{transfers.length === 1 ? "" : "s"} in
        this workspace. Real-gateway mode lists records created or looked up on
        this device.
      </p>
      <TransferDialog open={open} onOpenChange={setOpen} />
    </div>
  )
}
