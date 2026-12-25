export type PageId =
  | "overview"
  | "wallets"
  | "transfers"
  | "fx"
  | "webhooks"
  | "users"
  | "features"

export type AppPath =
  | "/"
  | "/wallets"
  | "/transfers"
  | "/fx"
  | "/webhooks"
  | "/users"
  | "/features"

export const pageMeta: Record<PageId, { title: string; description: string }> =
  {
    overview: {
      title: "Workspace overview",
      description:
        "Balances, money in motion, and the tools behind your account.",
    },
    wallets: {
      title: "Wallets",
      description:
        "Open currency wallets, add funds, and inspect exact balances.",
    },
    transfers: {
      title: "Transfers",
      description: "Send money and follow every transfer through its saga.",
    },
    fx: {
      title: "Currency exchange",
      description:
        "Lock a quote, inspect the fee, and convert between your wallets.",
    },
    webhooks: {
      title: "Webhooks",
      description: "Deliver signed transfer events to your own systems.",
    },
    users: {
      title: "User administration",
      description:
        "Create accounts and work as another user without losing your admin session.",
    },
    features: {
      title: "System directory",
      description: "Every capability available through the public API gateway.",
    },
  }

export function pathFor(page: PageId): AppPath {
  if (page === "overview") {
    return "/"
  }
  return `/${page}`
}
