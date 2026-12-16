import { createContext, useContext } from "react"

import type { AuthTenant, AuthUser } from "@/lib/api"

export interface AuthContextValue {
  user: AuthUser
  tenant: AuthTenant
  role: string
  siteName: string
  siteIcon: string
  totpEnabled: boolean
  logout: () => Promise<void>
  refresh: () => Promise<void>
}

export const AuthContext = createContext<AuthContextValue | null>(null)

export function useAuth(): AuthContextValue {
  const ctx = useContext(AuthContext)
  if (!ctx) throw new Error("useAuth must be used inside AuthProvider")
  return ctx
}
