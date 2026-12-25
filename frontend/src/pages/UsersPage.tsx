import { useState } from "react"
import {
  Search,
  ShieldCheck,
  UserRoundCheck,
  UserRoundPlus,
  Users,
} from "lucide-react"

import { Badge } from "@/components/atoms/ui/badge"
import { Button } from "@/components/atoms/ui/button"
import { Input } from "@/components/atoms/ui/input"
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
import { PageHeader } from "@/components/molecules/page-header"
import { SectionHeader } from "@/components/molecules/section-header"
import {
  CreateUserDialog,
  ImpersonateDialog,
} from "@/components/organisms/user-actions"
import { useGateway } from "@/hooks/use-gateway"
import {
  displayName,
  formatDate,
  initials,
  type User,
} from "@/lib/gateway-types"
import { pageMeta } from "@/lib/navigation"

export function UsersPage() {
  const { users, session } = useGateway()
  const [query, setQuery] = useState("")
  const [createOpen, setCreateOpen] = useState(false)
  const [target, setTarget] = useState<User | null>(null)
  const filtered = users.filter((user) =>
    `${user.email} ${user.id} ${user.roles.join(" ")}`
      .toLowerCase()
      .includes(query.toLowerCase())
  )

  return (
    <div className="space-y-8">
      <PageHeader
        eyebrow="Admin / Access"
        title={pageMeta.users.title}
        description={pageMeta.users.description}
        actions={
          <Button onClick={() => setCreateOpen(true)}>
            <UserRoundPlus /> Create user
          </Button>
        }
      />
      <section className="grid grid-cols-3 bg-card ring-1 ring-border">
        {[
          [users.length, "Total users"],
          [
            users.filter((user) => user.roles.includes("admin")).length,
            "Administrators",
          ],
          [
            users.filter((user) => user.roles.includes("reviewer")).length,
            "Risk reviewers",
          ],
        ].map(([value, label], index) => (
          <div
            key={label}
            className={index ? "border-l border-border p-5" : "p-5"}
          >
            <span className="block text-2xl font-medium tracking-[-0.04em] tabular-nums">
              {value}
            </span>
            <span className="mt-1 block text-[11px] text-muted-foreground">
              {label}
            </span>
          </div>
        ))}
      </section>
      <section className="bg-card ring-1 ring-border">
        <SectionHeader
          title="User directory"
          description="Roles come from the auth service and are included in each access token."
          action={
            <div className="relative w-full max-w-64">
              <Search className="absolute top-1/2 left-0 size-3.5 -translate-y-1/2 text-muted-foreground" />
              <Input
                value={query}
                onChange={(event) => setQuery(event.target.value)}
                placeholder="Search users"
                className="h-8 pl-6 text-xs"
                aria-label="Search users"
              />
            </div>
          }
        />
        {filtered.length === 0 ? (
          <EmptyState
            icon={Users}
            title="No matching users"
            description="Try another email, role, or user ID."
          />
        ) : (
          <Table>
            <TableHeader>
              <TableRow>
                <TableHead>User</TableHead>
                <TableHead>User ID</TableHead>
                <TableHead>Roles</TableHead>
                <TableHead>Created</TableHead>
                <TableHead>
                  <span className="sr-only">Actions</span>
                </TableHead>
              </TableRow>
            </TableHeader>
            <TableBody>
              {filtered.map((user) => (
                <TableRow key={user.id}>
                  <TableCell>
                    <div className="flex items-center gap-3">
                      <span className="grid size-8 place-items-center bg-muted text-[10px] font-semibold text-muted-foreground">
                        {initials(user.email)}
                      </span>
                      <div>
                        <span className="block text-xs font-medium">
                          {displayName(user.email)}
                        </span>
                        <span className="mt-0.5 block text-[11px] text-muted-foreground">
                          {user.email}
                        </span>
                      </div>
                    </div>
                  </TableCell>
                  <TableCell>
                    <CopyValue value={user.id} />
                  </TableCell>
                  <TableCell>
                    <div className="flex gap-3">
                      {user.roles.length === 0 ? (
                        <Badge variant="secondary">Customer</Badge>
                      ) : (
                        user.roles.map((role) => (
                          <Badge key={role} className="gap-1.5">
                            <ShieldCheck />
                            {role}
                          </Badge>
                        ))
                      )}
                    </div>
                  </TableCell>
                  <TableCell className="text-xs text-muted-foreground">
                    {formatDate(user.created_at)}
                  </TableCell>
                  <TableCell className="text-right">
                    {user.id === session?.user.id ? (
                      <Badge variant="secondary">Current session</Badge>
                    ) : (
                      <Button
                        variant="outline"
                        size="sm"
                        onClick={() => setTarget(user)}
                      >
                        <UserRoundCheck /> Impersonate
                      </Button>
                    )}
                  </TableCell>
                </TableRow>
              ))}
            </TableBody>
          </Table>
        )}
      </section>
      <CreateUserDialog open={createOpen} onOpenChange={setCreateOpen} />
      <ImpersonateDialog user={target} onClose={() => setTarget(null)} />
    </div>
  )
}
