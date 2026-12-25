import { useState, type FormEvent } from "react"
import { ArrowRight, Check, LoaderCircle, ShieldCheck } from "lucide-react"

import { Brand } from "@/components/atoms/brand"
import { Button } from "@/components/atoms/ui/button"
import { Input } from "@/components/atoms/ui/input"
import { FormError } from "@/components/molecules/form-error"
import { FormField } from "@/components/molecules/form-field"
import { useGateway } from "@/hooks/use-gateway"
import { demoMode } from "@/lib/api"
import { cn } from "cn"

export function LoginPage() {
  const { login, register } = useGateway()
  const [mode, setMode] = useState<"login" | "register">("login")
  const [email, setEmail] = useState(demoMode ? "alex@paymentos.dev" : "")
  const [password, setPassword] = useState(demoMode ? "demo-password" : "")
  const [busy, setBusy] = useState(false)
  const [error, setError] = useState("")

  const submit = async (event: FormEvent) => {
    event.preventDefault()
    setBusy(true)
    setError("")
    try {
      if (mode === "login") {
        await login(email.trim(), password)
      } else {
        await register(email.trim(), password)
      }
    } catch (reason) {
      setError(
        reason instanceof Error ? reason.message : "Authentication failed."
      )
    } finally {
      setBusy(false)
    }
  }

  return (
    <main className="grid min-h-svh bg-background lg:grid-cols-[1.1fr_0.9fr]">
      <section className="relative hidden overflow-hidden bg-foreground p-12 text-background lg:flex lg:flex-col lg:justify-between">
        <Brand />
        <div className="relative z-10 max-w-xl">
          <p className="font-mono text-[10px] tracking-[0.18em] text-background/50 uppercase">
            Gateway / Operations
          </p>
          <h1 className="mt-6 text-5xl leading-[1.03] font-medium tracking-[-0.055em]">
            Every payment.
            <br />
            One clear trail.
          </h1>
          <p className="mt-6 max-w-md text-sm leading-7 text-background/60">
            Wallets, transfers, currency exchange, and signed events—connected
            to the same public gateway your systems use.
          </p>
        </div>
        <div className="relative z-10 max-w-lg border border-background/15 bg-background/[0.03] p-5">
          <div className="flex items-center justify-between font-mono text-[9px] tracking-wider text-background/50 uppercase">
            <span>Transfer / tracked saga</span>
            <span>Idempotent</span>
          </div>
          <div className="mt-6 grid grid-cols-[1fr_auto_1fr] items-center gap-4">
            <div>
              <span className="text-[10px] text-background/50">From</span>
              <p className="mt-2 font-mono text-xs">USD ····1001</p>
            </div>
            <ArrowRight className="size-5 text-primary" />
            <div className="text-right">
              <span className="text-[10px] text-background/50">To</span>
              <p className="mt-2 font-mono text-xs">USD ····2001</p>
            </div>
          </div>
          <div className="mt-6 flex items-center gap-2 border-t border-dashed border-background/15 pt-4 text-[11px] text-background/60">
            <ShieldCheck className="size-4 text-primary" /> Reviewed before
            money moves
          </div>
        </div>
        <div className="pointer-events-none absolute -top-24 -right-32 size-[480px] rounded-full border border-background/5" />
        <div className="pointer-events-none absolute -top-4 -right-12 size-[280px] rounded-full border border-background/5" />
      </section>
      <section className="flex items-center justify-center px-5 py-10 sm:px-10">
        <div className="w-full max-w-sm">
          <Brand className="mb-12 lg:hidden" />
          <p className="font-mono text-[10px] tracking-[0.16em] text-primary uppercase">
            {demoMode ? "Demo workspace" : "Live gateway"}
          </p>
          <h2 className="mt-3 text-3xl font-semibold tracking-[-0.045em]">
            {mode === "login" ? "Welcome back." : "Create your account."}
          </h2>
          <p className="mt-2 text-sm leading-6 text-muted-foreground">
            {mode === "login"
              ? "Sign in to open your payment workspace."
              : "Register through the public auth API."}
          </p>
          <div className="mt-8 grid grid-cols-2 border-b border-border">
            {(["login", "register"] as const).map((item) => (
              <button
                key={item}
                className={cn(
                  "border-b-2 py-3 text-xs font-medium capitalize",
                  mode === item
                    ? "border-primary text-foreground"
                    : "border-transparent text-muted-foreground"
                )}
                onClick={() => {
                  setMode(item)
                  setError("")
                }}
              >
                {item === "login" ? "Sign in" : "Register"}
              </button>
            ))}
          </div>
          <form onSubmit={submit} className="mt-7 grid gap-6">
            <FormField label="Email address" htmlFor="auth-email">
              <Input
                id="auth-email"
                type="email"
                autoComplete="email"
                value={email}
                onChange={(event) => setEmail(event.target.value)}
                required
                autoFocus
              />
            </FormField>
            <FormField
              label="Password"
              htmlFor="auth-password"
              hint={mode === "register" ? "12–128 characters" : undefined}
            >
              <Input
                id="auth-password"
                type="password"
                autoComplete={
                  mode === "login" ? "current-password" : "new-password"
                }
                minLength={mode === "register" ? 12 : undefined}
                maxLength={128}
                value={password}
                onChange={(event) => setPassword(event.target.value)}
                required
              />
            </FormField>
            <FormError message={error} />
            <Button type="submit" size="lg" className="w-full" disabled={busy}>
              {busy ? (
                <LoaderCircle className="animate-spin" />
              ) : mode === "register" ? (
                <Check />
              ) : (
                <ArrowRight />
              )}
              {mode === "login" ? "Enter workspace" : "Create account"}
            </Button>
          </form>
          {demoMode && (
            <p className="mt-5 bg-muted p-3 text-[11px] leading-5 text-muted-foreground">
              Demo credentials are filled in. No data leaves your browser. Set{" "}
              <code>VITE_GATEWAY_URL</code> to connect the real services.
            </p>
          )}
        </div>
      </section>
    </main>
  )
}
