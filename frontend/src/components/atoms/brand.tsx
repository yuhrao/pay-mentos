import { ArrowLeftRight } from "lucide-react"

import { cn } from "cn"

export function Brand({
  compact = false,
  className,
}: {
  compact?: boolean
  className?: string
}) {
  return (
    <div className={cn("flex items-center gap-3", className)}>
      <span className="grid size-9 place-items-center bg-primary text-primary-foreground">
        <ArrowLeftRight className="size-4" strokeWidth={2.25} />
      </span>
      {!compact && (
        <span className="leading-none">
          <span className="block text-[17px] font-bold tracking-[-0.04em]">
            pay-mentos
          </span>
          <span className="mt-1 block font-mono text-[9px] tracking-[0.18em] text-muted-foreground uppercase">
            Payment operations
          </span>
        </span>
      )}
    </div>
  )
}
