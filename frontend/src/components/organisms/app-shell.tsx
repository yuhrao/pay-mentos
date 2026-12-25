import { useState, type ReactNode } from "react"
import { useNavigate, useRouterState } from "@tanstack/react-router"
import {
  ArrowLeftRight,
  BookOpen,
  ChevronDown,
  CircleAlert,
  Code2,
  Coins,
  LayoutDashboard,
  LogOut,
  Menu,
  Moon,
  Search,
  Sun,
  UserRoundCog,
  Users,
  WalletCards,
  Webhook,
  X,
} from "lucide-react"

import { Brand } from "@/components/atoms/brand"
import { Button } from "@/components/atoms/ui/button"
import {
  Alert,
  AlertDescription,
  AlertTitle,
} from "@/components/atoms/ui/alert"
import {
  DropdownMenu,
  DropdownMenuContent,
  DropdownMenuGroup,
  DropdownMenuItem,
  DropdownMenuLabel,
  DropdownMenuSeparator,
  DropdownMenuTrigger,
} from "@/components/atoms/ui/dropdown-menu"
import {
  Sheet,
  SheetContent,
  SheetDescription,
  SheetTitle,
} from "@/components/atoms/ui/sheet"
import { useTheme } from "@/components/theme-provider"
import { useGateway } from "@/hooks/use-gateway"
import { demoMode } from "@/lib/api"
import { displayName, initials } from "@/lib/gateway-types"
import { pathFor, pageMeta, type PageId } from "@/lib/navigation"
import { cn } from "cn"

const navGroups: {
  label: string
  items: {
    id: PageId
    label: string
    icon: typeof LayoutDashboard
    admin?: boolean
  }[]
}[] = [
  {
    label: "Workspace",
    items: [
      { id: "overview", label: "Overview", icon: LayoutDashboard },
      { id: "wallets", label: "Wallets", icon: WalletCards },
      { id: "transfers", label: "Transfers", icon: ArrowLeftRight },
      { id: "fx", label: "Currency exchange", icon: Coins },
    ],
  },
  {
    label: "Integrations",
    items: [{ id: "webhooks", label: "Webhooks", icon: Webhook }],
  },
  {
    label: "System",
    items: [
      { id: "users", label: "Users", icon: Users, admin: true },
      { id: "features", label: "Feature directory", icon: BookOpen },
    ],
  },
]

function SidebarContent({
  page,
  onNavigate,
}: {
  page: PageId
  onNavigate?: () => void
}) {
  const { session } = useGateway()
  const routerNavigate = useNavigate()
  const isAdmin = session?.user.roles.includes("admin")

  return (
    <div className="flex h-full flex-col bg-sidebar">
      <div className="flex h-[76px] items-center border-b border-sidebar-border px-5">
        <Brand />
      </div>
      <nav
        className="flex-1 space-y-7 overflow-y-auto px-3 py-6"
        aria-label="Main navigation"
      >
        {navGroups.map((group) => {
          const items = group.items.filter((item) => !item.admin || isAdmin)
          if (items.length === 0) {
            return null
          }
          return (
            <div key={group.label}>
              <p className="mb-2 px-3 font-mono text-[9px] tracking-[0.16em] text-muted-foreground uppercase">
                {group.label}
              </p>
              <div className="space-y-1">
                {items.map((item) => (
                  <Button
                    key={item.id}
                    variant="ghost"
                    className={cn(
                      "h-10 w-full justify-start gap-3 px-3 text-[13px] font-medium tracking-normal normal-case",
                      page === item.id
                        ? "bg-sidebar-accent text-foreground shadow-[inset_2px_0_0_var(--primary)]"
                        : "text-muted-foreground"
                    )}
                    onClick={() => {
                      void routerNavigate({ to: pathFor(item.id) })
                      onNavigate?.()
                    }}
                  >
                    <item.icon
                      className="size-4"
                      strokeWidth={page === item.id ? 2 : 1.7}
                    />
                    {item.label}
                  </Button>
                ))}
              </div>
            </div>
          )
        })}
      </nav>
      <div className="border-t border-sidebar-border p-5">
        <div className="flex items-center justify-between text-[11px]">
          <span className="flex items-center gap-2 text-muted-foreground">
            <span className="size-1.5 rounded-full bg-emerald-500" />
            Gateway ready
          </span>
          <span className="font-mono text-muted-foreground">v1</span>
        </div>
      </div>
    </div>
  )
}

export function AppShell({ children }: { children: ReactNode }) {
  const {
    session,
    originalAdmin,
    restoreAdmin,
    logout,
    notice,
    clearNotice,
    accountError,
  } = useGateway()
  const { theme, setTheme } = useTheme()
  const isDark =
    theme === "dark" ||
    (theme === "system" &&
      window.matchMedia("(prefers-color-scheme: dark)").matches)
  const [mobileOpen, setMobileOpen] = useState(false)
  const routerNavigate = useNavigate()
  const pathname = useRouterState({
    select: (state) => state.location.pathname,
  })
  const candidate = pathname.slice(1) as PageId
  const page = candidate in pageMeta ? candidate : "overview"
  if (!session) {
    return null
  }

  return (
    <div className="min-h-svh bg-background">
      <aside className="fixed inset-y-0 left-0 z-30 hidden w-60 border-r border-sidebar-border lg:block">
        <SidebarContent page={page} />
      </aside>
      <div className="lg:pl-60">
        {originalAdmin && (
          <div className="flex min-h-11 flex-col justify-center gap-2 bg-amber-100 px-4 py-2 text-amber-950 sm:flex-row sm:items-center sm:justify-between sm:px-6 dark:bg-amber-950 dark:text-amber-100">
            <p className="flex items-center gap-2 text-xs">
              <UserRoundCog className="size-4" />
              Acting as <strong>{session.user.email}</strong> on behalf of{" "}
              {originalAdmin.email}
            </p>
            <Button
              size="xs"
              variant="outline"
              className="border-amber-900/20 bg-transparent hover:bg-amber-200 dark:hover:bg-amber-900"
              onClick={() => void restoreAdmin()}
            >
              Return to admin
            </Button>
          </div>
        )}
        <header className="sticky top-0 z-20 flex h-[76px] items-center gap-3 border-b border-border bg-background/95 px-4 backdrop-blur-md sm:px-6 lg:px-8">
          <Button
            variant="ghost"
            size="icon"
            className="lg:hidden"
            onClick={() => setMobileOpen(true)}
            aria-label="Open navigation"
          >
            <Menu />
          </Button>
          <div className="min-w-0 flex-1">
            <p className="font-mono text-[9px] tracking-[0.15em] text-muted-foreground uppercase">
              Pay-mentos / {page}
            </p>
            <p className="mt-1 truncate text-sm font-semibold">
              {pageMeta[page].title}
            </p>
          </div>
          <Button
            variant="outline"
            className="hidden min-w-48 justify-start gap-2 tracking-normal text-muted-foreground normal-case md:flex"
            onClick={() => void routerNavigate({ to: "/features" })}
          >
            <Search />
            Find a capability
            <kbd className="ml-auto font-mono text-[9px]">/</kbd>
          </Button>
          <span className="hidden items-center gap-2 font-mono text-[9px] tracking-wider text-muted-foreground uppercase sm:flex">
            <Code2 className="size-3.5" />
            {demoMode ? "Demo workspace" : "Live gateway"}
          </span>
          <Button
            variant="ghost"
            size="icon"
            onClick={() => setTheme(isDark ? "light" : "dark")}
            aria-label="Toggle color theme"
          >
            {isDark ? <Sun /> : <Moon />}
          </Button>
          <DropdownMenu>
            <DropdownMenuTrigger
              render={
                <Button
                  variant="ghost"
                  className="h-11 gap-2 px-2 tracking-normal normal-case"
                />
              }
            >
              <span className="grid size-8 place-items-center bg-primary/10 text-[10px] font-bold text-primary">
                {initials(session.user.email)}
              </span>
              <span className="hidden max-w-32 text-left xl:block">
                <span className="block truncate text-xs font-semibold">
                  {displayName(session.user.email)}
                </span>
                <span className="block text-[10px] text-muted-foreground">
                  {session.user.roles[0] ?? "Customer"}
                </span>
              </span>
              <ChevronDown className="size-3 text-muted-foreground" />
            </DropdownMenuTrigger>
            <DropdownMenuContent align="end" className="w-60">
              <DropdownMenuGroup>
                <DropdownMenuLabel>
                  <span className="block tracking-normal normal-case">
                    {session.user.email}
                  </span>
                  <span className="mt-1 block font-mono text-[9px] font-normal break-all text-muted-foreground">
                    {session.user.id}
                  </span>
                </DropdownMenuLabel>
              </DropdownMenuGroup>
              <DropdownMenuGroup>
                <DropdownMenuSeparator />
                {originalAdmin && (
                  <DropdownMenuItem onClick={() => void restoreAdmin()}>
                    <UserRoundCog /> Return to admin
                  </DropdownMenuItem>
                )}
                <DropdownMenuItem
                  variant="destructive"
                  onClick={() => void logout()}
                >
                  <LogOut /> Sign out
                </DropdownMenuItem>
              </DropdownMenuGroup>
            </DropdownMenuContent>
          </DropdownMenu>
        </header>
        <main className="mx-auto w-full max-w-[1500px] p-4 sm:p-6 lg:p-8">
          {accountError && (
            <Alert variant="destructive" className="mb-6">
              <CircleAlert />
              <AlertTitle>Account data could not be refreshed</AlertTitle>
              <AlertDescription>{accountError}</AlertDescription>
            </Alert>
          )}
          {children}
        </main>
      </div>
      <Sheet open={mobileOpen} onOpenChange={setMobileOpen}>
        <SheetContent side="left" className="w-72 p-0">
          <SheetTitle className="sr-only">Navigation</SheetTitle>
          <SheetDescription className="sr-only">
            Pay-mentos workspace navigation
          </SheetDescription>
          <SidebarContent page={page} onNavigate={() => setMobileOpen(false)} />
        </SheetContent>
      </Sheet>
      {notice && (
        <Alert
          variant={notice.kind === "error" ? "destructive" : "default"}
          className="fixed right-4 bottom-4 z-50 w-[calc(100%-2rem)] max-w-md bg-popover shadow-lg sm:right-6 sm:bottom-6"
        >
          {notice.kind === "error" ? <CircleAlert /> : <ArrowLeftRight />}
          <AlertTitle>
            {notice.kind === "error"
              ? "Something went wrong"
              : "Gateway updated"}
          </AlertTitle>
          <AlertDescription>{notice.text}</AlertDescription>
          <Button
            variant="ghost"
            size="icon-xs"
            className="absolute top-2 right-2"
            onClick={clearNotice}
            aria-label="Dismiss notification"
          >
            <X />
          </Button>
        </Alert>
      )}
    </div>
  )
}
