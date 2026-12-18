import { useEffect, useState, type FormEvent } from "react"
import { Loader2, Settings2 } from "lucide-react"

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
import { Input } from "@/components/ui/input"
import { t } from "@/lib/i18n"
import { updatePoolLimits, type Pool } from "@/lib/api"
import { errorMessage, formatQuota, formatRate } from "@/pages/pools/pool-format"

export function PoolLimitsDialog({
  pool,
  onClose,
  onSaved,
}: {
  pool: Pool | null;
  onClose: () => void;
  onSaved: () => void;
}) {
  const [quotaGiB, setQuotaGiB] = useState("");
  const [rateMbps, setRateMbps] = useState("");
  const [saving, setSaving] = useState(false);
  const [error, setError] = useState<string | null>(null);

  useEffect(() => {
    if (!pool) return;
    let active = true;
    queueMicrotask(() => {
      if (!active) return;
      setQuotaGiB(
        pool.dailyQuotaBytes > 0 ? String(pool.dailyQuotaBytes / 1024 ** 3) : "",
      );
      setRateMbps(
        pool.rateLimitBps > 0 ? String((pool.rateLimitBps * 8) / 1_000_000) : "",
      );
      setSaving(false);
      setError(null);
    });
    return () => {
      active = false;
    };
  }, [pool]);

  const quota = quotaGiB.trim() ? Number(quotaGiB) : 0;
  const rate = rateMbps.trim() ? Number(rateMbps) : 0;
  const quotaValid = !quotaGiB.trim() || (Number.isFinite(quota) && quota >= 0);
  const rateValid = !rateMbps.trim() || (Number.isFinite(rate) && rate >= 0);
  const canSubmit = Boolean(pool) && quotaValid && rateValid && !saving;

  const submit = async (event: FormEvent) => {
    event.preventDefault();
    if (!pool || !canSubmit) return;
    setSaving(true);
    setError(null);
    try {
      await updatePoolLimits(pool.id, {
        dailyQuotaBytes: quota > 0 ? Math.round(quota * 1024 ** 3) : 0,
        rateLimitBps: rate > 0 ? Math.round((rate * 1_000_000) / 8) : 0,
      });
      onSaved();
    } catch (err) {
      setError(errorMessage(err, t("Failed to update pool limits")));
    } finally {
      setSaving(false);
    }
  };

  return (
    <Dialog
      open={Boolean(pool)}
      onOpenChange={(open) => (!open ? onClose() : undefined)}
    >
      <DialogContent>
        <form onSubmit={(event) => void submit(event)}>
          <DialogHeader>
            <DialogTitle className="truncate">
              {t("Limits · {name}", { name: pool?.name ?? "" })}
            </DialogTitle>
            <DialogDescription>
              {t("Daily quota and approximate rate limit apply per inbound credential. Leave empty or use 0 for unlimited.")}
            </DialogDescription>
          </DialogHeader>
          <div className="grid gap-4 py-5">
            <Field label={t("Daily quota (GiB)")} htmlFor="pool-limits-quota">
              <Input
                id="pool-limits-quota"
                type="number"
                min={0}
                step="0.01"
                inputMode="decimal"
                value={quotaGiB}
                onChange={(event) => setQuotaGiB(event.target.value)}
                placeholder={t("Unlimited")}
                aria-invalid={!quotaValid}
              />
            </Field>
            <Field label={t("Rate limit (Mbps)")} htmlFor="pool-limits-rate">
              <Input
                id="pool-limits-rate"
                type="number"
                min={0}
                step="0.01"
                inputMode="decimal"
                value={rateMbps}
                onChange={(event) => setRateMbps(event.target.value)}
                placeholder={t("Unlimited")}
                aria-invalid={!rateValid}
              />
            </Field>
            <p className="text-xs text-muted-foreground">
              {t("Current: {current}. The gateway daemon reads new limits on its next poll; existing connections may keep running until the next quota/rate check.", { current: pool ? `${formatQuota(pool.dailyQuotaBytes)} / ${formatRate(pool.rateLimitBps)}` : "—" })}
            </p>
            {error ? (
              <p role="alert" className="text-sm text-destructive">
                {error}
              </p>
            ) : null}
          </div>
          <DialogFooter>
            <Button type="button" variant="outline" onClick={onClose}>{t("Cancel")}</Button>
            <Button type="submit" disabled={!canSubmit} aria-busy={saving}>
              {saving ? (
                <Loader2 className="size-4 animate-spin" />
              ) : (
                <Settings2 className="size-4" />
              )}
              Save limits
            </Button>
          </DialogFooter>
        </form>
      </DialogContent>
    </Dialog>
  );
}
