import { cn } from "cn"

import { formatMoney, type Currency } from "@/lib/gateway-types"

export function MoneyText({
  amount,
  currency,
  className,
}: {
  amount: number
  currency: Currency
  className?: string
}) {
  return (
    <span className={cn("tabular-nums", className)}>
      {formatMoney(amount, currency)}
    </span>
  )
}
