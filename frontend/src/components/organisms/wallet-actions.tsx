import { useRef, useState, type FormEvent } from "react"
import { LoaderCircle } from "lucide-react"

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
import { FormError } from "@/components/molecules/form-error"
import { FormField } from "@/components/molecules/form-field"
import { useGateway } from "@/hooks/use-gateway"
import {
  currencies,
  toMinorUnits,
  type Currency,
  type Wallet,
} from "@/lib/gateway-types"

export function CreateWalletDialog({
  open,
  onOpenChange,
}: {
  open: boolean
  onOpenChange: (open: boolean) => void
}) {
  const { createWallet } = useGateway()
  const [currency, setCurrency] = useState<Currency>("USD")
  const [busy, setBusy] = useState(false)
  const [error, setError] = useState("")

  const submit = async (event: FormEvent) => {
    event.preventDefault()
    setBusy(true)
    setError("")
    try {
      await createWallet(currency)
      onOpenChange(false)
    } catch (reason) {
      setError(reason instanceof Error ? reason.message : "Wallet not created.")
    } finally {
      setBusy(false)
    }
  }

  return (
    <Dialog open={open} onOpenChange={onOpenChange}>
      <DialogContent>
        <DialogHeader>
          <DialogTitle>Open a wallet</DialogTitle>
          <DialogDescription>
            One wallet per currency. Balances are tracked in the double-entry
            ledger.
          </DialogDescription>
        </DialogHeader>
        <form onSubmit={submit} className="grid gap-6">
          <FormField label="Currency" hint="ISO 4217">
            <Select
              value={currency}
              onValueChange={(value) => setCurrency(value as Currency)}
            >
              <SelectTrigger className="w-full" aria-label="Wallet currency">
                <SelectValue />
              </SelectTrigger>
              <SelectContent>
                {currencies.map((code) => (
                  <SelectItem key={code} value={code}>
                    {code}
                  </SelectItem>
                ))}
              </SelectContent>
            </Select>
          </FormField>
          <FormError message={error} />
          <DialogFooter>
            <Button
              type="button"
              variant="outline"
              onClick={() => onOpenChange(false)}
            >
              Cancel
            </Button>
            <Button type="submit" disabled={busy}>
              {busy && <LoaderCircle className="animate-spin" />}
              Open wallet
            </Button>
          </DialogFooter>
        </form>
      </DialogContent>
    </Dialog>
  )
}

export function DepositDialog({
  wallet,
  onClose,
}: {
  wallet: Wallet | null
  onClose: () => void
}) {
  const { deposit } = useGateway()
  const [amount, setAmount] = useState("")
  const [busy, setBusy] = useState(false)
  const [error, setError] = useState("")
  const idempotencyKey = useRef(crypto.randomUUID())

  const submit = async (event: FormEvent) => {
    event.preventDefault()
    if (!wallet) {
      return
    }
    setBusy(true)
    setError("")
    try {
      await deposit(
        wallet.id,
        toMinorUnits(amount),
        wallet.currency,
        idempotencyKey.current
      )
      idempotencyKey.current = crypto.randomUUID()
      setAmount("")
      onClose()
    } catch (reason) {
      setError(
        reason instanceof Error ? reason.message : "Deposit not completed."
      )
    } finally {
      setBusy(false)
    }
  }

  return (
    <Dialog open={Boolean(wallet)} onOpenChange={(open) => !open && onClose()}>
      <DialogContent>
        <DialogHeader>
          <DialogTitle>Add funds</DialogTitle>
          <DialogDescription>
            Deposit into your {wallet?.currency} wallet. The retry key stays
            fixed if this request needs another attempt.
          </DialogDescription>
        </DialogHeader>
        <form onSubmit={submit} className="grid gap-6">
          <FormField
            label="Amount"
            hint={wallet?.currency}
            htmlFor="deposit-amount"
          >
            <Input
              id="deposit-amount"
              type="number"
              inputMode="decimal"
              min="0.01"
              step="0.01"
              placeholder="0.00"
              value={amount}
              onChange={(event) => setAmount(event.target.value)}
              required
              autoFocus
            />
          </FormField>
          <FormError message={error} />
          <DialogFooter>
            <Button type="button" variant="outline" onClick={onClose}>
              Cancel
            </Button>
            <Button type="submit" disabled={busy || !amount}>
              {busy && <LoaderCircle className="animate-spin" />}
              Add funds
            </Button>
          </DialogFooter>
        </form>
      </DialogContent>
    </Dialog>
  )
}

export function LookupWalletDialog({
  open,
  onOpenChange,
}: {
  open: boolean
  onOpenChange: (open: boolean) => void
}) {
  const { getWallet } = useGateway()
  const [id, setId] = useState("")
  const [busy, setBusy] = useState(false)
  const [error, setError] = useState("")

  const submit = async (event: FormEvent) => {
    event.preventDefault()
    setBusy(true)
    setError("")
    try {
      await getWallet(id.trim())
      setId("")
      onOpenChange(false)
    } catch (reason) {
      setError(reason instanceof Error ? reason.message : "Wallet not found.")
    } finally {
      setBusy(false)
    }
  }

  return (
    <Dialog open={open} onOpenChange={onOpenChange}>
      <DialogContent>
        <DialogHeader>
          <DialogTitle>Find a wallet</DialogTitle>
          <DialogDescription>
            Add one of your existing wallets by its gateway ID.
          </DialogDescription>
        </DialogHeader>
        <form onSubmit={submit} className="grid gap-6">
          <FormField label="Wallet ID" htmlFor="wallet-lookup">
            <Input
              id="wallet-lookup"
              value={id}
              onChange={(event) => setId(event.target.value)}
              placeholder="a4f4bfa2-b75f-…"
              className="font-mono text-xs"
              required
              autoFocus
            />
          </FormField>
          <FormError message={error} />
          <DialogFooter>
            <Button
              type="button"
              variant="outline"
              onClick={() => onOpenChange(false)}
            >
              Cancel
            </Button>
            <Button type="submit" disabled={busy || !id.trim()}>
              {busy && <LoaderCircle className="animate-spin" />}
              Find wallet
            </Button>
          </DialogFooter>
        </form>
      </DialogContent>
    </Dialog>
  )
}
