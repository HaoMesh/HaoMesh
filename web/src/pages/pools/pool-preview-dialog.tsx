import { useEffect, useState } from "react"
import { Activity, Check, Copy, Eye, EyeOff, KeyRound, Network, Server, type LucideIcon } from "lucide-react"

import { Button } from "@/components/ui/button"
import {
  Dialog,
  DialogContent,
  DialogDescription,
  DialogFooter,
  DialogHeader,
  DialogTitle,
} from "@/components/ui/dialog"
import { Field } from "@/components/ui/field"
import { IconTooltip } from "@/components/ui/icon-tooltip"
import { Input } from "@/components/ui/input"
import { Skeleton } from "@/components/ui/skeleton"
import { t } from "@/lib/i18n"
import { copyToClipboard } from "@/lib/clipboard"
import { previewPool, type Pool, type PoolPreview } from "@/lib/api"
import { clientConnectHost, formatListen, strategyLabel } from "@/pages/pools/pool-format"

export function PoolPreviewDialog({
  pool,
  onClose,
}: {
  pool: Pool | null;
  onClose: () => void;
}) {
  const [preview, setPreview] = useState<PoolPreview | null>(null);
  const [loading, setLoading] = useState(false);
  const [error, setError] = useState<string | null>(null);
  const [copiedField, setCopiedField] = useState<
    "username" | "password" | "config" | "socks5_auth" | "http_auth" | "export_env" | null
  >(null);
  const [revealed, setRevealed] = useState({
    username: false,
    password: false,
  });
  const [showRuntimeConfig, setShowRuntimeConfig] = useState(false);

  useEffect(() => {
    if (!pool) return;
    let active = true;
    queueMicrotask(() => {
      if (!active) return;
      setLoading(true);
      setError(null);
      setPreview(null);
      setCopiedField(null);
      setRevealed({ username: false, password: false });
      previewPool(pool.id)
        .then((data) => {
          if (active) setPreview(data);
        })
        .catch((err: unknown) => {
          if (active)
            setError(
              err instanceof Error ? err.message : t("Failed to render preview"),
            );
        })
        .finally(() => {
          if (active) setLoading(false);
        });
    });
    return () => {
      active = false;
    };
  }, [pool]);

  useEffect(() => {
    if (!revealed.username && !revealed.password) return;
    const timer = window.setTimeout(() => {
      setRevealed({ username: false, password: false });
    }, 30_000);
    return () => window.clearTimeout(timer);
  }, [revealed]);

  const toggleReveal = (field: "username" | "password") => {
    setRevealed((current) => ({ ...current, [field]: !current[field] }));
  };

  const handleCopy = async (
    field: "username" | "password" | "config" | "socks5_auth" | "http_auth" | "export_env",
    value: string,
  ) => {
    if (!value) return;
    try {
      await copyToClipboard(value);
      setCopiedField(field);
      if (field === "username" || field === "password") {
        setRevealed((current) => ({ ...current, [field]: false }));
      }
      window.setTimeout(() => {
        setCopiedField((current) => (current === field ? null : current));
      }, 1800);
    } catch {
      setError(t("Could not copy to the clipboard."));
    }
  };

  return (
    <Dialog
      open={Boolean(pool)}
      onOpenChange={(open) => (!open ? onClose() : undefined)}
    >
      <DialogContent>
        <DialogHeader>
          <DialogTitle className="truncate">{t("Preview · {name}", { name: pool?.name ?? "" })}</DialogTitle>
          <DialogDescription>
            {t("Gateway config rendered on demand from this pool's current selection and trust floor.")}
          </DialogDescription>
        </DialogHeader>
        <div className="space-y-4 py-4">
          <div className="flex items-start gap-2 rounded-md border badge-warning px-3 py-2 text-xs text-status-warning">
            <KeyRound className="mt-0.5 size-4 shrink-0" />
            <span>
              <span className="font-semibold">{t("Contains gateway credentials.")}</span>{" "}
              {t("The username and password below grant access to this pool's listener. Treat the preview as a secret and do not share it.")}
            </span>
          </div>

          {loading ? (
            <div className="space-y-2 py-2" aria-busy="true">
              <span role="status" className="sr-only">
                {t("Loading pool preview")}
              </span>
              {Array.from({ length: 8 }).map((_, index) => (
                <Skeleton key={index} className="h-3 w-full" />
              ))}
            </div>
          ) : error && !preview ? (
            <p role="alert" className="py-6 text-sm text-destructive">
              {error}
            </p>
          ) : preview ? (
            <>
              <div className="grid gap-3 sm:grid-cols-3">
                <PreviewStat
                  icon={Network}
                  label={t("Nodes")}
                  value={preview.nodeCount.toLocaleString()}
                />
                <PreviewStat
                  icon={Activity}
                  label={t("Strategy")}
                  value={strategyLabel(preview.strategy)}
                />
                <PreviewStat
                  icon={Server}
                  label={t("Listener")}
                  value={formatListen(preview.listenAddr, preview.listenPort)}
                />
              </div>

              <div className="grid gap-3 sm:grid-cols-2">
                <Field label={t("Username")} htmlFor="pool-preview-username">
                  <div className="flex gap-2">
                    <Input
                      id="pool-preview-username"
                      readOnly
                      type={revealed.username ? "text" : "password"}
                      autoComplete="off"
                      value={preview.username}
                      className="font-mono text-xs"
                      onFocus={(event) => event.currentTarget.select()}
                    />
                    <IconTooltip
                      label={
                        revealed.username
                          ? t("Hide gateway username")
                          : t("Show gateway username")
                      }
                    >
                      <Button
                        type="button"
                        variant="outline"
                        size="icon"
                        onClick={() => toggleReveal("username")}
                        aria-label={
                          revealed.username
                            ? t("Hide gateway username")
                            : t("Show gateway username")
                        }
                        aria-pressed={revealed.username}
                      >
                        {revealed.username ? (
                          <EyeOff className="size-4" />
                        ) : (
                          <Eye className="size-4" />
                        )}
                      </Button>
                    </IconTooltip>
                    <IconTooltip label={t("Copy gateway username")}>
                      <Button
                        type="button"
                        variant="outline"
                        size="icon"
                        onClick={() =>
                          void handleCopy("username", preview.username)
                        }
                        aria-label={t("Copy gateway username")}
                      >
                        {copiedField === "username" ? (
                          <Check className="size-4" />
                        ) : (
                          <Copy className="size-4" />
                        )}
                      </Button>
                    </IconTooltip>
                  </div>
                </Field>
                <Field label={t("Password")} htmlFor="pool-preview-password">
                  <div className="flex gap-2">
                    <Input
                      id="pool-preview-password"
                      readOnly
                      type={revealed.password ? "text" : "password"}
                      autoComplete="off"
                      value={preview.password}
                      className="font-mono text-xs"
                      onFocus={(event) => event.currentTarget.select()}
                    />
                    <IconTooltip
                      label={
                        revealed.password
                          ? t("Hide gateway password")
                          : t("Show gateway password")
                      }
                    >
                      <Button
                        type="button"
                        variant="outline"
                        size="icon"
                        onClick={() => toggleReveal("password")}
                        aria-label={
                          revealed.password
                            ? t("Hide gateway password")
                            : t("Show gateway password")
                        }
                        aria-pressed={revealed.password}
                      >
                        {revealed.password ? (
                          <EyeOff className="size-4" />
                        ) : (
                          <Eye className="size-4" />
                        )}
                      </Button>
                    </IconTooltip>
                    <IconTooltip label={t("Copy gateway password")}>
                      <Button
                        type="button"
                        variant="outline"
                        size="icon"
                        onClick={() =>
                          void handleCopy("password", preview.password)
                        }
                        aria-label={t("Copy gateway password")}
                      >
                        {copiedField === "password" ? (
                          <Check className="size-4" />
                        ) : (
                          <Copy className="size-4" />
                        )}
                      </Button>
                    </IconTooltip>
                  </div>
                </Field>
              </div>
              <div className="space-y-2 rounded-lg border border-border/70 bg-muted/20 p-3">
                <p className="text-xs font-medium text-foreground">
                  {t("One-click copy of the proxy URL including credentials")}
                </p>
                <div className="flex flex-wrap gap-2">
                  <Button
                    type="button"
                    variant="outline"
                    size="sm"
                    className="font-mono text-xs"
                    onClick={() =>
                      void handleCopy(
                        "socks5_auth",
                        `socks5://${preview.username}:${preview.password}@${clientConnectHost(preview.listenAddr)}:${preview.listenPort}`
                      )
                    }
                  >
                    {copiedField === "socks5_auth" ? (
                      <Check className="mr-1.5 size-3.5 text-status-success" />
                    ) : (
                      <Copy className="mr-1.5 size-3.5" />
                    )}
                    {copiedField === "socks5_auth"
                    ? t("Copied SOCKS5 URL")
                    : t("Copy full SOCKS5 URL")}
                  </Button>
                  <Button
                    type="button"
                    variant="outline"
                    size="sm"
                    className="font-mono text-xs"
                    onClick={() =>
                      void handleCopy(
                        "http_auth",
                        `http://${preview.username}:${preview.password}@${clientConnectHost(preview.listenAddr)}:${preview.listenPort}`
                      )
                    }
                  >
                    {copiedField === "http_auth" ? (
                      <Check className="mr-1.5 size-3.5 text-status-success" />
                    ) : (
                      <Copy className="mr-1.5 size-3.5" />
                    )}
                    {copiedField === "http_auth"
                    ? t("Copied HTTP URL")
                    : t("Copy full HTTP URL")}
                  </Button>
                  <Button
                    type="button"
                    variant="outline"
                    size="sm"
                    className="font-mono text-xs"
                    onClick={() =>
                      void handleCopy(
                        "export_env",
                        `export http_proxy=http://${preview.username}:${preview.password}@${clientConnectHost(preview.listenAddr)}:${preview.listenPort} https_proxy=http://${preview.username}:${preview.password}@${clientConnectHost(preview.listenAddr)}:${preview.listenPort}`
                      )
                    }
                  >
                    {copiedField === "export_env" ? (
                      <Check className="mr-1.5 size-3.5 text-status-success" />
                    ) : (
                      <Copy className="mr-1.5 size-3.5" />
                    )}
                    {copiedField === "export_env"
                    ? t("Copied terminal command")
                    : t("Copy terminal export command")}
                  </Button>
                </div>
              </div>
              <p className="text-xs text-muted-foreground">
                {t("Credentials are masked by default, hide again 30 seconds after you reveal them, and re-mask after copying.")}
              </p>

              <div className="space-y-2 rounded-lg border border-border/70 bg-muted/15 p-3">
                <div className="flex flex-wrap items-center justify-between gap-2">
                  <div className="space-y-0.5">
                    <p className="text-xs font-medium text-foreground">
                      {t("Gateway daemon runtime config (Mihomo)")}
                    </p>
                    <p className="text-[11px] text-muted-foreground">
                      {t("Executed internally by the local proxy-pool gateway process — not a client subscription.")}
                    </p>
                  </div>
                  <div className="flex items-center gap-1.5">
                    <Button
                      type="button"
                      variant="outline"
                      size="xs"
                      onClick={() => void handleCopy("config", preview?.content ?? "")}
                      disabled={loading || !preview?.content}
                    >
                      {copiedField === "config" ? (
                        <Check className="size-3.5" />
                      ) : (
                        <Copy className="size-3.5" />
                      )}
                      {copiedField === "config" ? t("Copied") : t("Copy config")}
                    </Button>
                    <Button
                      type="button"
                      variant="ghost"
                      size="xs"
                      onClick={() => setShowRuntimeConfig((cur) => !cur)}
                    >
                      {showRuntimeConfig ? t("Hide YAML") : t("Inspect YAML")}
                    </Button>
                  </div>
                </div>

                {showRuntimeConfig ? (
                  <>
                    <div className="max-h-[40vh] min-h-32 overflow-auto rounded-md border bg-background/80">
                      <pre className="whitespace-pre p-3 font-mono text-xs leading-relaxed">
                        {preview.content || t("(empty config)")}
                      </pre>
                    </div>
                    <p className="text-[11px] text-muted-foreground">
                      {preview.content
                        ? t("{count} characters", { count: preview.content.length.toLocaleString() })
                        : "—"}
                      {error ? ` · ${error}` : ""}
                    </p>
                  </>
                ) : null}
              </div>
            </>
          ) : null}
        </div>
        <DialogFooter>
          <Button variant="outline" onClick={onClose}>{t("Close")}</Button>
        </DialogFooter>
      </DialogContent>
    </Dialog>
  );
}

export function PreviewStat({
  icon: Icon,
  label,
  value,
}: {
  icon: LucideIcon;
  label: string;
  value: string;
}) {
  return (
    <div className="flex items-center gap-3 rounded-lg border bg-card/60 px-3 py-2">
      <div className="flex size-8 items-center justify-center rounded-md bg-muted text-muted-foreground">
        <Icon className="size-4" />
      </div>
      <div className="min-w-0">
        <p className="text-xs  text-muted-foreground">
          {label}
        </p>
        <p className="truncate text-sm font-medium">{value}</p>
      </div>
    </div>
  );
}
