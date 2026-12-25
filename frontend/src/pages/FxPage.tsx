import { PageHeader } from "@/components/molecules/page-header"
import { FxTicket } from "@/components/organisms/fx-ticket"
import { useGateway } from "@/hooks/use-gateway"
import { pageMeta } from "@/lib/navigation"

export function FxPage() {
  const { wallets } = useGateway()
  return (
    <div className="space-y-8">
      <PageHeader
        eyebrow="Wallet / FX"
        title={pageMeta.fx.title}
        description={pageMeta.fx.description}
      />
      <FxTicket />
      <section className="grid gap-5 text-xs leading-5 text-muted-foreground sm:grid-cols-3">
        <div>
          <strong className="mb-1 block text-foreground">
            One quote, one conversion
          </strong>
          Quotes expire and cannot be reused. Request a fresh quote when the
          rate expires.
        </div>
        <div>
          <strong className="mb-1 block text-foreground">
            Exact minor units
          </strong>
          Amounts cross the gateway as integers, so no floating-point rounding
          reaches the ledger.
        </div>
        <div>
          <strong className="mb-1 block text-foreground">
            Both wallets required
          </strong>
          You have {wallets.length} wallet{wallets.length === 1 ? "" : "s"}.
          Open source and destination currency wallets before converting.
        </div>
      </section>
    </div>
  )
}
