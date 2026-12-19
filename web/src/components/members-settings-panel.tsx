import { useEffect, useState } from "react"
import { Copy, Loader2, Trash2, UserPlus } from "lucide-react"

import { Button } from "@/components/ui/button"
import { ConfirmDialog, type ConfirmRequest } from "@/components/ui/confirm-dialog"
import { Card } from "@/components/ui/card"
import { Field } from "@/components/ui/field"
import { Input } from "@/components/ui/input"
import {
  Select,
  SelectContent,
  SelectItem,
  SelectTrigger,
  SelectValue,
} from "@/components/ui/select"
import {
  createMember,
  deleteMember,
  listMembers,
  updateMember,
  type Member,
  type MemberRole,
  type MemberStatus,
} from "@/lib/api"
import { t } from "@/lib/i18n"
import { copyToClipboard } from "@/lib/clipboard"

const ROLES: MemberRole[] = ["owner", "admin", "member", "viewer"]
const STATUSES: MemberStatus[] = ["active", "disabled"]

const ROLE_LABELS: Record<MemberRole, string> = {
  owner: "Owner",
  admin: "Admin",
  member: "Member",
  viewer: "Viewer",
}

export function MembersSettingsPanel() {
  const [members, setMembers] = useState<Member[]>([])
  const [email, setEmail] = useState("")
  const [displayName, setDisplayName] = useState("")
  const [role, setRole] = useState<MemberRole>("member")
  const [password, setPassword] = useState("")
  const [temporary, setTemporary] = useState<string | null>(null)
  const [loading, setLoading] = useState(false)
  const [busy, setBusy] = useState(false)
  const [error, setError] = useState<string | null>(null)
  const [confirmRequest, setConfirmRequest] = useState<ConfirmRequest | null>(null)

  const refresh = async () => {
    setLoading(true)
    try {
      const result = await listMembers()
      setMembers(result.members ?? [])
    } catch (err) {
      setError(err instanceof Error ? err.message : t("Failed to load members"))
    } finally {
      setLoading(false)
    }
  }

  useEffect(() => {
    const timer = window.setTimeout(() => void refresh(), 0)
    return () => window.clearTimeout(timer)
  }, [])

  const invite = async () => {
    if (!email.trim() || busy) return
    setBusy(true)
    setError(null)
    setTemporary(null)
    try {
      const result = await createMember({
        email: email.trim(),
        displayName: displayName.trim() || undefined,
        role,
        password: password.trim() || undefined,
      })
      if (result.temporaryPassword) setTemporary(result.temporaryPassword)
      setEmail("")
      setDisplayName("")
      setPassword("")
      await refresh()
    } catch (err) {
      setError(err instanceof Error ? err.message : t("Failed to invite member"))
    } finally {
      setBusy(false)
    }
  }

  const remove = async (member: Member) => {
    setBusy(true)
    setError(null)
    try {
      await deleteMember(member.userId)
      setMembers((current) => current.filter((item) => item.userId !== member.userId))
    } catch (err) {
      setError(err instanceof Error ? err.message : t("Failed to remove member"))
    } finally {
      setBusy(false)
    }
  }

  const patch = async (member: Member, input: { role?: MemberRole; status?: MemberStatus }) => {
    setBusy(true)
    setError(null)
    try {
      const result = await updateMember(member.userId, input)
      setMembers((current) => current.map((item) => (item.userId === result.member.userId ? result.member : item)))
    } catch (err) {
      setError(err instanceof Error ? err.message : t("Failed to update member"))
    } finally {
      setBusy(false)
    }
  }

  return (
    <div className="space-y-4">
      <Card className="p-5 sm:p-6">
        <h2 className="text-sm font-semibold">{t("Members")}</h2>
        <p className="mt-1 text-xs text-muted-foreground">
          {t("Owners and admins can invite accounts; everyone in this tenant can sign in with their own credentials.")}
        </p>
        <div className="mt-4 grid gap-3 sm:grid-cols-2">
          <Field label={t("Email")} htmlFor="member-email">
            <Input id="member-email" value={email} onChange={(event) => setEmail(event.target.value)} placeholder="user@example.com" />
          </Field>
          <Field label={t("Display name")} htmlFor="member-name">
            <Input id="member-name" value={displayName} onChange={(event) => setDisplayName(event.target.value)} />
          </Field>
          <Field label={t("Role")} htmlFor="member-role">
            <Select value={role} onValueChange={(value) => setRole(value as MemberRole)}>
              <SelectTrigger id="member-role"><SelectValue /></SelectTrigger>
              <SelectContent>
                {ROLES.map((item) => (
                  <SelectItem key={item} value={item}>{t(ROLE_LABELS[item])}</SelectItem>
                ))}
              </SelectContent>
            </Select>
          </Field>
          <Field label={t("Temporary password (optional)")} htmlFor="member-password">
            <Input id="member-password" type="password" value={password} onChange={(event) => setPassword(event.target.value)} placeholder={t("Generated if blank")} autoComplete="new-password" />
          </Field>
        </div>
        <Button className="mt-3" onClick={() => void invite()} disabled={busy || !email.trim()}>
          {busy ? <Loader2 className="size-4 animate-spin" /> : <UserPlus className="size-4" />}
          {t("Invite member")}
        </Button>
        {temporary ? (
          <div className="mt-3 rounded-md border border-status-warning/40 bg-status-warning/10 p-2 text-xs">
            <p className="font-medium">{t("Share this temporary password once; it is not shown again.")}</p>
            <div className="mt-1 flex items-center gap-2">
              <code className="min-w-0 flex-1 truncate font-mono">{temporary}</code>
              <Button size="xs" variant="outline" onClick={() => void copyToClipboard(temporary)}>
                <Copy className="size-3" />
                {t("Copy")}
              </Button>
            </div>
          </div>
        ) : null}
        {error ? <p role="alert" className="mt-2 text-sm text-destructive">{error}</p> : null}
      </Card>

      <Card className="p-5 sm:p-6">
        <div className="space-y-2">
          {loading ? (
            <p className="text-sm text-muted-foreground">{t("Loading…")}</p>
          ) : members.length === 0 ? (
            <p className="text-sm text-muted-foreground">{t("No members yet.")}</p>
          ) : (
            members.map((member) => (
              <div key={member.userId} className="flex flex-wrap items-center gap-2 rounded-md border border-border p-2">
                <div className="min-w-0 flex-1">
                  <p className="truncate text-sm font-medium">{member.displayName || member.email}</p>
                  <p className="truncate text-xs text-muted-foreground">{member.email}</p>
                </div>
                <Select value={member.role} onValueChange={(value) => void patch(member, { role: value as MemberRole })} disabled={busy}>
                  <SelectTrigger className="h-8 w-28"><SelectValue /></SelectTrigger>
                  <SelectContent>
                    {ROLES.map((item) => <SelectItem key={item} value={item}>{t(ROLE_LABELS[item])}</SelectItem>)}
                  </SelectContent>
                </Select>
                <Select value={member.status} onValueChange={(value) => void patch(member, { status: value as MemberStatus })} disabled={busy}>
                  <SelectTrigger className="h-8 w-28"><SelectValue /></SelectTrigger>
                  <SelectContent>
                    {STATUSES.map((item) => <SelectItem key={item} value={item}>{t(item)}</SelectItem>)}
                  </SelectContent>
                </Select>
                <Button size="sm" variant="ghost" onClick={() => setConfirmRequest({
                  title: t("Remove member?"),
                  description: t("Their account is removed if it has no other tenant memberships."),
                  confirmLabel: t("Remove"),
                  destructive: true,
                  action: () => void remove(member),
                })} disabled={busy}>
                  <Trash2 className="size-4" />
                </Button>
              </div>
            ))
          )}
        </div>
      </Card>
      <ConfirmDialog
        request={confirmRequest}
        onOpenChange={(open) => { if (!open) setConfirmRequest(null) }}
      />
    </div>
  )
}