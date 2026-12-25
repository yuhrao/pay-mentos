import { useState, type FormEvent } from "react"
import { LoaderCircle, UserRoundCheck, UserRoundPlus } from "lucide-react"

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
import { FormError } from "@/components/molecules/form-error"
import { FormField } from "@/components/molecules/form-field"
import { useGateway } from "@/hooks/use-gateway"
import type { User } from "@/lib/gateway-types"

export function CreateUserDialog({
  open,
  onOpenChange,
}: {
  open: boolean
  onOpenChange: (open: boolean) => void
}) {
  const { createUser } = useGateway()
  const [email, setEmail] = useState("")
  const [password, setPassword] = useState("")
  const [busy, setBusy] = useState(false)
  const [error, setError] = useState("")

  const submit = async (event: FormEvent) => {
    event.preventDefault()
    setBusy(true)
    setError("")
    try {
      await createUser(email.trim(), password)
      setEmail("")
      setPassword("")
      onOpenChange(false)
    } catch (reason) {
      setError(reason instanceof Error ? reason.message : "User not created.")
    } finally {
      setBusy(false)
    }
  }

  return (
    <Dialog open={open} onOpenChange={onOpenChange}>
      <DialogContent>
        <DialogHeader>
          <DialogTitle>Create a user</DialogTitle>
          <DialogDescription>
            The account starts without privileged roles. Passwords must be
            12–128 characters.
          </DialogDescription>
        </DialogHeader>
        <form onSubmit={submit} className="grid gap-5">
          <FormField label="Email address" htmlFor="new-user-email">
            <Input
              id="new-user-email"
              type="email"
              autoComplete="off"
              value={email}
              onChange={(event) => setEmail(event.target.value)}
              placeholder="name@company.com"
              required
              autoFocus
            />
          </FormField>
          <FormField label="Temporary password" htmlFor="new-user-password">
            <Input
              id="new-user-password"
              type="password"
              autoComplete="new-password"
              minLength={12}
              maxLength={128}
              value={password}
              onChange={(event) => setPassword(event.target.value)}
              placeholder="At least 12 characters"
              required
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
            <Button type="submit" disabled={busy || password.length < 12}>
              {busy ? (
                <LoaderCircle className="animate-spin" />
              ) : (
                <UserRoundPlus />
              )}
              Create user
            </Button>
          </DialogFooter>
        </form>
      </DialogContent>
    </Dialog>
  )
}

export function ImpersonateDialog({
  user,
  onClose,
}: {
  user: User | null
  onClose: () => void
}) {
  const { impersonate } = useGateway()
  const [busy, setBusy] = useState(false)
  const [error, setError] = useState("")

  const confirm = async () => {
    if (!user) {
      return
    }
    setBusy(true)
    setError("")
    try {
      await impersonate(user)
      onClose()
    } catch (reason) {
      setError(
        reason instanceof Error ? reason.message : "Impersonation failed."
      )
    } finally {
      setBusy(false)
    }
  }

  return (
    <Dialog open={Boolean(user)} onOpenChange={(open) => !open && onClose()}>
      <DialogContent>
        <DialogHeader>
          <DialogTitle>Act as this user?</DialogTitle>
          <DialogDescription>
            You will receive {user?.email}’s access and see their wallets,
            transfers, and webhooks. Your admin session stays available for
            restoration.
          </DialogDescription>
        </DialogHeader>
        <div className="border-y border-dashed border-border py-4 text-xs leading-5 text-muted-foreground">
          The auth service logs the admin and target user IDs. End impersonation
          from the persistent banner when your support work is complete.
        </div>
        <FormError message={error} />
        <DialogFooter>
          <Button type="button" variant="outline" onClick={onClose}>
            Stay as admin
          </Button>
          <Button type="button" onClick={confirm} disabled={busy}>
            {busy ? (
              <LoaderCircle className="animate-spin" />
            ) : (
              <UserRoundCheck />
            )}
            Act as user
          </Button>
        </DialogFooter>
      </DialogContent>
    </Dialog>
  )
}
