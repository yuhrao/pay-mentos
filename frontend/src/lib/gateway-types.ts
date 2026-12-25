export type Currency = "USD" | "EUR" | "GBP"

export type User = {
  id: string
  email: string
  created_at: string
  roles: string[]
}

export type Tokens = {
  access_token: string
  token_type: string
  expires_in: number
  refresh_token: string
}

export type Session = {
  user: User
  tokens: Tokens
}

export type Wallet = {
  id: string
  owner_id: string
  currency: Currency
  created_at: string
  balance: number
}

export type TransferState =
  | "pending"
  | "in_review"
  | "funds_held"
  | "completed"
  | "compensating"
  | "failed"
  | "reversed"

export type Transfer = {
  id: string
  from: string
  to: string
  amount: number
  currency: Currency
  state: TransferState
  failure_reason?: string
  created_at: string
  updated_at: string
}

export type Money = {
  amount: number
  currency: Currency
}

export type FxQuote = {
  id: string
  sell: Money
  buy: Money
  fee: Money
  rate: string
  expires_at: string
  transaction_id?: string
}

export type WebhookEndpoint = {
  id: string
  user_id?: string
  url: string
  event_types: string[]
  secret?: string
  created_at: string
}

export type WebhookDelivery = {
  id: string
  endpoint_id: string
  event_id: string
  event_type: string
  state: string
  attempts: number
  next_attempt_at: string
  last_status: number
  last_error: string
  last_response_ms: number
  created_at: string
}

export const currencies: Currency[] = ["USD", "EUR", "GBP"]

const currencyDigits: Record<Currency, number> = { USD: 2, EUR: 2, GBP: 2 }

export function formatMoney(amount: number, currency: Currency) {
  return new Intl.NumberFormat("en-US", {
    style: "currency",
    currency,
    minimumFractionDigits: currencyDigits[currency],
  }).format(amount / 10 ** currencyDigits[currency])
}

const minorFactor = (currency: Currency) => 10 ** currencyDigits[currency]

/** Splits minor units into whole and fraction parts, exactly: never a float. */
export function splitMinorUnits(amount: number, currency: Currency) {
  const factor = minorFactor(currency)
  return {
    whole: Math.trunc(amount / factor),
    cents: Math.abs(Math.round(amount % factor)),
  }
}

export function formatMoneyInput(amount: number, currency: Currency) {
  const { whole, cents } = splitMinorUnits(amount, currency)
  return `${whole.toLocaleString("en-US")}.${String(cents).padStart(currencyDigits[currency], "0")}`
}

export function shortId(id: string) {
  return id.length > 18 ? `${id.slice(0, 8)}…${id.slice(-4)}` : id
}

export function displayName(email: string) {
  const name = email
    .split("@")[0]
    .split(/[._-]/)
    .map((part) => part.charAt(0).toUpperCase() + part.slice(1))
    .join(" ")
  return name || email
}

export function initials(email: string) {
  return displayName(email)
    .split(" ")
    .map((part) => part[0])
    .join("")
    .slice(0, 2)
    .toUpperCase()
}

export function formatDate(value: string) {
  return new Intl.DateTimeFormat("en-US", {
    month: "short",
    day: "numeric",
    year: "numeric",
  }).format(new Date(value))
}

export function formatTime(value: string) {
  return new Intl.DateTimeFormat("en-US", {
    month: "short",
    day: "numeric",
    hour: "numeric",
    minute: "2-digit",
  }).format(new Date(value))
}
