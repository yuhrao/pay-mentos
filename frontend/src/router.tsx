import { lazy, Suspense, type ReactNode } from "react"
import {
  createRootRoute,
  createRoute,
  createRouter,
  Outlet,
  redirect,
} from "@tanstack/react-router"

import { AppShell } from "@/components/organisms/app-shell"
import { useGateway } from "@/hooks/use-gateway"
import { FeaturesPage } from "@/pages/FeaturesPage"
import { FxPage } from "@/pages/FxPage"
import { LoginPage } from "@/pages/LoginPage"
import { OverviewPage } from "@/pages/OverviewPage"
import { TransfersPage } from "@/pages/TransfersPage"
import { UsersPage } from "@/pages/UsersPage"
import { WalletsPage } from "@/pages/WalletsPage"
import { WebhooksPage } from "@/pages/WebhooksPage"

const Preview = lazy(() =>
  import("@/pages/Preview").then((module) => ({
    default: module.Preview,
  }))
)

function ProtectedPage({ children }: { children: ReactNode }) {
  const { session } = useGateway()
  if (!session) {
    return <LoginPage />
  }
  return <AppShell>{children}</AppShell>
}

function UsersPageGuard() {
  const { session } = useGateway()
  return (
    <ProtectedPage>
      {session?.user.roles.includes("admin") ? <UsersPage /> : <FeaturesPage />}
    </ProtectedPage>
  )
}

const rootRoute = createRootRoute({ component: Outlet })
const indexRoute = createRoute({
  getParentRoute: () => rootRoute,
  path: "/",
  component: () => (
    <ProtectedPage>
      <OverviewPage />
    </ProtectedPage>
  ),
})
const walletsRoute = createRoute({
  getParentRoute: () => rootRoute,
  path: "/wallets",
  component: () => (
    <ProtectedPage>
      <WalletsPage />
    </ProtectedPage>
  ),
})
const transfersRoute = createRoute({
  getParentRoute: () => rootRoute,
  path: "/transfers",
  component: () => (
    <ProtectedPage>
      <TransfersPage />
    </ProtectedPage>
  ),
})
const fxRoute = createRoute({
  getParentRoute: () => rootRoute,
  path: "/fx",
  component: () => (
    <ProtectedPage>
      <FxPage />
    </ProtectedPage>
  ),
})
const webhooksRoute = createRoute({
  getParentRoute: () => rootRoute,
  path: "/webhooks",
  component: () => (
    <ProtectedPage>
      <WebhooksPage />
    </ProtectedPage>
  ),
})
const usersRoute = createRoute({
  getParentRoute: () => rootRoute,
  path: "/users",
  component: UsersPageGuard,
})
const featuresRoute = createRoute({
  getParentRoute: () => rootRoute,
  path: "/features",
  component: () => (
    <ProtectedPage>
      <FeaturesPage />
    </ProtectedPage>
  ),
})
const previewRoute = createRoute({
  getParentRoute: () => rootRoute,
  path: "/preview",
  component: () => (
    <Suspense fallback={<div className="min-h-svh bg-background" />}>
      <Preview />
    </Suspense>
  ),
})
const notFoundRoute = createRoute({
  getParentRoute: () => rootRoute,
  path: "$",
  beforeLoad: () => {
    throw redirect({ to: "/" })
  },
})

const routeTree = rootRoute.addChildren([
  indexRoute,
  walletsRoute,
  transfersRoute,
  fxRoute,
  webhooksRoute,
  usersRoute,
  featuresRoute,
  previewRoute,
  notFoundRoute,
])

export const router = createRouter({ routeTree })

declare module "@tanstack/react-router" {
  interface Register {
    router: typeof router
  }
}
