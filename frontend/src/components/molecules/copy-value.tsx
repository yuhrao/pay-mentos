import { useState } from "react"
import { Check, Copy } from "lucide-react"

import { Button } from "@/components/atoms/ui/button"
import { cn } from "cn"
import { shortId } from "@/lib/gateway-types"

export function CopyValue({
  value,
  label,
  full = false,
  className,
}: {
  value: string
  label?: string
  full?: boolean
  className?: string
}) {
  const [copied, setCopied] = useState(false)

  const copy = async () => {
    await navigator.clipboard.writeText(value)
    setCopied(true)
    window.setTimeout(() => setCopied(false), 1500)
  }

  return (
    <span
      className={cn("inline-flex max-w-full items-center gap-1", className)}
    >
      <span
        className={cn("truncate font-mono text-[11px]", !full && "max-w-32")}
      >
        {label ?? (full ? value : shortId(value))}
      </span>
      <Button
        type="button"
        variant="ghost"
        size="icon-xs"
        className="size-6 text-muted-foreground"
        onClick={copy}
        aria-label={`Copy ${label ?? value}`}
      >
        {copied ? <Check className="text-emerald-600" /> : <Copy />}
      </Button>
    </span>
  )
}
