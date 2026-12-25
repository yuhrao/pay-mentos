/// <reference types="vite/client" />

interface Window {
  /** Set at container start from the VITE_GATEWAY_URL environment variable. */
  __PAYMENTOS_ENV?: { VITE_GATEWAY_URL?: string }
}
