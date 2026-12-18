import { request } from "./client"

export type MemberRole = "owner" | "admin" | "member" | "viewer"
export type MemberStatus = "active" | "invited" | "disabled"

export interface Member {
  userId: string
  email: string
  displayName: string
  role: MemberRole
  status: MemberStatus
  createdAt: string
  lastLoginAt?: string
}

export function listMembers(): Promise<{ members: Member[] }> {
  return request("/api/v1/members")
}

export function createMember(input: {
  email: string
  displayName?: string
  role?: MemberRole
  password?: string
}): Promise<{ member: Member; temporaryPassword?: string }> {
  return request("/api/v1/members", { method: "POST", body: JSON.stringify(input) })
}

export function updateMember(
  userId: string,
  input: { role?: MemberRole; status?: MemberStatus },
): Promise<{ member: Member }> {
  return request(`/api/v1/members/${encodeURIComponent(userId)}`, {
    method: "PATCH",
    body: JSON.stringify(input),
  })
}
export function deleteMember(userId: string): Promise<void> {
  return request(`/api/v1/members/${encodeURIComponent(userId)}`, { method: "DELETE" })
}
