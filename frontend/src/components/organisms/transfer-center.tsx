import { useState, type FormEvent } from "react"
import {
  ArrowRight,
  LoaderCircle,
  RefreshCw,
  Send,
  ShieldCheck,
} from "lucide-react"

import { MoneyText } from "@/components/atoms/money-text"
import { StatusBadge } from "@/components/atoms/status-badge"
import { Button } from "@/components/atoms/ui/button"
import {
  Dialog,
  DialogContent,
  DialogDescription,
  DialogFooter,
  DialogHeader,
  DialogTitle,
} from "@/components/atoms/ui/dialog"
import { Input } from "@/components/atoms/ui/input"
import {
  Select,
  SelectContent,
  SelectItem,
  SelectTrigger,
  SelectValue,
} from "@/components/atoms/ui/select"
import {
  Table,
  TableBody,
  TableCell,
  TableHead,
  TableHeader,
  TableRow,
} from "@/components/atoms/ui/table"
import { CopyValue } from "@/components/molecules/copy-value"
import { EmptyState } from "@/components/molecules/empty-state"
import { FormError } from "@/components/molecules/form-error"
import { FormField } from "@/components/molecules/form-field"
import { SectionHeader } from "@/components/molecules/section-header"
import { useGateway } from "@/hooks/use-gateway"
import { formatTime, shortId, toMinorUnits } from "@/lib/gateway-types"

export function TransferDialog({
  open,
  onOpenChange,
}: {
  open: boolean
  onOpenChange: (open: boolean) => void
}) {
  const { wallets, createTransfer } = useGateway()
  const [sourceId, setSourceId] = useState("")
  const [destination, setDestination] = useState("")
  const [amount, setAmount] = useState("")
  const [review, setReview] = useState(false)
  const [busy, setBusy] = useState(false)
  const [error, setError] = useState("")
  const [idempotencyKey, setIdempotencyKey] = useState(() =>
    crypto.randomUUID()
  )
  const selectedSourceId = sourceId || wallets[0]?.id || ""
  const source = wallets.find((wallet) => wallet.id === selectedSourceId)

  const submit = async (event: FormEvent) => {
    event.preventDefault()
    setError("")
    if (!source || !destination.trim() || toMinorUnits(amount) <= 0) {
      setError(
        "Choose a source, enter a destination wallet ID, and add an amount."
      )
      return
    }
    if (!review) {
      setReview(true)
      return
    }
    setBusy(true)
    try {
      await createTransfer(
        {
          from: source.id,
          to: destination.trim(),
          amount: toMinorUnits(amount),
          currency: source.currency,
        },
        idempotencyKey
      )
      setIdempotencyKey(crypto.randomUUID())
      setDestination("")
      setAmount("")
      setReview(false)
      onOpenChange(false)
    } catch (reason) {
      setError(
        reason instanceof Error ? reason.message : "Transfer not submitted."
      )
    } finally {
      setBusy(false)
    }
  }

  return (
    <Dialog
      open={open}
      onOpenChange={(nextOpen) => {
        setReview(false)
        setError("")
        onOpenChange(nextOpen)
      }}
    >
      <DialogContent className="sm:max-w-lg">
        <DialogHeader>
          <DialogTitle>
            {review ? "Review transfer" : "New transfer"}
          </DialogTitle>
          <DialogDescription>
            {review
              ? "Confirm the exact amount and destination before money moves."
              : "Transfers run as tracked sagas. Your retry key protects against duplicate submissions."}
          </DialogDescription>
        </DialogHeader>
        <form onSubmit={submit} className="grid gap-6">
          {!review ? (
            <>
              <FormField label="From" hint="Available balance">
                <Select
                  value={selectedSourceId}
                  onValueChange={(value) => setSourceId(value as string)}
                >
                  <SelectTrigger className="w-full" aria-label="Source wallet">
                    <SelectValue placeholder="Choose a wallet" />
                  </SelectTrigger>
                  <SelectContent>
                    {wallets.map((wallet) => (
                      <SelectItem key={wallet.id} value={wallet.id}>
                        {wallet.currency} · {shortId(wallet.id)}
                      </SelectItem>
                    ))}
                  </SelectContent>
                </Select>
              </FormField>
              <FormField
                label="Destination wallet ID"
                htmlFor="transfer-destination"
              >
                <Input
                  id="transfer-destination"
                  value={destination}
                  onChange={(event) => setDestination(event.target.value)}
                  placeholder="Destination wallet UUID"
                  className="font-mono text-xs"
                  required
                />
              </FormField>
              <FormField
                label="Amount"
                hint={source?.currency}
                htmlFor="transfer-amount"
              >
                <Input
                  id="transfer-amount"
                  type="number"
                  min="0.01"
                  step="0.01"
                  inputMode="decimal"
                  placeholder="0.00"
                  value={amount}
                  onChange={(event) => setAmount(event.target.value)}
                  required
                />
              </FormField>
            </>
          ) : (
            source && (
              <div className="border-y border-border py-5">
                <MoneyText
                  amount={toMinorUnits(amount)}
                  currency={source.currency}
                  className="block text-3xl font-medium tracking-[-0.04em]"
                />
                <div className="mt-5 grid grid-cols-[1fr_auto_1fr] items-center gap-3 text-xs">
                  <div className="min-w-0">
                    <span className="mb-1 block text-muted-foreground">
                      From
                    </span>
                    <span className="font-mono break-all">{source.id}</span>
                  </div>
                  <ArrowRight className="size-4 text-primary" />
                  <div className="min-w-0 text-right">
                    <span className="mb-1 block text-muted-foreground">To</span>
                    <span className="font-mono break-all">{destination}</span>
                  </div>
                </div>
                <div className="mt-5 flex items-center gap-2 bg-muted px-3 py-2 text-xs text-muted-foreground">
                  <ShieldCheck className="size-4 text-primary" />
                  Idempotent submission · {idempotencyKey.slice(0, 8)}
                </div>
              </div>
            )
          )}
          <FormError message={error} />
          <DialogFooter>
            <Button
              type="button"
              variant="outline"
              onClick={() => (review ? setReview(false) : onOpenChange(false))}
            >
              {review ? "Edit transfer" : "Cancel"}
            </Button>
            <Button type="submit" disabled={busy || wallets.length === 0}>
              {busy ? <LoaderCircle className="animate-spin" /> : <Send />}
              {review ? "Confirm and send" : "Review transfer"}
            </Button>
          </DialogFooter>
        </form>
      </DialogContent>
    </Dialog>
  )
}

export function TransferBoard({ limit }: { limit?: number }) {
  const { transfers, refreshTransfer } = useGateway()
  const [refreshing, setRefreshing] = useState("")
  const visible = limit ? transfers.slice(0, limit) : transfers

  const refresh = async (id: string) => {
    setRefreshing(id)
    try {
      await refreshTransfer(id)
    } finally {
      setRefreshing("")
    }
  }

  return (
    <section className="min-w-0 bg-card ring-1 ring-border">
      <SectionHeader
        title="Transfer status board"
        description="Each row keeps its identity as the saga advances."
      />
      {visible.length === 0 ? (
        <EmptyState
          icon={Send}
          title="No transfers yet"
          description="Send your first transfer and its saga will appear here."
        />
      ) : (
        <Table>
          <TableHeader>
            <TableRow>
              <TableHead>Transfer</TableHead>
              <TableHead>Route</TableHead>
              <TableHead>Amount</TableHead>
              <TableHead>State</TableHead>
              <TableHead>Updated</TableHead>
              <TableHead>
                <span className="sr-only">Actions</span>
              </TableHead>
            </TableRow>
          </TableHeader>
          <TableBody>
            {visible.map((transfer) => (
              <TableRow key={transfer.id}>
                <TableCell>
                  <CopyValue value={transfer.id} />
                </TableCell>
                <TableCell>
                  <div className="flex items-center gap-2 font-mono text-[11px] text-muted-foreground">
                    <span>{shortId(transfer.from)}</span>
                    <ArrowRight className="size-3 text-primary" />
                    <span>{shortId(transfer.to)}</span>
                  </div>
                </TableCell>
                <TableCell>
                  <MoneyText
                    amount={transfer.amount}
                    currency={transfer.currency}
                    className="font-medium"
                  />
                </TableCell>
                <TableCell>
                  <StatusBadge state={transfer.state} />
                </TableCell>
                <TableCell className="text-xs text-muted-foreground">
                  {formatTime(transfer.updated_at)}
                </TableCell>
                <TableCell>
                  <Button
                    variant="ghost"
                    size="icon-sm"
                    onClick={() => refresh(transfer.id)}
                    disabled={refreshing === transfer.id}
                    aria-label={`Refresh transfer ${transfer.id}`}
                  >
                    <RefreshCw
                      className={
                        refreshing === transfer.id ? "animate-spin" : ""
                      }
                    />
                  </Button>
                </TableCell>
              </TableRow>
            ))}
          </TableBody>
        </Table>
      )}
    </section>
  )
}
