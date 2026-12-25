import type {
  Transfer,
  User,
  Wallet,
  WebhookDelivery,
  WebhookEndpoint,
} from "@/lib/gateway-types"

const ago = (minutes: number) =>
  new Date(Date.now() - minutes * 60_000).toISOString()

export const demoUsers: User[] = [
  {
    id: "5f6dd8ea-86a8-4ed3-a2c1-cf7b53f31001",
    email: "alex@paymentos.dev",
    created_at: ago(60 * 24 * 184),
    roles: ["admin"],
  },
  {
    id: "5f6dd8ea-86a8-4ed3-a2c1-cf7b53f31002",
    email: "sofia@northstar.co",
    created_at: ago(60 * 24 * 92),
    roles: [],
  },
  {
    id: "5f6dd8ea-86a8-4ed3-a2c1-cf7b53f31003",
    email: "daniel@acme.io",
    created_at: ago(60 * 24 * 61),
    roles: ["reviewer"],
  },
  {
    id: "5f6dd8ea-86a8-4ed3-a2c1-cf7b53f31004",
    email: "priya@atlas.co",
    created_at: ago(60 * 24 * 34),
    roles: [],
  },
  {
    id: "5f6dd8ea-86a8-4ed3-a2c1-cf7b53f31005",
    email: "marcus@vertex.io",
    created_at: ago(60 * 24 * 12),
    roles: [],
  },
]

export const demoWallets: Wallet[] = [
  {
    id: "a4f4bfa2-b75f-4b8d-a94e-cb8d43a81001",
    owner_id: demoUsers[0].id,
    currency: "USD",
    balance: 1284200,
    created_at: ago(60 * 24 * 180),
  },
  {
    id: "a4f4bfa2-b75f-4b8d-a94e-cb8d43a81002",
    owner_id: demoUsers[0].id,
    currency: "EUR",
    balance: 840050,
    created_at: ago(60 * 24 * 120),
  },
  {
    id: "a4f4bfa2-b75f-4b8d-a94e-cb8d43a81003",
    owner_id: demoUsers[0].id,
    currency: "GBP",
    balance: 325000,
    created_at: ago(60 * 24 * 76),
  },
  {
    id: "a4f4bfa2-b75f-4b8d-a94e-cb8d43a82001",
    owner_id: demoUsers[1].id,
    currency: "USD",
    balance: 764000,
    created_at: ago(60 * 24 * 90),
  },
  {
    id: "a4f4bfa2-b75f-4b8d-a94e-cb8d43a83001",
    owner_id: demoUsers[2].id,
    currency: "USD",
    balance: 430025,
    created_at: ago(60 * 24 * 60),
  },
  {
    id: "a4f4bfa2-b75f-4b8d-a94e-cb8d43a84001",
    owner_id: demoUsers[3].id,
    currency: "EUR",
    balance: 225000,
    created_at: ago(60 * 24 * 30),
  },
]

export const demoTransfers: Transfer[] = [
  {
    id: "7f77b50e-d3f5-4b06-a9a2-69de2a771001",
    from: demoWallets[0].id,
    to: demoWallets[3].id,
    amount: 125000,
    currency: "USD",
    state: "funds_held",
    created_at: ago(4),
    updated_at: ago(3),
  },
  {
    id: "7f77b50e-d3f5-4b06-a9a2-69de2a771002",
    from: demoWallets[0].id,
    to: demoWallets[4].id,
    amount: 48000,
    currency: "USD",
    state: "completed",
    created_at: ago(47),
    updated_at: ago(46),
  },
  {
    id: "7f77b50e-d3f5-4b06-a9a2-69de2a771003",
    from: demoWallets[1].id,
    to: demoWallets[5].id,
    amount: 92000,
    currency: "EUR",
    state: "in_review",
    created_at: ago(60 * 3),
    updated_at: ago(60 * 3 - 1),
  },
  {
    id: "7f77b50e-d3f5-4b06-a9a2-69de2a771004",
    from: demoWallets[2].id,
    to: demoWallets[3].id,
    amount: 27500,
    currency: "GBP",
    state: "completed",
    created_at: ago(60 * 26),
    updated_at: ago(60 * 26 - 1),
  },
  {
    id: "7f77b50e-d3f5-4b06-a9a2-69de2a771005",
    from: demoWallets[0].id,
    to: demoWallets[4].id,
    amount: 36000,
    currency: "USD",
    state: "failed",
    failure_reason: "Destination wallet could not accept these funds.",
    created_at: ago(60 * 49),
    updated_at: ago(60 * 49),
  },
]

export const demoEndpoints: WebhookEndpoint[] = [
  {
    id: "e1d6f9a6-90b2-4ea0-a6d2-e2ea8bb31001",
    user_id: demoUsers[0].id,
    url: "https://api.paymentos.dev/hooks/transfers",
    event_types: ["transfer.completed.v1", "transfer.failed.v1"],
    created_at: ago(60 * 24 * 28),
  },
  {
    id: "e1d6f9a6-90b2-4ea0-a6d2-e2ea8bb31002",
    user_id: demoUsers[0].id,
    url: "https://ops.paymentos.dev/events",
    event_types: ["transfer.failed.v1"],
    created_at: ago(60 * 24 * 9),
  },
]

export const demoDeliveries: WebhookDelivery[] = [
  {
    id: "b62c21dc-5af4-4fd7-bdb7-ef3cebd31001",
    endpoint_id: demoEndpoints[0].id,
    event_id: demoTransfers[1].id,
    event_type: "transfer.completed.v1",
    state: "delivered",
    attempts: 1,
    next_attempt_at: ago(45),
    last_status: 200,
    last_error: "",
    last_response_ms: 184,
    created_at: ago(46),
  },
  {
    id: "b62c21dc-5af4-4fd7-bdb7-ef3cebd31002",
    endpoint_id: demoEndpoints[0].id,
    event_id: demoTransfers[4].id,
    event_type: "transfer.failed.v1",
    state: "retrying",
    attempts: 2,
    next_attempt_at: ago(-8),
    last_status: 503,
    last_error: "Service unavailable",
    last_response_ms: 402,
    created_at: ago(60 * 48),
  },
  {
    id: "b62c21dc-5af4-4fd7-bdb7-ef3cebd31003",
    endpoint_id: demoEndpoints[1].id,
    event_id: demoTransfers[4].id,
    event_type: "transfer.failed.v1",
    state: "delivered",
    attempts: 1,
    next_attempt_at: ago(60 * 48),
    last_status: 200,
    last_error: "",
    last_response_ms: 96,
    created_at: ago(60 * 48),
  },
]
