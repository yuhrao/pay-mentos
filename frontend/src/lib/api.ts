// The container sets the gateway URL at start; Vite's build-time variable is the dev default.
const gatewayUrl = (
  window.__PAYMENTOS_ENV?.VITE_GATEWAY_URL ||
  (import.meta.env.VITE_GATEWAY_URL as string | undefined)
)?.replace(/\/$/, "")

export const demoMode = !gatewayUrl

export class GatewayError extends Error {
  status: number
  code: string
  fields: Record<string, string>

  constructor(
    status: number,
    code: string,
    message: string,
    fields: Record<string, string> = {}
  ) {
    super(message)
    this.status = status
    this.code = code
    this.fields = fields
  }
}

type RequestOptions = {
  method?: "GET" | "POST" | "DELETE"
  token?: string
  body?: unknown
  idempotencyKey?: string
}

export async function api<T>(
  path: string,
  options: RequestOptions = {}
): Promise<T> {
  if (!gatewayUrl) {
    throw new Error("Set VITE_GATEWAY_URL to use a real gateway.")
  }

  const headers = new Headers()
  if (options.body !== undefined) {
    headers.set("Content-Type", "application/json")
  }
  if (options.token) {
    headers.set("Authorization", `Bearer ${options.token}`)
  }
  if (options.idempotencyKey) {
    headers.set("Idempotency-Key", options.idempotencyKey)
  }

  let response: Response
  try {
    response = await fetch(`${gatewayUrl}${path}`, {
      method: options.method ?? "GET",
      headers,
      body:
        options.body === undefined ? undefined : JSON.stringify(options.body),
    })
  } catch {
    throw new GatewayError(
      0,
      "gateway_unreachable",
      "The gateway could not be reached. Check its URL and that the local services are running."
    )
  }

  if (response.status === 204) {
    return undefined as T
  }

  const data = (await response.json().catch(() => null)) as {
    error?: {
      code?: string
      message?: string
      fields?: Record<string, string>
    }
  } | null

  if (!response.ok) {
    const error = data?.error
    const fieldMessage = Object.values(error?.fields ?? {}).join(" ")
    throw new GatewayError(
      response.status,
      error?.code ?? "request_failed",
      [error?.message, fieldMessage].filter(Boolean).join(" ") ||
        `The gateway returned ${response.status}.`,
      error?.fields
    )
  }

  return data as T
}
