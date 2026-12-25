import { useState, type FormEvent } from "react"
import { Check, LoaderCircle, Webhook } from "lucide-react"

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
import { CopyValue } from "@/components/molecules/copy-value"
import { FormError } from "@/components/molecules/form-error"
import { FormField } from "@/components/molecules/form-field"
import { useGateway } from "@/hooks/use-gateway"
import type { WebhookEndpoint } from "@/lib/gateway-types"

const eventTypes = ["transfer.completed.v1", "transfer.failed.v1"]

export function CreateEndpointDialog({
  open,
  onOpenChange,
}: {
  open: boolean
  onOpenChange: (open: boolean) => void
}) {
  const { createEndpoint } = useGateway()
  const [url, setUrl] = useState("")
  const [events, setEvents] = useState<string[]>(eventTypes)
  const [busy, setBusy] = useState(false)
  const [error, setError] = useState("")
  const [created, setCreated] = useState<WebhookEndpoint | null>(null)

  const toggle = (eventType: string) => {
    setEvents((current) =>
      current.includes(eventType)
        ? current.filter((candidate) => candidate !== eventType)
        : [...current, eventType]
    )
  }

  const submit = async (event: FormEvent) => {
    event.preventDefault()
    setBusy(true)
    setError("")
    try {
      const endpoint = await createEndpoint(url.trim(), events)
      setCreated(endpoint)
      setUrl("")
      onOpenChange(false)
    } catch (reason) {
      setError(
        reason instanceof Error ? reason.message : "Endpoint not created."
      )
    } finally {
      setBusy(false)
    }
  }

  return (
    <>
      <Dialog open={open} onOpenChange={onOpenChange}>
        <DialogContent>
          <DialogHeader>
            <DialogTitle>Add an endpoint</DialogTitle>
            <DialogDescription>
              Pay-mentos signs every delivery. Choose which transfer events this
              URL receives.
            </DialogDescription>
          </DialogHeader>
          <form onSubmit={submit} className="grid gap-6">
            <FormField label="HTTPS endpoint" htmlFor="webhook-url">
              <Input
                id="webhook-url"
                type="url"
                value={url}
                onChange={(event) => setUrl(event.target.value)}
                placeholder="https://example.com/payments/events"
                required
                autoFocus
              />
            </FormField>
            <FormField label="Event subscriptions">
              <div className="grid gap-2">
                {eventTypes.map((eventType) => {
                  const selected = events.includes(eventType)
                  return (
                    <Button
                      key={eventType}
                      type="button"
                      variant={selected ? "secondary" : "outline"}
                      className="justify-start font-mono text-[11px] tracking-normal normal-case"
                      aria-pressed={selected}
                      onClick={() => toggle(eventType)}
                    >
                      {selected && <Check />}
                      {eventType}
                    </Button>
                  )
                })}
              </div>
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
              <Button type="submit" disabled={busy || events.length === 0}>
                {busy ? <LoaderCircle className="animate-spin" /> : <Webhook />}
                Add endpoint
              </Button>
            </DialogFooter>
          </form>
        </DialogContent>
      </Dialog>
      <Dialog
        open={Boolean(created)}
        onOpenChange={(nextOpen) => !nextOpen && setCreated(null)}
      >
        <DialogContent>
          <DialogHeader>
            <DialogTitle>Save the signing secret</DialogTitle>
            <DialogDescription>
              This is the only time the gateway returns it. Store it in your
              webhook consumer’s secret manager.
            </DialogDescription>
          </DialogHeader>
          {created?.secret && (
            <div className="bg-muted p-4">
              <CopyValue
                value={created.secret}
                full
                className="w-full justify-between"
              />
            </div>
          )}
          <DialogFooter>
            <Button type="button" onClick={() => setCreated(null)}>
              I saved the secret
            </Button>
          </DialogFooter>
        </DialogContent>
      </Dialog>
    </>
  )
}
