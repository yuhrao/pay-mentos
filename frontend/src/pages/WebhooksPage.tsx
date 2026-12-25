import { useState } from "react"
import { Plus } from "lucide-react"

import { Button } from "@/components/atoms/ui/button"
import { PageHeader } from "@/components/molecules/page-header"
import { CreateEndpointDialog } from "@/components/organisms/webhook-actions"
import { WebhookConsole } from "@/components/organisms/webhook-console"
import { pageMeta } from "@/lib/navigation"

export function WebhooksPage() {
  const [open, setOpen] = useState(false)
  return (
    <div>
      <PageHeader
        eyebrow="Integrations / Events"
        title={pageMeta.webhooks.title}
        description={pageMeta.webhooks.description}
        actions={
          <Button onClick={() => setOpen(true)}>
            <Plus /> Add endpoint
          </Button>
        }
      />
      <WebhookConsole />
      <CreateEndpointDialog open={open} onOpenChange={setOpen} />
    </div>
  )
}
