import {
  createContext,
  useCallback,
  useContext,
  useEffect,
  useMemo,
  useRef,
  useState,
  type ReactNode,
} from "react"

import { useMutation, useQuery, useQueryClient } from "@tanstack/react-query"

import { api, demoMode, GatewayError } from "@/lib/api"
import {
  demoDeliveries,
  demoEndpoints,
  demoTransfers,
  demoUsers,
  demoWallets,
} from "@/lib/demo"
import type {
  Currency,
  FxQuote,
  Session,
  Tokens,
  Transfer,
  User,
  Wallet,
  WebhookDelivery,
  WebhookEndpoint,
} from "@/lib/gateway-types"

const SESSION_KEY = "paymentos.session"
const ADMIN_SESSION_KEY = "paymentos.admin-session"
const demoTokens: Tokens = {
  access_token: "demo",
  token_type: "Bearer",
  expires_in: 900,
  refresh_token: "demo",
}

function storedSession(key = SESSION_KEY): Session | null {
  try {
    const value = localStorage.getItem(key)
    return value ? (JSON.parse(value) as Session) : null
  } catch {
    return null
  }
}

function saveSession(session: Session | null, key = SESSION_KEY) {
  if (session) {
    localStorage.setItem(key, JSON.stringify(session))
  } else {
    localStorage.removeItem(key)
  }
}

function rememberedIds(kind: "wallets" | "transfers", userId: string) {
  try {
    return JSON.parse(
      localStorage.getItem(`paymentos.${kind}.${userId}`) ?? "[]"
    ) as string[]
  } catch {
    return []
  }
}

function rememberId(kind: "wallets" | "transfers", userId: string, id: string) {
  const ids = rememberedIds(kind, userId)
  if (!ids.includes(id)) {
    localStorage.setItem(
      `paymentos.${kind}.${userId}`,
      JSON.stringify([id, ...ids])
    )
  }
}

type TransferInput = {
  from: string
  to: string
  amount: number
  currency: Currency
}

type QuoteInput = {
  from: Currency
  to: Currency
  sellAmount: number
}

type Notice = { kind: "success" | "error"; text: string } | null

type AccountData = {
  user: User
  users: User[]
  wallets: Wallet[]
  transfers: Transfer[]
  endpoints: WebhookEndpoint[]
  deliveries: WebhookDelivery[]
}

type GatewayContextValue = {
  session: Session | null
  originalAdmin: User | null
  loadingAccount: boolean
  accountError: string
  users: User[]
  wallets: Wallet[]
  transfers: Transfer[]
  endpoints: WebhookEndpoint[]
  deliveries: WebhookDelivery[]
  notice: Notice
  login: (email: string, password: string) => Promise<void>
  register: (email: string, password: string) => Promise<void>
  logout: () => Promise<void>
  refreshAccount: () => Promise<void>
  createWallet: (currency: Currency) => Promise<Wallet>
  getWallet: (id: string) => Promise<Wallet>
  deposit: (
    walletId: string,
    amount: number,
    currency: Currency,
    key: string
  ) => Promise<void>
  createTransfer: (input: TransferInput, key: string) => Promise<Transfer>
  refreshTransfer: (id: string) => Promise<void>
  quoteFx: (input: QuoteInput) => Promise<FxQuote>
  convertFx: (quote: FxQuote, key: string) => Promise<FxQuote>
  createUser: (email: string, password: string) => Promise<User>
  impersonate: (user: User) => Promise<void>
  restoreAdmin: () => Promise<void>
  createEndpoint: (url: string, events: string[]) => Promise<WebhookEndpoint>
  deleteEndpoint: (id: string) => Promise<void>
  loadDeliveries: (endpointId: string) => Promise<void>
  replayDelivery: (id: string) => Promise<void>
  clearNotice: () => void
}

const GatewayContext = createContext<GatewayContextValue | null>(null)

export function GatewayProvider({ children }: { children: ReactNode }) {
  const [session, setSession] = useState<Session | null>(() =>
    demoMode ? { user: demoUsers[0], tokens: demoTokens } : storedSession()
  )
  const [originalAdmin, setOriginalAdmin] = useState<User | null>(() =>
    demoMode ? null : (storedSession(ADMIN_SESSION_KEY)?.user ?? null)
  )
  const queryClient = useQueryClient()
  const [users, setUsers] = useState<User[]>(demoUsers)
  const [allWallets, setAllWallets] = useState<Wallet[]>(demoWallets)
  const [allTransfers, setAllTransfers] = useState<Transfer[]>(demoTransfers)
  const [allEndpoints, setAllEndpoints] =
    useState<WebhookEndpoint[]>(demoEndpoints)
  const [deliveries, setDeliveries] =
    useState<WebhookDelivery[]>(demoDeliveries)
  const [notice, setNotice] = useState<Notice>(null)
  const sessionRef = useRef(session)

  useEffect(() => {
    sessionRef.current = session
  }, [session])

  const notify = useCallback(
    (text: string, kind: "success" | "error" = "success") => {
      setNotice({ text, kind })
    },
    []
  )

  useEffect(() => {
    if (!notice) {
      return
    }
    const timer = window.setTimeout(() => setNotice(null), 5000)
    return () => window.clearTimeout(timer)
  }, [notice])

  const authorized = useCallback(
    async <T,>(
      path: string,
      options: {
        method?: "GET" | "POST" | "DELETE"
        body?: unknown
        idempotencyKey?: string
      } = {}
    ): Promise<T> => {
      const currentSession = sessionRef.current
      if (!currentSession) {
        throw new Error("Sign in to continue.")
      }
      try {
        return await api<T>(path, {
          ...options,
          token: currentSession.tokens.access_token,
        })
      } catch (error) {
        if (!(error instanceof GatewayError) || error.status !== 401) {
          throw error
        }
        const tokens = await api<Tokens>("/v1/auth/refresh", {
          method: "POST",
          body: { refresh_token: currentSession.tokens.refresh_token },
        })
        const refreshed = { ...currentSession, tokens }
        sessionRef.current = refreshed
        saveSession(refreshed)
        setSession(refreshed)
        return api<T>(path, { ...options, token: tokens.access_token })
      }
    },
    []
  )

  const fetchAccount = useCallback(async (): Promise<AccountData> => {
    const user = await authorized<User>("/v1/auth/me")
    const walletIds = rememberedIds("wallets", user.id)
    const wallets = await Promise.all(
      walletIds.map(async (id) => {
        const wallet = await authorized<Omit<Wallet, "balance">>(
          `/v1/wallets/${id}`
        )
        const result = await authorized<{ balance: { amount: number } }>(
          `/v1/wallets/${id}/balance`
        )
        return { ...wallet, balance: result.balance.amount }
      })
    )
    const transfers = await Promise.all(
      rememberedIds("transfers", user.id).map((id) =>
        authorized<Transfer>(`/v1/transfers/${id}`)
      )
    )
    const endpointResult = await authorized<{
      endpoints: WebhookEndpoint[]
    }>("/v1/webhooks/endpoints")
    const deliveryLists = await Promise.all(
      endpointResult.endpoints.map(async (endpoint) => {
        const result = await authorized<{ deliveries: WebhookDelivery[] }>(
          `/v1/webhooks/deliveries?endpoint=${encodeURIComponent(endpoint.id)}`
        )
        return result.deliveries
      })
    )
    let listedUsers = [user]
    if (user.roles.includes("admin")) {
      const result = await authorized<{ users: User[] }>("/v1/auth/users")
      listedUsers = result.users
    }
    return {
      user,
      users: listedUsers,
      wallets,
      transfers,
      endpoints: endpointResult.endpoints,
      deliveries: deliveryLists.flat(),
    }
  }, [authorized])

  const accountQuery = useQuery({
    queryKey: ["account", session?.user.id],
    queryFn: fetchAccount,
    enabled: !demoMode && Boolean(session),
  })
  const emptyAccount: AccountData = useMemo(
    () => ({
      user: session?.user ?? demoUsers[0],
      users: [],
      wallets: [],
      transfers: [],
      endpoints: [],
      deliveries: [],
    }),
    [session?.user]
  )
  const accountUsers = demoMode
    ? users
    : (accountQuery.data?.users ?? emptyAccount.users)
  const currentAllWallets = demoMode
    ? allWallets
    : (accountQuery.data?.wallets ?? emptyAccount.wallets)
  const currentAllTransfers = demoMode
    ? allTransfers
    : (accountQuery.data?.transfers ?? emptyAccount.transfers)
  const currentAllEndpoints = demoMode
    ? allEndpoints
    : (accountQuery.data?.endpoints ?? emptyAccount.endpoints)
  const currentDeliveries = demoMode
    ? deliveries
    : (accountQuery.data?.deliveries ?? emptyAccount.deliveries)

  const wallets = useMemo(
    () =>
      currentAllWallets.filter(
        (wallet) => wallet.owner_id === session?.user.id
      ),
    [currentAllWallets, session?.user.id]
  )
  const walletIds = useMemo(
    () => new Set(wallets.map((wallet) => wallet.id)),
    [wallets]
  )
  const transfers = useMemo(
    () =>
      currentAllTransfers.filter(
        (transfer) => walletIds.has(transfer.from) || walletIds.has(transfer.to)
      ),
    [currentAllTransfers, walletIds]
  )
  const endpoints = useMemo(
    () =>
      currentAllEndpoints.filter(
        // The gateway's list omits user_id: it already holds only this user's.
        (endpoint) => !endpoint.user_id || endpoint.user_id === session?.user.id
      ),
    [currentAllEndpoints, session?.user.id]
  )

  const login = useCallback(async (email: string, password: string) => {
    if (demoMode) {
      const user = demoUsers.find(
        (candidate) => candidate.email === email.trim().toLowerCase()
      )
      if (!user || !password) {
        throw new Error(
          "Use alex@paymentos.dev with any password in demo mode."
        )
      }
      setSession({ user, tokens: demoTokens })
      return
    }
    const tokens = await api<Tokens>("/v1/auth/login", {
      method: "POST",
      body: { email, password },
    })
    const user = await api<User>("/v1/auth/me", {
      token: tokens.access_token,
    })
    const next = { user, tokens }
    saveSession(next)
    setSession(next)
  }, [])

  const register = useCallback(
    async (email: string, password: string) => {
      if (demoMode) {
        if (users.some((user) => user.email === email.trim().toLowerCase())) {
          throw new Error("That email is already registered.")
        }
        const user: User = {
          id: crypto.randomUUID(),
          email: email.trim(),
          created_at: new Date().toISOString(),
          roles: [],
        }
        setUsers((current) => [user, ...current])
        setSession({ user, tokens: demoTokens })
        return
      }
      await api<User>("/v1/auth/register", {
        method: "POST",
        body: { email, password },
      })
      await login(email, password)
    },
    [login, users]
  )

  const logout = useCallback(async () => {
    if (!demoMode && session) {
      await api("/v1/auth/logout", {
        method: "POST",
        token: session.tokens.access_token,
        body: { refresh_token: session.tokens.refresh_token },
      }).catch(() => undefined)
      saveSession(null)
      saveSession(null, ADMIN_SESSION_KEY)
    }
    setSession(null)
    setOriginalAdmin(null)
  }, [session])

  const createWallet = useCallback(
    async (currency: Currency) => {
      if (!session) {
        throw new Error("Sign in to continue.")
      }
      if (wallets.some((wallet) => wallet.currency === currency)) {
        throw new Error(`You already have a ${currency} wallet.`)
      }
      if (demoMode) {
        const wallet: Wallet = {
          id: crypto.randomUUID(),
          owner_id: session.user.id,
          currency,
          balance: 0,
          created_at: new Date().toISOString(),
        }
        setAllWallets((current) => [wallet, ...current])
        notify(`${currency} wallet created.`)
        return wallet
      }
      const created = await authorized<Omit<Wallet, "balance">>("/v1/wallets", {
        method: "POST",
        body: { currency },
      })
      const wallet = { ...created, balance: 0 }
      rememberId("wallets", session.user.id, wallet.id)
      setAllWallets((current) => [wallet, ...current])
      notify(`${currency} wallet created.`)
      return wallet
    },
    [authorized, notify, session, wallets]
  )

  const getWallet = useCallback(
    async (id: string) => {
      if (demoMode) {
        const wallet = allWallets.find(
          (candidate) =>
            candidate.id === id && candidate.owner_id === session?.user.id
        )
        if (!wallet) {
          throw new Error("No wallet with that ID belongs to this user.")
        }
        return wallet
      }
      const wallet = await authorized<Omit<Wallet, "balance">>(
        `/v1/wallets/${id}`
      )
      const result = await authorized<{ balance: { amount: number } }>(
        `/v1/wallets/${id}/balance`
      )
      const complete = { ...wallet, balance: result.balance.amount }
      if (session) {
        rememberId("wallets", session.user.id, id)
      }
      setAllWallets((current) => [
        complete,
        ...current.filter((candidate) => candidate.id !== id),
      ])
      return complete
    },
    [allWallets, authorized, session]
  )

  const deposit = useCallback(
    async (
      walletId: string,
      amount: number,
      currency: Currency,
      key: string
    ) => {
      if (amount <= 0) {
        throw new Error("Enter an amount greater than zero.")
      }
      if (demoMode) {
        setAllWallets((current) =>
          current.map((wallet) =>
            wallet.id === walletId
              ? { ...wallet, balance: wallet.balance + amount }
              : wallet
          )
        )
      } else {
        await authorized(`/v1/wallets/${walletId}/deposits`, {
          method: "POST",
          body: { amount, currency },
          idempotencyKey: key,
        })
        await getWallet(walletId)
      }
      notify("Deposit complete.")
    },
    [authorized, getWallet, notify]
  )

  const createTransfer = useCallback(
    async (input: TransferInput, key: string) => {
      const source = wallets.find((wallet) => wallet.id === input.from)
      if (!source || source.balance < input.amount || input.amount <= 0) {
        throw new Error(
          "The source wallet does not have enough available funds."
        )
      }
      if (source.currency !== input.currency || input.from === input.to) {
        throw new Error("Choose a different destination in the same currency.")
      }
      if (
        demoMode &&
        !allWallets.some(
          (wallet) =>
            wallet.id === input.to && wallet.currency === input.currency
        )
      ) {
        throw new Error(
          "The demo destination wallet does not exist in that currency."
        )
      }
      if (demoMode) {
        const now = new Date().toISOString()
        const transfer: Transfer = {
          ...input,
          id: crypto.randomUUID(),
          state: "pending",
          created_at: now,
          updated_at: now,
        }
        setAllTransfers((current) => [transfer, ...current])
        setAllWallets((current) =>
          current.map((wallet) =>
            wallet.id === input.from
              ? { ...wallet, balance: wallet.balance - input.amount }
              : wallet
          )
        )
        notify("Transfer submitted. Track it on the status board.")
        return transfer
      }
      const transfer = await authorized<Transfer>("/v1/transfers", {
        method: "POST",
        body: input,
        idempotencyKey: key,
      })
      if (session) {
        rememberId("transfers", session.user.id, transfer.id)
      }
      setAllTransfers((current) => [transfer, ...current])
      notify("Transfer submitted. Track it on the status board.")
      return transfer
    },
    [allWallets, authorized, notify, session, wallets]
  )

  const refreshTransfer = useCallback(
    async (id: string) => {
      if (demoMode) {
        const transfer = allTransfers.find((candidate) => candidate.id === id)
        if (!transfer) {
          return
        }
        const state =
          transfer.state === "pending"
            ? "funds_held"
            : transfer.state === "funds_held"
              ? "completed"
              : transfer.state
        if (state === "completed" && transfer.state !== "completed") {
          setAllWallets((currentWallets) =>
            currentWallets.map((wallet) =>
              wallet.id === transfer.to
                ? { ...wallet, balance: wallet.balance + transfer.amount }
                : wallet
            )
          )
        }
        setAllTransfers((current) =>
          current.map((candidate) =>
            candidate.id === id
              ? { ...candidate, state, updated_at: new Date().toISOString() }
              : candidate
          )
        )
        return
      }
      const transfer = await authorized<Transfer>(`/v1/transfers/${id}`)
      setAllTransfers((current) =>
        current.map((candidate) => (candidate.id === id ? transfer : candidate))
      )
    },
    [allTransfers, authorized]
  )

  const quoteFx = useCallback(
    async (input: QuoteInput) => {
      if (input.from === input.to || input.sellAmount <= 0) {
        throw new Error(
          "Choose two currencies and an amount greater than zero."
        )
      }
      if (demoMode) {
        const rates: Record<string, number> = {
          "USD-EUR": 0.9215,
          "USD-GBP": 0.7892,
          "EUR-USD": 1.0852,
          "EUR-GBP": 0.8561,
          "GBP-USD": 1.2674,
          "GBP-EUR": 1.1681,
        }
        const rate = rates[`${input.from}-${input.to}`] ?? 1
        const fee = Math.ceil(input.sellAmount * 0.004)
        const quote: FxQuote = {
          id: crypto.randomUUID(),
          sell: { amount: input.sellAmount, currency: input.from },
          buy: {
            amount: Math.floor((input.sellAmount - fee) * rate),
            currency: input.to,
          },
          fee: { amount: fee, currency: input.from },
          rate: String(rate),
          expires_at: new Date(Date.now() + 5 * 60_000).toISOString(),
        }
        return quote
      }
      return authorized<FxQuote>("/v1/fx/quotes", {
        method: "POST",
        body: {
          from: input.from,
          to: input.to,
          sell_amount: input.sellAmount,
          buy_amount: 0,
        },
      })
    },
    [authorized]
  )

  const convertFx = useCallback(
    async (quote: FxQuote, key: string) => {
      if (demoMode) {
        const source = wallets.find(
          (wallet) => wallet.currency === quote.sell.currency
        )
        const destination = wallets.find(
          (wallet) => wallet.currency === quote.buy.currency
        )
        if (!source || !destination || source.balance < quote.sell.amount) {
          throw new Error(
            "Open both currency wallets and check the source balance."
          )
        }
        setAllWallets((current) =>
          current.map((wallet) => {
            if (wallet.id === source.id) {
              return { ...wallet, balance: wallet.balance - quote.sell.amount }
            }
            if (wallet.id === destination.id) {
              return { ...wallet, balance: wallet.balance + quote.buy.amount }
            }
            return wallet
          })
        )
      } else {
        await authorized<FxQuote>("/v1/fx/conversions", {
          method: "POST",
          body: { quote_id: quote.id },
          idempotencyKey: key,
        })
      }
      notify("Currency conversion complete.")
      return { ...quote, transaction_id: crypto.randomUUID() }
    },
    [authorized, notify, wallets]
  )

  const createUser = useCallback(
    async (email: string, password: string) => {
      if (demoMode) {
        if (users.some((user) => user.email === email.toLowerCase())) {
          throw new Error("That email is already registered.")
        }
        const user: User = {
          id: crypto.randomUUID(),
          email,
          created_at: new Date().toISOString(),
          roles: [],
        }
        setUsers((current) => [user, ...current])
        notify(`Account created for ${email}.`)
        return user
      }
      const user = await authorized<User>("/v1/auth/users", {
        method: "POST",
        body: { email, password },
      })
      setUsers((current) => [user, ...current])
      notify(`Account created for ${email}.`)
      return user
    },
    [authorized, notify, users]
  )

  const impersonate = useCallback(
    async (user: User) => {
      if (!session || user.id === session.user.id) {
        throw new Error("Choose another user to impersonate.")
      }
      if (demoMode) {
        setOriginalAdmin(session.user)
        setSession({ user, tokens: demoTokens })
        notify(`You are now acting as ${user.email}.`)
        return
      }
      const tokens = await authorized<Tokens>(
        `/v1/auth/users/${user.id}/impersonate`,
        { method: "POST" }
      )
      saveSession(session, ADMIN_SESSION_KEY)
      const next = { user, tokens }
      saveSession(next)
      setOriginalAdmin(session.user)
      setSession(next)
      notify(`You are now acting as ${user.email}.`)
    },
    [authorized, notify, session]
  )

  const restoreAdmin = useCallback(async () => {
    if (demoMode) {
      if (originalAdmin) {
        setSession({ user: originalAdmin, tokens: demoTokens })
      }
      setOriginalAdmin(null)
      notify("Admin session restored.")
      return
    }
    const admin = storedSession(ADMIN_SESSION_KEY)
    if (!admin) {
      throw new Error("The original admin session is no longer available.")
    }
    if (session) {
      await api("/v1/auth/logout", {
        method: "POST",
        token: session.tokens.access_token,
        body: { refresh_token: session.tokens.refresh_token },
      }).catch(() => undefined)
    }
    saveSession(admin)
    saveSession(null, ADMIN_SESSION_KEY)
    setOriginalAdmin(null)
    setSession(admin)
    notify("Admin session restored.")
  }, [notify, originalAdmin, session])

  const createEndpoint = useCallback(
    async (url: string, events: string[]) => {
      if (!session) {
        throw new Error("Sign in to continue.")
      }
      if (demoMode) {
        const endpoint: WebhookEndpoint = {
          id: crypto.randomUUID(),
          user_id: session.user.id,
          url,
          event_types: events,
          secret: `whsec_demo_${crypto.randomUUID().replaceAll("-", "")}`,
          created_at: new Date().toISOString(),
        }
        setAllEndpoints((current) => [endpoint, ...current])
        notify("Webhook endpoint created.")
        return endpoint
      }
      const endpoint = await authorized<WebhookEndpoint>(
        "/v1/webhooks/endpoints",
        { method: "POST", body: { url, event_types: events } }
      )
      setAllEndpoints((current) => [endpoint, ...current])
      notify("Webhook endpoint created.")
      return endpoint
    },
    [authorized, notify, session]
  )

  const deleteEndpoint = useCallback(
    async (id: string) => {
      if (!demoMode) {
        await authorized(`/v1/webhooks/endpoints/${id}`, { method: "DELETE" })
      }
      setAllEndpoints((current) =>
        current.filter((endpoint) => endpoint.id !== id)
      )
      notify("Webhook endpoint deleted.")
    },
    [authorized, notify]
  )

  const loadDeliveries = useCallback(
    async (endpointId: string) => {
      if (demoMode) {
        return
      }
      const result = await authorized<{ deliveries: WebhookDelivery[] }>(
        `/v1/webhooks/deliveries?endpoint=${encodeURIComponent(endpointId)}`
      )
      setDeliveries((current) => [
        ...current.filter((delivery) => delivery.endpoint_id !== endpointId),
        ...result.deliveries,
      ])
    },
    [authorized]
  )

  const replayDelivery = useCallback(
    async (id: string) => {
      if (!demoMode) {
        await authorized(`/v1/webhooks/deliveries/${id}/replay`, {
          method: "POST",
        })
      }
      setDeliveries((current) =>
        current.map((delivery) =>
          delivery.id === id ? { ...delivery, state: "pending" } : delivery
        )
      )
      notify("Delivery queued for replay.")
    },
    [authorized, notify]
  )

  const invalidateAccount = useCallback(async () => {
    if (!demoMode && session) {
      await queryClient.invalidateQueries({
        queryKey: ["account", session.user.id],
      })
    }
  }, [queryClient, session])

  const loginMutation = useMutation({
    mutationFn: (input: { email: string; password: string }) =>
      login(input.email, input.password),
  })
  const registerMutation = useMutation({
    mutationFn: (input: { email: string; password: string }) =>
      register(input.email, input.password),
  })
  const logoutMutation = useMutation({
    mutationFn: () => logout(),
  })
  const createWalletMutation = useMutation({
    mutationFn: (currency: Currency) => createWallet(currency),
    onSuccess: invalidateAccount,
  })
  const getWalletMutation = useMutation({
    mutationFn: (id: string) => getWallet(id),
    onSuccess: invalidateAccount,
  })
  const depositMutation = useMutation({
    mutationFn: (input: {
      walletId: string
      amount: number
      currency: Currency
      key: string
    }) => deposit(input.walletId, input.amount, input.currency, input.key),
    onSuccess: invalidateAccount,
  })
  const createTransferMutation = useMutation({
    mutationFn: (input: { transfer: TransferInput; key: string }) =>
      createTransfer(input.transfer, input.key),
    onSuccess: invalidateAccount,
  })
  const refreshTransferMutation = useMutation({
    mutationFn: (id: string) => refreshTransfer(id),
    onSuccess: invalidateAccount,
  })
  const quoteFxMutation = useMutation({
    mutationFn: (input: QuoteInput) => quoteFx(input),
  })
  const convertFxMutation = useMutation({
    mutationFn: (input: { quote: FxQuote; key: string }) =>
      convertFx(input.quote, input.key),
    onSuccess: invalidateAccount,
  })
  const createUserMutation = useMutation({
    mutationFn: (input: { email: string; password: string }) =>
      createUser(input.email, input.password),
    onSuccess: invalidateAccount,
  })
  const impersonateMutation = useMutation({
    mutationFn: (user: User) => impersonate(user),
  })
  const restoreAdminMutation = useMutation({
    mutationFn: () => restoreAdmin(),
  })
  const createEndpointMutation = useMutation({
    mutationFn: (input: { url: string; events: string[] }) =>
      createEndpoint(input.url, input.events),
    onSuccess: invalidateAccount,
  })
  const deleteEndpointMutation = useMutation({
    mutationFn: (id: string) => deleteEndpoint(id),
    onSuccess: invalidateAccount,
  })
  // No invalidation: deliveries are part of the account query, and refetching
  // it from here would re-trigger the effect that calls this, forever.
  const loadDeliveriesMutation = useMutation({
    mutationFn: (endpointId: string) => loadDeliveries(endpointId),
  })
  // Stable across renders: WebhookConsole lists it as an effect dependency.
  const { mutateAsync: loadDeliveriesAsync } = loadDeliveriesMutation
  const stableLoadDeliveries = useCallback(
    (endpointId: string) => loadDeliveriesAsync(endpointId),
    [loadDeliveriesAsync]
  )
  const replayDeliveryMutation = useMutation({
    mutationFn: (id: string) => replayDelivery(id),
    onSuccess: invalidateAccount,
  })

  const value: GatewayContextValue = {
    session,
    originalAdmin,
    loadingAccount: !demoMode && accountQuery.isFetching,
    accountError:
      accountQuery.error instanceof Error ? accountQuery.error.message : "",
    users: accountUsers,
    wallets,
    transfers,
    endpoints,
    deliveries: currentDeliveries,
    notice,
    login: (email, password) => loginMutation.mutateAsync({ email, password }),
    register: (email, password) =>
      registerMutation.mutateAsync({ email, password }),
    logout: () => logoutMutation.mutateAsync(),
    refreshAccount: async () => {
      if (!demoMode) {
        await accountQuery.refetch()
      }
    },
    createWallet: (currency) => createWalletMutation.mutateAsync(currency),
    getWallet: (id) => getWalletMutation.mutateAsync(id),
    deposit: (walletId, amount, currency, key) =>
      depositMutation.mutateAsync({ walletId, amount, currency, key }),
    createTransfer: (input, key) =>
      createTransferMutation.mutateAsync({ transfer: input, key }),
    refreshTransfer: (id) => refreshTransferMutation.mutateAsync(id),
    quoteFx: (input) => quoteFxMutation.mutateAsync(input),
    convertFx: (quote, key) => convertFxMutation.mutateAsync({ quote, key }),
    createUser: (email, password) =>
      createUserMutation.mutateAsync({ email, password }),
    impersonate: (user) => impersonateMutation.mutateAsync(user),
    restoreAdmin: () => restoreAdminMutation.mutateAsync(),
    createEndpoint: (url, events) =>
      createEndpointMutation.mutateAsync({ url, events }),
    deleteEndpoint: (id) => deleteEndpointMutation.mutateAsync(id),
    loadDeliveries: stableLoadDeliveries,
    replayDelivery: (id) => replayDeliveryMutation.mutateAsync(id),
    clearNotice: () => setNotice(null),
  }

  return (
    <GatewayContext.Provider value={value}>{children}</GatewayContext.Provider>
  )
}

export function useGateway() {
  const context = useContext(GatewayContext)
  if (!context) {
    throw new Error("useGateway must be used within GatewayProvider")
  }
  return context
}
