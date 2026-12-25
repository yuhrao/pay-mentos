import * as React from "react"

import { Input } from "@/components/atoms/ui/input"
import { formatMoneyInput, type Currency } from "@/lib/gateway-types"

/**
 * A money field that fills from the right, like a till: typing 1, 2, 5 shows
 * 0.01, 0.12, 1.25. `value` is minor units (cents), never a float.
 */
export function MoneyInput({
  value,
  onAmountChange,
  currency,
  ...props
}: {
  value: number
  // Named differently from the Input primitive's own onValueChange, which it consumes.
  onAmountChange: (minorUnits: number) => void
  currency: Currency
  id?: string
  className?: string
  autoFocus?: boolean
}) {
  const ref = React.useRef<HTMLInputElement>(null)

  // Every keystroke reformats the whole field, so the caret belongs at the end.
  const edit = (next: number) => {
    onAmountChange(Math.max(0, Math.min(next, 100_000_000)))
    requestAnimationFrame(() => {
      const input = ref.current
      if (input) {
        input.setSelectionRange(input.value.length, input.value.length)
      }
    })
  }

  return (
    <Input
      {...props}
      ref={ref}
      inputMode="numeric"
      value={formatMoneyInput(value, currency)}
      onChange={(event) => {
        // Whatever was typed or pasted, only its digits count: they are the cents.
        const digits = event.target.value.replace(/\D/g, "").replace(/^0+/, "")
        edit(digits ? Number(digits.slice(-9)) : 0)
      }}
      autoComplete="off"
    />
  )
}
