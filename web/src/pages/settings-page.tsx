import { useEffect, useRef, useState } from "react";
import type { ChangeEvent, FormEvent } from "react";

import { SiteLogoMark } from "@/components/site-logo";
import { Badge } from "@/components/ui/badge";
import { Button } from "@/components/ui/button";
import { Card } from "@/components/ui/card";
import { Checkbox } from "@/components/ui/checkbox";
import { ConfirmDialog, type ConfirmRequest } from "@/components/ui/confirm-dialog";
import { Field } from "@/components/ui/field";
import { Input } from "@/components/ui/input";
import { PageHeader } from "@/components/ui/page-header";
import { MembersSettingsPanel } from "@/components/members-settings-panel";
import {
  Select,
  SelectContent,
  SelectItem,
  SelectTrigger,
  SelectValue,
} from "@/components/ui/select";
import {
  disableLoginKey,
  disableTOTP,
  enableTOTP,
  fetchSystemBackup,
  getSystemSettings,
  restoreSystemBackup,
  revokeOtherSessions,
  rotateLoginKey,
  setupTOTP,
  updateAccount,
  updateSystemSettings,
} from "@/lib/api";
import { readCacheStale } from "@/lib/api/cache";
import { useAuth } from "@/lib/auth-context";
import { copyToClipboard } from "@/lib/clipboard";
import { useI18n } from "@/lib/i18n";

type SystemSettings = Awaited<ReturnType<typeof getSystemSettings>>;
type BackupPayload = Awaited<ReturnType<typeof fetchSystemBackup>>;

type TabKey = "branding" | "account" | "security" | "backup" | "members";

type RestoreScopes = {
  includeBranding: boolean;
  includeSources: boolean;
  includeHosts: boolean;
  includeTagRules: boolean;
  includeDetectionTargets: boolean;
  includeRouting: boolean;
  includeTemplates: boolean;
};

type BackupCounts = {
  sources: number;
  ruleSets: number;
  routingRules: number;
  templates: number;
  hosts: number;
  detectionTargets: number;
  tagRules: number;
};

const TABS: { key: TabKey; label: string }[] = [
  { key: "branding", label: "Site & branding" },
  { key: "account", label: "Account & password" },
  { key: "security", label: "Login verification" },
  { key: "backup", label: "Backup & restore" },
  { key: "members", label: "Members" },
];

const PRESET_ICONS = ["🌐", "⚡", "🧭", "🛡️", "🚀", "🔮", "🛰️", "🧩"];

const MAX_ICON_BYTES = 160 * 1024;
const ICON_MIME_TYPES = ["image/png", "image/jpeg", "image/webp", "image/svg+xml"];

const SESSION_TTL_OPTIONS: { value: string; label: string }[] = [
  { value: "24", label: "24 hours" },
  { value: "168", label: "7 days (168h)" },
  { value: "720", label: "30 days (720h)" },
  { value: "2160", label: "90 days (2160h)" },
];

const RESTORE_SCOPES: { key: keyof RestoreScopes; label: string }[] = [
  { key: "includeBranding", label: "Site branding" },
  { key: "includeSources", label: "Node sources" },
  { key: "includeHosts", label: "Host overrides" },
  { key: "includeTagRules", label: "Tag rules" },
  { key: "includeDetectionTargets", label: "Detection targets" },
  { key: "includeRouting", label: "Routing rules & rule sets" },
  { key: "includeTemplates", label: "Delivery templates" },
];

function readErrorMessage(error: unknown, fallback: string): string {
  if (error instanceof Error && error.message.trim()) return error.message;
  if (typeof error === "string" && error.trim()) return error;
  return fallback;
}

function readCount(source: Record<string, unknown>, keys: string[]): number {
  for (const key of keys) {
    const value = source[key];
    if (Array.isArray(value)) return value.length;
    if (value && typeof value === "object") return Object.keys(value as Record<string, unknown>).length;
  }
  return 0;
}

function summarizeBackup(root: Record<string, unknown>): BackupCounts {
  const nested = root.data;
  const scope =
    nested && typeof nested === "object" && !Array.isArray(nested)
      ? (nested as Record<string, unknown>)
      : root;

  return {
    sources: readCount(scope, ["sources", "nodeSources", "sourceList", "providers"]),
    ruleSets: readCount(scope, ["routeRuleSets", "ruleSets", "ruleGroups", "ruleProviders"]),
    routingRules: readCount(scope, ["routeRules", "routingRules", "routes", "routing"]),
    templates: readCount(scope, ["templates", "deliveryTemplates"]),
    hosts: readCount(scope, ["hosts", "hostOverrides"]),
    detectionTargets: readCount(scope, ["detectionTargets", "targets"]),
    tagRules: readCount(scope, ["tagRules", "tags"]),
  };
}

function buildBackupFileName(date: Date = new Date()): string {
  const pad = (value: number) => String(value).padStart(2, "0");
  const stamp = [
    date.getFullYear(),
    pad(date.getMonth() + 1),
    pad(date.getDate()),
  ].join("");
  const time = [pad(date.getHours()), pad(date.getMinutes()), pad(date.getSeconds())].join("");
  return `haomesh-backup-${stamp}-${time}.json`;
}

function StatTile({ label, value }: { label: string; value: number }) {
  return (
    <div className="rounded-lg border border-border/60 bg-muted/30 px-3 py-2">
      <p className="text-[11px] uppercase tracking-wide text-muted-foreground">{label}</p>
      <p className="mt-0.5 text-sm font-medium text-foreground">{value}</p>
    </div>
  );
}

export function SettingsPage() {
  const { t } = useI18n();
  const { user, siteName, siteIcon, totpEnabled, refresh } = useAuth();

  const [tab, setTab] = useState<TabKey>("branding");

  // Branding
  // Paint the cached settings first, then revalidate; the form drafts below are
  // still filled from the server answer, so a stale copy never becomes a value
  // the user saves by accident.
  const [settings, setSettings] = useState<SystemSettings | null>(
    () => readCacheStale<SystemSettings>("/api/v1/system/settings") ?? null,
  );
  const [draftSiteName, setDraftSiteName] = useState(siteName ?? "");
  const [draftSiteIcon, setDraftSiteIcon] = useState(siteIcon ?? "");
  const [sessionTtl, setSessionTtl] = useState<number>(24);
  const [brandingSaving, setBrandingSaving] = useState(false);
  const [brandingError, setBrandingError] = useState<string | null>(null);
  const [brandingSuccess, setBrandingSuccess] = useState<string | null>(null);
  const iconFileRef = useRef<HTMLInputElement | null>(null);

  // Account
  const [displayName, setDisplayName] = useState(user?.displayName ?? "");
  const [email, setEmail] = useState(user?.email ?? "");
  const [currentPassword, setCurrentPassword] = useState("");
  const [newPassword, setNewPassword] = useState("");
  const [confirmNewPassword, setConfirmNewPassword] = useState("");
  const [accountSaving, setAccountSaving] = useState(false);
  const [accountError, setAccountError] = useState<string | null>(null);
  const [accountSuccess, setAccountSuccess] = useState<string | null>(null);

  // Security
  const [securitySaving, setSecuritySaving] = useState(false);
  const [securityError, setSecurityError] = useState<string | null>(null);
  const [securitySuccess, setSecuritySuccess] = useState<string | null>(null);
  const [revoking, setRevoking] = useState(false);

  const [totpSetup, setTotpSetup] = useState<{ secret: string; otpauthUrl: string } | null>(null);
  const [totpSetupLoading, setTotpSetupLoading] = useState(false);
  const [totpPassword, setTotpPassword] = useState("");
  const [totpCode, setTotpCode] = useState("");
  const [totpBusy, setTotpBusy] = useState(false);
  const [totpError, setTotpError] = useState<string | null>(null);
  const [totpSuccess, setTotpSuccess] = useState<string | null>(null);
  const [copiedField, setCopiedField] = useState<"secret" | "uri" | "loginKey" | null>(null);

  const [loginKeyEnabled, setLoginKeyEnabled] = useState(false);
  const [loginKeyPassword, setLoginKeyPassword] = useState("");
  const [generatedLoginKey, setGeneratedLoginKey] = useState<string | null>(null);
  const [loginKeyBusy, setLoginKeyBusy] = useState(false);
  const [loginKeyError, setLoginKeyError] = useState<string | null>(null);
  const [loginKeySuccess, setLoginKeySuccess] = useState<string | null>(null);

  // Backup
  const [exporting, setExporting] = useState(false);
  const [exportCounts, setExportCounts] = useState<BackupCounts | null>(null);
  const [backupPayload, setBackupPayload] = useState<BackupPayload | null>(null);
  const [backupCounts, setBackupCounts] = useState<BackupCounts | null>(null);
  const [backupFileName, setBackupFileName] = useState("");
  const [backupError, setBackupError] = useState<string | null>(null);
  const [backupSuccess, setBackupSuccess] = useState<string | null>(null);
  const [restoring, setRestoring] = useState(false);
  const [restoreStats, setRestoreStats] = useState<{
    imported: number;
    updated: number;
    skipped: number;
    failed?: number;
    errors?: string[];
  } | null>(null);
  const [restoreScopes, setRestoreScopes] = useState<RestoreScopes>({
    includeBranding: true,
    includeSources: true,
    includeHosts: true,
    includeTagRules: true,
    includeDetectionTargets: true,
    includeRouting: true,
    includeTemplates: true,
  });
  const backupFileRef = useRef<HTMLInputElement | null>(null);

  const [confirmRequest, setConfirmRequest] = useState<ConfirmRequest | null>(null);

  useEffect(() => {
    let cancelled = false;
    getSystemSettings()
      .then((data) => {
        if (cancelled) return;
        setSettings(data);
        setDraftSiteName(data.siteName ?? "");
        setDraftSiteIcon(data.siteIcon ?? "");
        setSessionTtl(data.sessionTtlHours || 24);
        setLoginKeyEnabled(Boolean(data.loginKeyEnabled));
      })
      .catch((error: unknown) => {
        if (cancelled) return;
        setBrandingError(
          readErrorMessage(error, t("Could not load system settings. Please reload the page.")),
        );
      });
    return () => {
      cancelled = true;
    };
    // eslint-disable-next-line react-hooks/exhaustive-deps
  }, []);

  function toggleScope(key: keyof RestoreScopes, value: boolean) {
    setRestoreScopes((prev) => ({ ...prev, [key]: value }));
  }

  function handleIconFileChange(event: ChangeEvent<HTMLInputElement>) {
    const file = event.target.files?.[0];
    event.target.value = "";
    if (!file) return;

    if (!ICON_MIME_TYPES.includes(file.type)) {
      setBrandingError(t("Icon must be a PNG, JPEG, WebP or SVG image."));
      return;
    }
    if (file.size > MAX_ICON_BYTES) {
      setBrandingError(t("Icon must be 160 KB or smaller."));
      return;
    }

    const reader = new FileReader();
    reader.onload = () => {
      const result = typeof reader.result === "string" ? reader.result : "";
      if (!result) {
        setBrandingError(t("Could not read the selected image."));
        return;
      }
      setDraftSiteIcon(result);
      setBrandingError(null);
    };
    reader.onerror = () => setBrandingError(t("Could not read the selected image."));
    reader.readAsDataURL(file);
  }

  async function handleSaveBranding() {
    const nextName = draftSiteName.trim();
    if (nextName.length < 1) {
      setBrandingError(t("Site name is required."));
      setBrandingSuccess(null);
      return;
    }
    if (nextName.length > 60) {
      setBrandingError(t("Site name must be 60 characters or fewer."));
      setBrandingSuccess(null);
      return;
    }

    setBrandingSaving(true);
    setBrandingError(null);
    setBrandingSuccess(null);
    try {
      const next = await updateSystemSettings({
        siteName: nextName,
        siteIcon: draftSiteIcon,
        sessionTtlHours: sessionTtl,
      });
      setSettings(next);
      setDraftSiteName(next.siteName ?? nextName);
      setDraftSiteIcon(next.siteIcon ?? draftSiteIcon);
      if (next.sessionTtlHours) setSessionTtl(next.sessionTtlHours);
      await refresh();
      setBrandingSuccess(t("Saved. Branding is now applied across the workspace."));
    } catch (error) {
      setBrandingError(
        readErrorMessage(error, t("Could not save branding. Please try again.")),
      );
    } finally {
      setBrandingSaving(false);
    }
  }

  async function handleSaveAccount(event: FormEvent<HTMLFormElement>) {
    event.preventDefault();
    const nextDisplayName = displayName.trim();
    const nextEmail = email.trim();

    if (!nextDisplayName) {
      setAccountError(t("Display name is required."));
      setAccountSuccess(null);
      return;
    }
    if (!nextEmail) {
      setAccountError(t("Email is required."));
      setAccountSuccess(null);
      return;
    }
    if (!currentPassword) {
      setAccountError(t("Current password is required to save changes."));
      setAccountSuccess(null);
      return;
    }
    if (newPassword && newPassword.length < 10) {
      setAccountError(t("New password must be at least 10 characters."));
      setAccountSuccess(null);
      return;
    }
    if (newPassword && newPassword !== confirmNewPassword) {
      setAccountError(t("The two new password entries do not match."));
      setAccountSuccess(null);
      return;
    }

    setAccountSaving(true);
    setAccountError(null);
    setAccountSuccess(null);
    try {
      const result = await updateAccount({
        currentPassword,
        email: nextEmail,
        displayName: nextDisplayName,
        newPassword: newPassword ? newPassword : undefined,
      });
      await refresh();
      setCurrentPassword("");
      setNewPassword("");
      setConfirmNewPassword("");
      setAccountSuccess(
        result.passwordChanged
          ? t("Account updated. Sessions on other devices have been signed out.")
          : t("Account updated."),
      );
    } catch (error) {
      setAccountError(readErrorMessage(error, t("Could not update the account.")));
    } finally {
      setAccountSaving(false);
    }
  }

  async function handleSaveSessionTtl() {
    setSecuritySaving(true);
    setSecurityError(null);
    setSecuritySuccess(null);
    try {
      const next = await updateSystemSettings({
        siteName: settings?.siteName ?? draftSiteName.trim(),
        siteIcon: settings?.siteIcon ?? draftSiteIcon,
        sessionTtlHours: sessionTtl,
      });
      setSettings(next);
      if (next.sessionTtlHours) setSessionTtl(next.sessionTtlHours);
      setSecuritySuccess(t("Session lifetime updated."));
    } catch (error) {
      setSecurityError(readErrorMessage(error, t("Could not update the session lifetime.")));
    } finally {
      setSecuritySaving(false);
    }
  }

  function requestRevokeOtherSessions() {
    setConfirmRequest({
      title: t("Sign out other devices?"),
      description: t(
        "Every other active session will be terminated immediately. This device stays signed in.",
      ),
      confirmLabel: t("Sign out others"),
      destructive: true,
      action: () => {
        void (async () => {
          setRevoking(true);
          setSecurityError(null);
          setSecuritySuccess(null);
          try {
            await revokeOtherSessions();
            setSecuritySuccess(t("Other device sessions have been signed out."));
          } catch (error) {
            setSecurityError(
              readErrorMessage(error, t("Could not revoke other sessions.")),
            );
          } finally {
            setRevoking(false);
            setConfirmRequest(null);
          }
        })();
      },
    });
  }

  async function handleSetupTotp() {
    setTotpSetupLoading(true);
    setTotpError(null);
    setTotpSuccess(null);
    try {
      const data = await setupTOTP();
      setTotpSetup({ secret: data.secret, otpauthUrl: data.otpauthUrl });
    } catch (error) {
      setTotpError(readErrorMessage(error, t("Could not generate a setup key.")));
    } finally {
      setTotpSetupLoading(false);
    }
  }

  async function handleCopy(value: string, kind: "secret" | "uri" | "loginKey") {
    try {
      await copyToClipboard(value);
      setCopiedField(kind);
      window.setTimeout(() => {
        setCopiedField((prev) => (prev === kind ? null : prev));
      }, 1500);
    } catch {
      setTotpError(t("Could not copy to the clipboard."));
    }
  }

  async function handleEnableTotp(event: FormEvent<HTMLFormElement>) {
    event.preventDefault();
    if (!totpSetup) return;

    const code = totpCode.trim();
    if (!totpPassword) {
      setTotpError(t("Current password is required."));
      setTotpSuccess(null);
      return;
    }
    if (!/^\d{6}$/.test(code)) {
      setTotpError(t("Enter the 6-digit code from your authenticator app."));
      setTotpSuccess(null);
      return;
    }

    setTotpBusy(true);
    setTotpError(null);
    setTotpSuccess(null);
    try {
      await enableTOTP({ currentPassword: totpPassword, secret: totpSetup.secret, code });
      await refresh();
      setTotpSetup(null);
      setTotpPassword("");
      setTotpCode("");
      setTotpSuccess(t("Two-factor authentication is now enabled."));
    } catch (error) {
      setTotpError(readErrorMessage(error, t("Could not enable two-factor authentication.")));
    } finally {
      setTotpBusy(false);
    }
  }

  async function handleDisableTotp(event: FormEvent<HTMLFormElement>) {
    event.preventDefault();

    const code = totpCode.trim();
    if (!totpPassword) {
      setTotpError(t("Current password is required."));
      setTotpSuccess(null);
      return;
    }
    if (!/^\d{6}$/.test(code)) {
      setTotpError(t("Enter the 6-digit code from your authenticator app."));
      setTotpSuccess(null);
      return;
    }

    setTotpBusy(true);
    setTotpError(null);
    setTotpSuccess(null);
    try {
      await disableTOTP({ currentPassword: totpPassword, code });
      await refresh();
      setTotpPassword("");
      setTotpCode("");
      setTotpSuccess(t("Two-factor authentication has been disabled."));
    } catch (error) {
      setTotpError(readErrorMessage(error, t("Could not disable two-factor authentication.")));
    } finally {
      setTotpBusy(false);
    }
  }

  async function handleRotateLoginKey(event: FormEvent) {
    event.preventDefault();
    setLoginKeyError(null);
    setLoginKeySuccess(null);
    if (!loginKeyPassword) {
      setLoginKeyError(t("Current password is required to manage the access key."));
      return;
    }
    setLoginKeyBusy(true);
    try {
      const res = await rotateLoginKey(loginKeyPassword);
      setLoginKeyEnabled(true);
      setGeneratedLoginKey(res.key);
      setLoginKeyPassword("");
      setLoginKeySuccess(t("New master access key generated. Save it now — it is shown once."));
      await refresh();
    } catch (error) {
      setLoginKeyError(readErrorMessage(error, t("Could not generate access key.")));
    } finally {
      setLoginKeyBusy(false);
    }
  }

  async function handleDisableLoginKey() {
    setLoginKeyError(null);
    setLoginKeySuccess(null);
    if (!loginKeyPassword) {
      setLoginKeyError(t("Enter your current password to disable access key login."));
      return;
    }
    setLoginKeyBusy(true);
    try {
      await disableLoginKey(loginKeyPassword);
      setLoginKeyEnabled(false);
      setGeneratedLoginKey(null);
      setLoginKeyPassword("");
      setLoginKeySuccess(t("Access key login has been disabled."));
      await refresh();
    } catch (error) {
      setLoginKeyError(readErrorMessage(error, t("Could not disable access key login.")));
    } finally {
      setLoginKeyBusy(false);
    }
  }

  async function handleExportBackup() {
    setExporting(true);
    setBackupError(null);
    setBackupSuccess(null);
    try {
      const payload = await fetchSystemBackup();
      setExportCounts(summarizeBackup(payload as unknown as Record<string, unknown>));

      const blob = new Blob([JSON.stringify(payload, null, 2)], { type: "application/json" });
      const url = URL.createObjectURL(blob);
      const link = document.createElement("a");
      link.href = url;
      link.download = buildBackupFileName();
      document.body.appendChild(link);
      link.click();
      link.remove();
      window.setTimeout(() => URL.revokeObjectURL(url), 2000);

      setBackupSuccess(t("Backup downloaded."));
    } catch (error) {
      setBackupError(readErrorMessage(error, t("Could not export the backup.")));
    } finally {
      setExporting(false);
    }
  }

  async function handleBackupFileChange(event: ChangeEvent<HTMLInputElement>) {
    const file = event.target.files?.[0];
    event.target.value = "";
    if (!file) return;

    setBackupError(null);
    setBackupSuccess(null);
    setRestoreStats(null);

    if (!file.name.toLowerCase().endsWith(".json")) {
      setBackupError(t("Please choose a .json backup file."));
      return;
    }

    let text = "";
    try {
      text = await file.text();
    } catch {
      setBackupError(t("Could not read the selected file."));
      return;
    }

    let parsed: unknown;
    try {
      parsed = JSON.parse(text);
    } catch {
      setBackupPayload(null);
      setBackupCounts(null);
      setBackupFileName("");
      setBackupError(t("This file is not valid JSON."));
      return;
    }

    if (!parsed || typeof parsed !== "object" || Array.isArray(parsed)) {
      setBackupPayload(null);
      setBackupCounts(null);
      setBackupFileName("");
      setBackupError(t("This file does not look like a HaoMesh backup."));
      return;
    }

    const root = parsed as Record<string, unknown>;
    const version = root.version;
    if (typeof version !== "string" && typeof version !== "number") {
      setBackupPayload(null);
      setBackupCounts(null);
      setBackupFileName("");
      setBackupError(t("This backup is missing a version field."));
      return;
    }

    setBackupPayload(parsed as BackupPayload);
    setBackupCounts(summarizeBackup(root));
    setBackupFileName(file.name);
  }

  function requestRestore() {
    const payload = backupPayload;
    if (!payload) {
      setBackupError(t("Choose a backup file first."));
      return;
    }

    const scopes = restoreScopes;
    const hasScope = RESTORE_SCOPES.some((item) => scopes[item.key]);
    if (!hasScope) {
      setBackupError(t("Select at least one section to restore."));
      return;
    }

    setConfirmRequest({
      title: t("Restore selected configuration?"),
      description: t(
        "Existing items with the same identity will be updated in place. This action cannot be undone.",
      ),
      confirmLabel: t("Restore"),
      destructive: true,
      action: () => {
        void (async () => {
          setRestoring(true);
          setBackupError(null);
          setBackupSuccess(null);
          try {
            const result = await restoreSystemBackup({
              backup: payload,
              includeBranding: scopes.includeBranding,
              includeSources: scopes.includeSources,
              includeHosts: scopes.includeHosts,
              includeTagRules: scopes.includeTagRules,
              includeDetectionTargets: scopes.includeDetectionTargets,
              includeRouting: scopes.includeRouting,
              includeTemplates: scopes.includeTemplates,
            });
            setRestoreStats(result.stats);
            await refresh();
            if (result.ok && (result.stats.failed ?? 0) === 0) {
              setBackupSuccess(t("Restore completed."));
            } else {
              setBackupError(
                t("Some items could not be restored. Review the errors below."),
              );
            }
          } catch (error) {
            setBackupError(readErrorMessage(error, t("Could not restore the backup.")));
          } finally {
            setRestoring(false);
            setConfirmRequest(null);
          }
        })();
      },
    });
  }

  return (
    <div className="space-y-6">
      <PageHeader
        title={t("System settings")}
        description={t(
          "Configure site branding, administrator credentials, two-factor login verification, and configuration backup or restore.",
        )}
      />

      <div className="flex flex-wrap gap-1 rounded-xl border border-border/60 bg-muted/40 p-1">
        {TABS.map((item) => {
          const active = tab === item.key;
          return (
            <button
              key={item.key}
              type="button"
              onClick={() => setTab(item.key)}
              aria-pressed={active}
              className={`rounded-lg px-3 py-1.5 text-sm font-medium transition-colors ${
                active
                  ? "bg-background text-foreground shadow-sm"
                  : "text-muted-foreground hover:text-foreground"
              }`}
            >
              {t(item.label)}
            </button>
          );
        })}
      </div>

      {tab === "members" ? <MembersSettingsPanel /> : null}

      {tab === "branding" ? (
        <Card className="p-5 sm:p-6">
          <div className="grid gap-6 lg:grid-cols-[220px_minmax(0,1fr)]">
            <div className="flex flex-col items-center justify-center gap-3 rounded-xl border border-border/60 bg-muted/30 p-5">
              <SiteLogoMark siteIcon={draftSiteIcon} className="size-11 rounded-lg" />
              <div className="text-center">
                <p className="text-sm font-medium text-foreground">
                  {draftSiteName.trim() || "HaoMesh"}
                </p>
                <p className="mt-0.5 text-xs text-muted-foreground">{t("Live preview")}</p>
              </div>
            </div>

            <div className="space-y-5">
              <Field label={t("Site name")}>
                <Input
                  value={draftSiteName}
                  maxLength={60}
                  placeholder="HaoMesh"
                  onChange={(event) => setDraftSiteName(event.target.value)}
                />
                <p className="mt-1.5 text-xs text-muted-foreground">
                  {t(
                    "1 to 60 characters. Shown in the sidebar, page titles and the browser tab.",
                  )}
                </p>
              </Field>

              <Field label={t("Site icon")}>
                <div className="space-y-3">
                  <Input
                    value={draftSiteIcon}
                    placeholder={t("Emoji, image URL, or uploaded data URL")}
                    onChange={(event) => setDraftSiteIcon(event.target.value)}
                  />

                  <div className="flex flex-wrap gap-1.5">
                    {PRESET_ICONS.map((icon) => (
                      <button
                        key={icon}
                        type="button"
                        aria-label={icon}
                        onClick={() => setDraftSiteIcon(icon)}
                        className={`flex size-8 items-center justify-center rounded-md border text-base transition-colors ${
                          draftSiteIcon === icon
                            ? "border-foreground/30 bg-muted"
                            : "border-border/60 hover:bg-muted/60"
                        }`}
                      >
                        {icon}
                      </button>
                    ))}
                  </div>

                  <div className="flex flex-wrap items-center gap-2">
                    <input
                      ref={iconFileRef}
                      type="file"
                      accept="image/png,image/jpeg,image/webp,image/svg+xml"
                      className="hidden"
                      onChange={handleIconFileChange}
                    />
                    <Button
                      type="button"
                      variant="outline"
                      size="sm"
                      onClick={() => iconFileRef.current?.click()}
                    >
                      {t("Upload image")}
                    </Button>
                    <Button
                      type="button"
                      variant="ghost"
                      size="sm"
                      onClick={() => setDraftSiteIcon("")}
                    >
                      {t("Reset to default")}
                    </Button>
                    <span className="text-xs text-muted-foreground">
                      {t("PNG, JPEG, WebP or SVG, up to 160 KB.")}
                    </span>
                  </div>
                </div>
              </Field>

              <div className="flex flex-wrap items-center gap-3 border-t border-border/60 pt-4">
                <Button type="button" onClick={handleSaveBranding} disabled={brandingSaving}>
                  {brandingSaving ? t("Saving…") : t("Save changes")}
                </Button>
                {brandingError ? (
                  <p className="text-sm text-red-600 dark:text-red-400">{brandingError}</p>
                ) : null}
                {brandingSuccess ? (
                  <p className="text-sm text-emerald-600 dark:text-emerald-400">{brandingSuccess}</p>
                ) : null}
              </div>
            </div>
          </div>
        </Card>
      ) : null}

      {tab === "account" ? (
        <Card className="p-5 sm:p-6">
          <form onSubmit={handleSaveAccount} className="space-y-5">
            <div className="grid gap-4 sm:grid-cols-2">
              <Field label={t("Display name")}>
                <Input
                  value={displayName}
                  placeholder={t("Your display name")}
                  onChange={(event) => setDisplayName(event.target.value)}
                />
              </Field>
              <Field label={t("Email")}>
                <Input
                  type="email"
                  value={email}
                  placeholder="you@example.com"
                  onChange={(event) => setEmail(event.target.value)}
                />
              </Field>
            </div>

            <Field label={t("Current password")}>
              <Input
                type="password"
                autoComplete="current-password"
                value={currentPassword}
                placeholder={t("Required to confirm your identity")}
                onChange={(event) => setCurrentPassword(event.target.value)}
              />
            </Field>

            <div className="grid gap-4 sm:grid-cols-2">
              <Field label={t("New password")}>
                <Input
                  type="password"
                  autoComplete="new-password"
                  value={newPassword}
                  placeholder={t("Leave blank to keep the current password")}
                  onChange={(event) => setNewPassword(event.target.value)}
                />
                <p className="mt-1.5 text-xs text-muted-foreground">
                  {t("At least 10 characters when provided.")}
                </p>
              </Field>
              <Field label={t("Confirm new password")}>
                <Input
                  type="password"
                  autoComplete="new-password"
                  value={confirmNewPassword}
                  placeholder={t("Repeat the new password")}
                  onChange={(event) => setConfirmNewPassword(event.target.value)}
                />
              </Field>
            </div>

            <div className="flex flex-wrap items-center gap-3 border-t border-border/60 pt-4">
              <Button type="submit" disabled={accountSaving}>
                {accountSaving ? t("Saving…") : t("Save account")}
              </Button>
              {accountError ? (
                <p className="text-sm text-red-600 dark:text-red-400">{accountError}</p>
              ) : null}
              {accountSuccess ? (
                <p className="text-sm text-emerald-600 dark:text-emerald-400">{accountSuccess}</p>
              ) : null}
            </div>
          </form>
        </Card>
      ) : null}

      {tab === "security" ? (
        <Card className="p-5 sm:p-6">
          <div className="space-y-6">
            <div className="space-y-3">
              <div>
                <p className="text-sm font-medium text-foreground">{t("Session lifetime")}</p>
                <p className="mt-0.5 text-xs text-muted-foreground">
                  {t("How long a signed-in device stays valid before it must sign in again.")}
                </p>
              </div>
              <div className="flex flex-wrap items-center gap-3">
                <Select
                  value={String(sessionTtl)}
                  onValueChange={(value) => setSessionTtl(Number(value))}
                >
                  <SelectTrigger className="w-56">
                    <SelectValue />
                  </SelectTrigger>
                  <SelectContent>
                    {SESSION_TTL_OPTIONS.map((option) => (
                      <SelectItem key={option.value} value={option.value}>
                        {t(option.label)}
                      </SelectItem>
                    ))}
                  </SelectContent>
                </Select>
                <Button
                  type="button"
                  variant="outline"
                  onClick={handleSaveSessionTtl}
                  disabled={securitySaving}
                >
                  {securitySaving ? t("Saving…") : t("Save session lifetime")}
                </Button>
              </div>
            </div>

            <div className="flex flex-wrap items-center justify-between gap-3 border-t border-border/60 pt-4">
              <div>
                <p className="text-sm font-medium text-foreground">{t("Other device sessions")}</p>
                <p className="mt-0.5 text-xs text-muted-foreground">
                  {t("Terminate every other active session while keeping this one signed in.")}
                </p>
              </div>
              <Button
                type="button"
                variant="outline"
                onClick={requestRevokeOtherSessions}
                disabled={revoking}
              >
                {revoking ? t("Signing out…") : t("Sign out other devices")}
              </Button>
            </div>

            {securityError ? (
              <p className="text-sm text-red-600 dark:text-red-400">{securityError}</p>
            ) : null}
            {securitySuccess ? (
              <p className="text-sm text-emerald-600 dark:text-emerald-400">{securitySuccess}</p>
            ) : null}

            <div className="space-y-4 border-t border-border/60 pt-4">
              <div className="flex flex-wrap items-center justify-between gap-3">
                <div>
                  <p className="text-sm font-medium text-foreground">
                    {t("Two-factor authentication")}
                  </p>
                  <p className="mt-0.5 text-xs text-muted-foreground">
                    {t(
                      "Require a 6-digit authenticator code in addition to your password when signing in.",
                    )}
                  </p>
                </div>
                <Badge
                  variant="outline"
                  className={totpEnabled ? "badge-success" : undefined}
                >
                  {totpEnabled ? t("Enabled") : t("Not enabled")}
                </Badge>
              </div>

              {totpEnabled ? (
                <form onSubmit={handleDisableTotp} className="space-y-4">
                  <div className="grid gap-4 sm:grid-cols-2">
                    <Field label={t("Current password")}>
                      <Input
                        type="password"
                        autoComplete="current-password"
                        value={totpPassword}
                        onChange={(event) => setTotpPassword(event.target.value)}
                      />
                    </Field>
                    <Field label={t("6-digit code")}>
                      <Input
                        inputMode="numeric"
                        autoComplete="one-time-code"
                        maxLength={6}
                        value={totpCode}
                        placeholder="123456"
                        onChange={(event) => setTotpCode(event.target.value)}
                      />
                    </Field>
                  </div>
                  <div className="flex flex-wrap items-center gap-3">
                    <Button type="submit" variant="outline" disabled={totpBusy}>
                      {totpBusy ? t("Working…") : t("Disable two-factor authentication")}
                    </Button>
                    {totpError ? (
                      <p className="text-sm text-red-600 dark:text-red-400">{totpError}</p>
                    ) : null}
                    {totpSuccess ? (
                      <p className="text-sm text-emerald-600 dark:text-emerald-400">
                        {totpSuccess}
                      </p>
                    ) : null}
                  </div>
                </form>
              ) : totpSetup ? (
                <form onSubmit={handleEnableTotp} className="space-y-4">
                  <div className="space-y-3 rounded-lg border border-border/60 bg-muted/30 p-4">
                    <div>
                      <p className="text-[11px] font-medium uppercase tracking-wide text-muted-foreground">
                        {t("Secret key")}
                      </p>
                      <div className="mt-1 flex items-center gap-2">
                        <code className="min-w-0 flex-1 truncate rounded bg-background px-2 py-1.5 font-mono text-sm text-foreground">
                          {totpSetup.secret}
                        </code>
                        <Button
                          type="button"
                          variant="outline"
                          size="sm"
                          onClick={() => handleCopy(totpSetup.secret, "secret")}
                        >
                          {copiedField === "secret" ? t("Copied") : t("Copy")}
                        </Button>
                      </div>
                    </div>
                    <div>
                      <p className="text-[11px] font-medium uppercase tracking-wide text-muted-foreground">
                        {t("otpauth URL")}
                      </p>
                      <div className="mt-1 flex items-center gap-2">
                        <code className="min-w-0 flex-1 truncate rounded bg-background px-2 py-1.5 font-mono text-xs text-foreground">
                          {totpSetup.otpauthUrl}
                        </code>
                        <Button
                          type="button"
                          variant="outline"
                          size="sm"
                          onClick={() => handleCopy(totpSetup.otpauthUrl, "uri")}
                        >
                          {copiedField === "uri" ? t("Copied") : t("Copy")}
                        </Button>
                      </div>
                    </div>
                  </div>

                  <div className="grid gap-4 sm:grid-cols-2">
                    <Field label={t("Current password")}>
                      <Input
                        type="password"
                        autoComplete="current-password"
                        value={totpPassword}
                        onChange={(event) => setTotpPassword(event.target.value)}
                      />
                    </Field>
                    <Field label={t("6-digit code")}>
                      <Input
                        inputMode="numeric"
                        autoComplete="one-time-code"
                        maxLength={6}
                        value={totpCode}
                        placeholder="123456"
                        onChange={(event) => setTotpCode(event.target.value)}
                      />
                    </Field>
                  </div>

                  <div className="flex flex-wrap items-center gap-3">
                    <Button type="submit" disabled={totpBusy}>
                      {totpBusy ? t("Verifying…") : t("Verify and enable two-factor")}
                    </Button>
                    <Button
                      type="button"
                      variant="ghost"
                      onClick={() => {
                        setTotpSetup(null);
                        setTotpPassword("");
                        setTotpCode("");
                        setTotpError(null);
                      }}
                      disabled={totpBusy}
                    >
                      {t("Cancel")}
                    </Button>
                    {totpError ? (
                      <p className="text-sm text-red-600 dark:text-red-400">{totpError}</p>
                    ) : null}
                    {totpSuccess ? (
                      <p className="text-sm text-emerald-600 dark:text-emerald-400">
                        {totpSuccess}
                      </p>
                    ) : null}
                  </div>
                </form>
              ) : (
                <div className="space-y-2">
                  <Button
                    type="button"
                    variant="outline"
                    onClick={handleSetupTotp}
                    disabled={totpSetupLoading}
                  >
                    {totpSetupLoading ? t("Generating…") : t("Generate setup key")}
                  </Button>
                  <p className="text-xs text-muted-foreground">
                    {t(
                      "You will add the key to an authenticator app such as 1Password, Authy or Google Authenticator.",
                    )}
                  </p>
                  {totpError ? (
                    <p className="text-sm text-red-600 dark:text-red-400">{totpError}</p>
                  ) : null}
                  {totpSuccess ? (
                    <p className="text-sm text-emerald-600 dark:text-emerald-400">{totpSuccess}</p>
                  ) : null}
                </div>
              )}
            </div>

            <div className="space-y-4 border-t border-border/60 pt-4">
              <div className="flex flex-wrap items-center justify-between gap-3">
                <div>
                  <p className="text-sm font-medium text-foreground">
                    {t("Master access key login")}
                  </p>
                  <p className="mt-0.5 text-xs text-muted-foreground">
                    {t("Allow signing in to the console with a single high-entropy secret key instead of email and password.")}
                  </p>
                </div>
                <Badge
                  variant="outline"
                  className={loginKeyEnabled ? "badge-success" : undefined}
                >
                  {loginKeyEnabled ? t("Enabled") : t("Not enabled")}
                </Badge>
              </div>

              {generatedLoginKey ? (
                <div className="rounded-lg border border-border/70 bg-muted/25 p-3">
                  <p className="text-[11px] font-medium uppercase tracking-wide text-muted-foreground">
                    {t("One-time access key")}
                  </p>
                  <div className="mt-1.5 flex items-center gap-2">
                    <code className="min-w-0 flex-1 truncate rounded bg-background px-2.5 py-1.5 font-mono text-xs text-foreground">
                      {generatedLoginKey}
                    </code>
                    <Button
                      type="button"
                      variant="outline"
                      size="sm"
                      onClick={() => handleCopy(generatedLoginKey, "loginKey")}
                    >
                      {copiedField === "loginKey" ? t("Copied") : t("Copy")}
                    </Button>
                  </div>
                </div>
              ) : null}

              <form onSubmit={handleRotateLoginKey} className="space-y-3">
                <div className="max-w-sm">
                  <Field label={t("Current password")}>
                    <Input
                      type="password"
                      autoComplete="current-password"
                      value={loginKeyPassword}
                      onChange={(event) => setLoginKeyPassword(event.target.value)}
                      placeholder={t("Verify password to change access key")}
                    />
                  </Field>
                </div>
                <div className="flex flex-wrap items-center gap-2.5">
                  <Button type="submit" variant="outline" disabled={loginKeyBusy}>
                    {loginKeyBusy
                      ? t("Saving…")
                      : loginKeyEnabled
                        ? t("Rotate access key")
                        : t("Generate access key")}
                  </Button>
                  {loginKeyEnabled ? (
                    <Button
                      type="button"
                      variant="destructive"
                      disabled={loginKeyBusy}
                      onClick={() => void handleDisableLoginKey()}
                    >
                      {t("Disable access key login")}
                    </Button>
                  ) : null}
                </div>
                {loginKeyError ? (
                  <p className="text-sm text-red-600 dark:text-red-400">{loginKeyError}</p>
                ) : null}
                {loginKeySuccess ? (
                  <p className="text-sm text-emerald-600 dark:text-emerald-400">{loginKeySuccess}</p>
                ) : null}
              </form>
            </div>
          </div>
        </Card>
      ) : null}

      {tab === "backup" ? (
        <Card className="p-5 sm:p-6">
          <div className="space-y-6">
            <div className="space-y-3">
              <div>
                <p className="text-sm font-medium text-foreground">{t("Export configuration backup")}</p>
                <p className="mt-0.5 text-xs text-muted-foreground">
                  {t(
                    "Download a JSON file with branding, sources, hosts, tag rules, detection targets, routing and templates. Nodes, credentials, pools, chains, shares and API tokens are not included.",
                  )}
                </p>
                <p className="mt-1 text-xs text-status-warning">
                  {t(
                    "The file includes source URLs and headers, which may contain subscription secrets. Store it securely.",
                  )}
                </p>
              </div>
              <Button type="button" onClick={handleExportBackup} disabled={exporting}>
                {exporting ? t("Exporting…") : t("Download backup")}
              </Button>

              {exportCounts ? (
                <div className="grid grid-cols-2 gap-2 sm:grid-cols-4">
                  <StatTile label={t("Sources")} value={exportCounts.sources} />
                  <StatTile label={t("Rule sets")} value={exportCounts.ruleSets} />
                  <StatTile label={t("Routing rules")} value={exportCounts.routingRules} />
                  <StatTile label={t("Templates")} value={exportCounts.templates} />
                  <StatTile label={t("Hosts")} value={exportCounts.hosts} />
                  <StatTile label={t("Detection targets")} value={exportCounts.detectionTargets} />
                  <StatTile label={t("Tag rules")} value={exportCounts.tagRules} />
                </div>
              ) : null}
            </div>

            <div className="space-y-3 border-t border-border/60 pt-4">
              <div>
                <p className="text-sm font-medium text-foreground">{t("Restore configuration backup")}</p>
                <p className="mt-0.5 text-xs text-muted-foreground">
                  {t("Choose a previously exported .json file, then pick the sections to restore. Existing items with the same name are updated; items with the same identity are skipped.")}
                </p>
              </div>

              <div className="flex flex-wrap items-center gap-2">
                <input
                  ref={backupFileRef}
                  type="file"
                  accept="application/json,.json"
                  className="hidden"
                  onChange={handleBackupFileChange}
                />
                <Button
                  type="button"
                  variant="outline"
                  onClick={() => backupFileRef.current?.click()}
                >
                  {t("Choose backup file")}
                </Button>
                {backupFileName ? (
                  <span className="truncate text-xs text-muted-foreground">{backupFileName}</span>
                ) : null}
              </div>

              {backupCounts ? (
                <>
                  <div className="grid grid-cols-2 gap-2 sm:grid-cols-4">
                    <StatTile label={t("Sources")} value={backupCounts.sources} />
                    <StatTile label={t("Rule sets")} value={backupCounts.ruleSets} />
                    <StatTile label={t("Routing rules")} value={backupCounts.routingRules} />
                    <StatTile label={t("Templates")} value={backupCounts.templates} />
                    <StatTile label={t("Hosts")} value={backupCounts.hosts} />
                    <StatTile label={t("Detection targets")} value={backupCounts.detectionTargets} />
                    <StatTile label={t("Tag rules")} value={backupCounts.tagRules} />
                  </div>

                  <div className="grid gap-2 sm:grid-cols-2">
                    {RESTORE_SCOPES.map((item) => (
                      <label
                        key={item.key}
                        className="flex cursor-pointer items-start gap-2 rounded-lg border border-border/60 px-3 py-2.5 text-sm"
                      >
                        <Checkbox
                          checked={restoreScopes[item.key]}
                          onCheckedChange={(value) => toggleScope(item.key, value === true)}
                          className="mt-0.5"
                        />
                        <span className="text-foreground">{t(item.label)}</span>
                      </label>
                    ))}
                  </div>

                  <div className="flex flex-wrap items-center gap-3">
                    <Button type="button" onClick={requestRestore} disabled={restoring}>
                      {restoring ? t("Restoring…") : t("Restore selected configuration")}
                    </Button>
                    {restoreStats ? (
                      <p className="text-sm text-muted-foreground">
                        {t("Imported")}: {restoreStats.imported} · {t("Updated")}:{" "}
                        {restoreStats.updated} · {t("Skipped")}: {restoreStats.skipped}
                        {restoreStats.failed ? ` · ${t("Failed")}: ${restoreStats.failed}` : ""}
                      </p>
                    ) : null}
                  </div>
                  {restoreStats?.errors?.length ? (
                    <ul className="space-y-1 rounded-lg border border-destructive/30 bg-destructive/5 p-3 text-xs text-destructive">
                      {restoreStats.errors.map((item, index) => (
                        <li key={index} className="break-words">{item}</li>
                      ))}
                    </ul>
                  ) : null}
                </>
              ) : (
                <p className="text-xs text-muted-foreground">
                  {t("No backup file selected yet.")}
                </p>
              )}

              {backupError ? (
                <p className="text-sm text-red-600 dark:text-red-400">{backupError}</p>
              ) : null}
              {backupSuccess ? (
                <p className="text-sm text-emerald-600 dark:text-emerald-400">{backupSuccess}</p>
              ) : null}
            </div>
          </div>
        </Card>
      ) : null}

      <ConfirmDialog
        request={confirmRequest}
        onOpenChange={(open) => {
          if (!open) setConfirmRequest(null);
        }}
      />
    </div>
  );
}
