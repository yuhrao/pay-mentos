import { Badge } from "@/components/atoms/ui/badge"
import { cn } from "cn"

const styles: Record<string, string> = {
  completed: "text-emerald-700 dark:text-emerald-400",
  delivered: "text-emerald-700 dark:text-emerald-400",
  pending: "text-amber-700 dark:text-amber-400",
  in_review: "text-amber-700 dark:text-amber-400",
  retrying: "text-amber-700 dark:text-amber-400",
  funds_held: "text-sky-700 dark:text-sky-400",
  compensating: "text-sky-700 dark:text-sky-400",
  failed: "text-destructive",
  reversed: "text-muted-foreground",
}

const labels: Record<string, string> = {
  in_review: "In review",
  funds_held: "Funds held",
  compensating: "Compensating",
}

export function StatusBadge({
  state,
  className,
}: {
  state: string
  className?: string
}) {
  return (
    <Badge
      variant="secondary"
      className={cn("gap-2", styles[state], className)}
    >
      <span className="size-1.5 rounded-full bg-current" aria-hidden="true" />
      {labels[state] ?? state.charAt(0).toUpperCase() + state.slice(1)}
    </Badge>
  )
}
