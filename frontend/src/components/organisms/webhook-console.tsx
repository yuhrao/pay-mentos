import { useEffect, useState } from "react"
import { RotateCcw, Trash2, Webhook } from "lucide-react"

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
import { SectionHeader } from "@/components/molecules/section-header"
import { useGateway } from "@/hooks/use-gateway"
import { formatTime } from "@/lib/gateway-types"
import type { WebhookEndpoint } from "@/lib/gateway-types"
import { cn } from "cn"

export function WebhookConsole() {
  const {
    endpoints,
    deliveries,
    loadDeliveries,
    replayDelivery,
    deleteEndpoint,
  } = useGateway()
  const [selectedKey, setSelectedId] = useState("")
  const [deleteTarget, setDeleteTarget] = useState<WebhookEndpoint | null>(null)
  const [error, setError] = useState("")
  const selectedId = selectedKey
    ? endpoints.find((endpoint) => endpoint.id === selectedKey)?.id
    : endpoints[0]?.id
  const selected = endpoints.find((endpoint) => endpoint.id === selectedId)
  const visibleDeliveries = deliveries.filter(
    (delivery) => delivery.endpoint_id === selected?.id
  )

  useEffect(() => {
    if (selectedId) {
      void loadDeliveries(selectedId).catch((reason: unknown) => {
        setError(
          reason instanceof Error
            ? reason.message
            : "Deliveries could not be loaded."
        )
      })
    }
    // The ID, not the object: a refetched account gives new objects for the same endpoint.
  }, [loadDeliveries, selectedId])

  const remove = async () => {
    if (!deleteTarget) {
      return
    }
    try {
      await deleteEndpoint(deleteTarget.id)
      setSelectedId("")
      setDeleteTarget(null)
    } catch (reason) {
      setError(
        reason instanceof Error ? reason.message : "Endpoint not deleted."
      )
    }
  }

  return (
    <>
      <FormError message={error} />
      <div className="mt-5 grid items-start gap-5 xl:grid-cols-[340px_minmax(0,1fr)]">
        <section className="bg-card ring-1 ring-border">
          <SectionHeader
            title="Endpoints"
            description={`${endpoints.length} configured`}
          />
          {endpoints.length === 0 ? (
            <EmptyState
              icon={Webhook}
              title="No endpoints"
              description="Add an HTTPS URL to receive signed transfer events."
            />
          ) : (
            <div className="divide-y divide-border">
              {endpoints.map((endpoint) => (
                <div
                  key={endpoint.id}
                  className={cn(
                    "group relative",
                    selected?.id === endpoint.id && "bg-muted/60"
                  )}
                >
                  <button
                    className="block w-full px-5 py-4 text-left"
                    onClick={() => setSelectedId(endpoint.id)}
                  >
                    <span className="block truncate text-xs font-medium">
                      {endpoint.url}
                    </span>
                    <span className="mt-2 block font-mono text-[9px] text-muted-foreground">
                      {endpoint.event_types.length} event
                      {endpoint.event_types.length === 1 ? "" : "s"} ·{" "}
                      {formatTime(endpoint.created_at)}
                    </span>
                  </button>
                  <Button
                    variant="ghost"
                    size="icon-xs"
                    className="absolute top-3 right-3 text-muted-foreground opacity-0 group-hover:opacity-100 focus-visible:opacity-100"
                    onClick={() => setDeleteTarget(endpoint)}
                    aria-label={`Delete ${endpoint.url}`}
                  >
                    <Trash2 />
                  </Button>
                </div>
              ))}
            </div>
          )}
        </section>
        <section className="min-w-0 bg-card ring-1 ring-border">
          <SectionHeader
            title="Delivery log"
            description={
              selected
                ? selected.url
                : "Select an endpoint to inspect its deliveries."
            }
          />
          {!selected || visibleDeliveries.length === 0 ? (
            <EmptyState
              icon={Webhook}
              title="No deliveries to show"
              description="Completed and failed transfer events will appear here."
            />
          ) : (
            <Table>
              <TableHeader>
                <TableRow>
                  <TableHead>Event</TableHead>
                  <TableHead>State</TableHead>
                  <TableHead>Response</TableHead>
                  <TableHead>Attempts</TableHead>
                  <TableHead>Created</TableHead>
                  <TableHead>
                    <span className="sr-only">Actions</span>
                  </TableHead>
                </TableRow>
              </TableHeader>
              <TableBody>
                {visibleDeliveries.map((delivery) => (
                  <TableRow key={delivery.id}>
                    <TableCell>
                      <span className="block font-mono text-[11px]">
                        {delivery.event_type}
                      </span>
                      <CopyValue value={delivery.event_id} />
                    </TableCell>
                    <TableCell>
                      <StatusBadge state={delivery.state} />
                    </TableCell>
                    <TableCell>
                      <span
                        className={
                          delivery.last_status >= 400
                            ? "text-destructive"
                            : "text-emerald-700 dark:text-emerald-400"
                        }
                      >
                        {delivery.last_status || "—"}
                      </span>
                      <span className="ml-2 text-[11px] text-muted-foreground">
                        {delivery.last_response_ms}ms
                      </span>
                    </TableCell>
                    <TableCell>{delivery.attempts}</TableCell>
                    <TableCell className="text-xs text-muted-foreground">
                      {formatTime(delivery.created_at)}
                    </TableCell>
                    <TableCell>
                      <Button
                        variant="ghost"
                        size="icon-sm"
                        onClick={() =>
                          void replayDelivery(delivery.id).catch(
                            (reason: unknown) =>
                              setError(
                                reason instanceof Error
                                  ? reason.message
                                  : "Replay failed."
                              )
                          )
                        }
                        aria-label={`Replay delivery ${delivery.id}`}
                      >
                        <RotateCcw />
                      </Button>
                    </TableCell>
                  </TableRow>
                ))}
              </TableBody>
            </Table>
          )}
        </section>
      </div>
      <Dialog
        open={Boolean(deleteTarget)}
        onOpenChange={(open) => !open && setDeleteTarget(null)}
      >
        <DialogContent>
          <DialogHeader>
            <DialogTitle>Delete endpoint?</DialogTitle>
            <DialogDescription>
              {deleteTarget?.url} will stop receiving events. Its existing
              delivery log remains in the service.
            </DialogDescription>
          </DialogHeader>
          <DialogFooter>
            <Button variant="outline" onClick={() => setDeleteTarget(null)}>
              Keep endpoint
            </Button>
            <Button variant="destructive" onClick={() => void remove()}>
              <Trash2 /> Delete endpoint
            </Button>
          </DialogFooter>
        </DialogContent>
      </Dialog>
    </>
  )
}
