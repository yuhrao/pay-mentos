import { Plus, WalletMinimal } from "lucide-react"

import { MoneyText } from "@/components/atoms/money-text"
import { Button } from "@/components/atoms/ui/button"
import { CopyValue } from "@/components/molecules/copy-value"
import type { Wallet } from "@/lib/gateway-types"

export function WalletCard({
  wallet,
  onDeposit,
}: {
  wallet: Wallet
  onDeposit: (wallet: Wallet) => void
}) {
  return (
    <article className="group relative min-w-0 bg-card p-5 ring-1 ring-border transition-colors hover:bg-muted/30 sm:p-6">
      <div className="flex items-start justify-between gap-4">
        <div className="flex items-center gap-2 text-muted-foreground">
          <WalletMinimal className="size-4" strokeWidth={1.75} />
          <span className="font-mono text-[10px] tracking-[0.14em] uppercase">
            {wallet.currency} wallet
          </span>
        </div>
        <Button
          variant="ghost"
          size="icon-sm"
          className="size-8"
          onClick={() => onDeposit(wallet)}
          aria-label={`Add funds to ${wallet.currency} wallet`}
        >
          <Plus />
        </Button>
      </div>
      <MoneyText
        amount={wallet.balance}
        currency={wallet.currency}
        className="mt-7 block text-[1.85rem] font-medium tracking-[-0.045em]"
      />
      <div className="mt-5 flex items-center justify-between gap-3 border-t border-dashed border-border pt-4">
        <CopyValue value={wallet.id} />
        <span className="text-[11px] text-muted-foreground">Available</span>
      </div>
    </article>
  )
}
