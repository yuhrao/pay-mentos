import { useRef, useState, type FormEvent } from "react"
import {
  ArrowDown,
  ArrowRight,
  CheckCircle2,
  LoaderCircle,
  Repeat2,
} from "lucide-react"

import { MoneyText } from "@/components/atoms/money-text"
import { Button } from "@/components/atoms/ui/button"
import { Input } from "@/components/atoms/ui/input"
import {
  Select,
  SelectContent,
  SelectItem,
  SelectTrigger,
  SelectValue,
} from "@/components/atoms/ui/select"
import { CopyValue } from "@/components/molecules/copy-value"
import { FormError } from "@/components/molecules/form-error"
import { FormField } from "@/components/molecules/form-field"
import { SectionHeader } from "@/components/molecules/section-header"
import { useGateway } from "@/hooks/use-gateway"
import {
  currencies,
  formatTime,
  toMinorUnits,
  type Currency,
  type FxQuote,
} from "@/lib/gateway-types"

export function FxTicket() {
  const { quoteFx, convertFx } = useGateway()
  const [from, setFrom] = useState<Currency>("USD")
  const [to, setTo] = useState<Currency>("EUR")
  const [amount, setAmount] = useState("1000.00")
  const [quote, setQuote] = useState<FxQuote | null>(null)
  const [busy, setBusy] = useState(false)
  const [error, setError] = useState("")
  const idempotencyKey = useRef(crypto.randomUUID())

  const invalidate = () => {
    setQuote(null)
    setError("")
    idempotencyKey.current = crypto.randomUUID()
  }

  const submit = async (event: FormEvent) => {
    event.preventDefault()
    setBusy(true)
    setError("")
    try {
      const nextQuote = await quoteFx({
        from,
        to,
        sellAmount: toMinorUnits(amount),
      })
      idempotencyKey.current = crypto.randomUUID()
      setQuote(nextQuote)
    } catch (reason) {
      setError(reason instanceof Error ? reason.message : "Quote not created.")
    } finally {
      setBusy(false)
    }
  }

  const convert = async () => {
    if (!quote) {
      return
    }
    setBusy(true)
    setError("")
    try {
      const converted = await convertFx(quote, idempotencyKey.current)
      setQuote(converted)
    } catch (reason) {
      setError(
        reason instanceof Error ? reason.message : "Conversion not completed."
      )
    } finally {
      setBusy(false)
    }
  }

  return (
    <section className="bg-card ring-1 ring-border">
      <SectionHeader
        title="Exchange ticket"
        description="Quote first. Nothing converts until you confirm the exact result."
      />
      <div className="grid lg:grid-cols-[0.85fr_1.15fr]">
        <form
          onSubmit={submit}
          className="grid content-start gap-6 p-5 sm:p-7 lg:border-r lg:border-border"
        >
          <FormField label="You sell" htmlFor="fx-amount">
            <div className="grid grid-cols-[1fr_110px] items-end gap-4">
              <Input
                id="fx-amount"
                type="number"
                min="0.01"
                step="0.01"
                value={amount}
                onChange={(event) => {
                  setAmount(event.target.value)
                  invalidate()
                }}
                className="text-2xl font-medium tracking-[-0.03em]"
                required
              />
              <Select
                value={from}
                onValueChange={(value) => {
                  setFrom(value as Currency)
                  invalidate()
                }}
              >
                <SelectTrigger className="w-full" aria-label="Sell currency">
                  <SelectValue />
                </SelectTrigger>
                <SelectContent>
                  {currencies.map((currency) => (
                    <SelectItem key={currency} value={currency}>
                      {currency}
                    </SelectItem>
                  ))}
                </SelectContent>
              </Select>
            </div>
          </FormField>
          <Button
            type="button"
            variant="ghost"
            size="icon-sm"
            className="justify-self-center"
            onClick={() => {
              setFrom(to)
              setTo(from)
              invalidate()
            }}
            aria-label="Swap currencies"
          >
            <ArrowDown />
          </Button>
          <FormField label="You buy">
            <Select
              value={to}
              onValueChange={(value) => {
                setTo(value as Currency)
                invalidate()
              }}
            >
              <SelectTrigger className="w-full" aria-label="Buy currency">
                <SelectValue />
              </SelectTrigger>
              <SelectContent>
                {currencies
                  .filter((currency) => currency !== from)
                  .map((currency) => (
                    <SelectItem key={currency} value={currency}>
                      {currency}
                    </SelectItem>
                  ))}
              </SelectContent>
            </Select>
          </FormField>
          <Button type="submit" disabled={busy || from === to || !amount}>
            {busy && !quote ? (
              <LoaderCircle className="animate-spin" />
            ) : (
              <Repeat2 />
            )}
            Get a quote
          </Button>
        </form>
        <div className="relative min-h-[390px] border-t border-dashed border-border p-5 sm:p-7 lg:border-t-0">
          <span className="absolute top-[-9px] left-[-9px] hidden size-[18px] rounded-full bg-background lg:block" />
          <span className="absolute bottom-[-9px] left-[-9px] hidden size-[18px] rounded-full bg-background lg:block" />
          {!quote ? (
            <div className="flex h-full min-h-72 flex-col items-center justify-center text-center">
              <Repeat2
                className="size-7 text-muted-foreground"
                strokeWidth={1.25}
              />
              <h3 className="mt-4 text-sm font-semibold">
                Your quote will appear here
              </h3>
              <p className="mt-2 max-w-xs text-xs leading-5 text-muted-foreground">
                See the exchange rate, fee, destination amount, and expiry
                before you commit.
              </p>
            </div>
          ) : (
            <div className="flex h-full flex-col">
              <div className="flex items-center justify-between gap-3">
                <span className="font-mono text-[10px] tracking-wider text-muted-foreground uppercase">
                  {quote.transaction_id
                    ? "Conversion complete"
                    : "Quoted exchange"}
                </span>
                {quote.transaction_id ? (
                  <CheckCircle2 className="size-5 text-emerald-600" />
                ) : (
                  <CopyValue value={quote.id} />
                )}
              </div>
              <div className="my-auto grid grid-cols-[1fr_auto_1fr] items-center gap-4 py-8">
                <div>
                  <span className="text-[11px] text-muted-foreground">
                    Sell
                  </span>
                  <MoneyText
                    amount={quote.sell.amount}
                    currency={quote.sell.currency}
                    className="mt-2 block text-2xl font-medium tracking-[-0.04em]"
                  />
                </div>
                <ArrowRight className="size-5 text-primary" />
                <div className="text-right">
                  <span className="text-[11px] text-muted-foreground">Buy</span>
                  <MoneyText
                    amount={quote.buy.amount}
                    currency={quote.buy.currency}
                    className="mt-2 block text-2xl font-medium tracking-[-0.04em]"
                  />
                </div>
              </div>
              <dl className="grid grid-cols-3 gap-3 border-y border-border py-4 text-xs">
                <div>
                  <dt className="text-muted-foreground">Rate</dt>
                  <dd className="mt-1 font-mono">{quote.rate}</dd>
                </div>
                <div>
                  <dt className="text-muted-foreground">Fee</dt>
                  <dd className="mt-1">
                    <MoneyText
                      amount={quote.fee.amount}
                      currency={quote.fee.currency}
                    />
                  </dd>
                </div>
                <div>
                  <dt className="text-muted-foreground">Expires</dt>
                  <dd className="mt-1">{formatTime(quote.expires_at)}</dd>
                </div>
              </dl>
              {!quote.transaction_id && (
                <Button
                  className="mt-5 w-full"
                  onClick={convert}
                  disabled={busy}
                >
                  {busy && <LoaderCircle className="animate-spin" />}
                  Confirm conversion
                </Button>
              )}
            </div>
          )}
          <FormError message={error} />
        </div>
      </div>
    </section>
  )
}
