import { useEffect, useState, type FormEvent } from "react"
import { AlertTriangle, Loader2, Plus } from "lucide-react"

import { Button } from "@/components/ui/button"
import { Checkbox } from "@/components/ui/checkbox"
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
import { Select, SelectContent, SelectItem, SelectTrigger, SelectValue } from "@/components/ui/select"
import { t } from "@/lib/i18n"
import { cn } from "@/lib/utils"
import { createPool, type CreatePoolInput, type PoolLBStrategy, type PoolStrategy, type RouteRuleSet, type SavedQuery, type TrustClass } from "@/lib/api"
import { DEFAULT_RULE_SET, LB_STRATEGY_OPTIONS, MANUAL_QUERY, STRATEGY_OPTIONS, TRUST_OPTIONS } from "@/pages/pools/pool-format"
import { PoolMemberSelector } from "@/pages/pools/pool-member-selector"

export function CreatePoolDialog({
  open,
  initialExpression = "",
  onOpenChange,
  ruleSets,
  savedQueries,
  onCreated,
}: {
  open: boolean;
  initialExpression?: string;
  onOpenChange: (open: boolean) => void;
  ruleSets: RouteRuleSet[];
  savedQueries: SavedQuery[];
  onCreated: () => void;
}) {
  const [name, setName] = useState("");
  const [savedId, setSavedId] = useState(MANUAL_QUERY);
  const [expression, setExpression] = useState(initialExpression);
  const [strategy, setStrategy] = useState<PoolStrategy>("url-test");
  const [lbStrategy, setLbStrategy] = useState<PoolLBStrategy>("sticky-sessions");
  const [routeRuleSetId, setRouteRuleSetId] = useState<string>(DEFAULT_RULE_SET);
  const [minTrust, setMinTrust] = useState<TrustClass>("T4");
  const [dailyQuota, setDailyQuota] = useState("");
  const [rateLimit, setRateLimit] = useState("");
  const [listenAddr, setListenAddr] = useState("0.0.0.0");
  const [listenPort, setListenPort] = useState("7890");
  const [username, setUsername] = useState("");
  const [password, setPassword] = useState("");
  const [enabled, setEnabled] = useState(true);
  const [saving, setSaving] = useState(false);
  const [error, setError] = useState<string | null>(null);

  useEffect(() => {
    if (!open || !initialExpression) return;
    let active = true;
    queueMicrotask(() => {
      if (!active) return;
      setSavedId(MANUAL_QUERY);
      setExpression(initialExpression);
    });
    return () => {
      active = false;
    };
  }, [open, initialExpression]);

  const reset = () => {
    setName("");
    setSavedId(MANUAL_QUERY);
    setExpression("");
    setStrategy("url-test");
    setLbStrategy("sticky-sessions");
    setRouteRuleSetId(DEFAULT_RULE_SET);
    setMinTrust("T4");
    setDailyQuota("");
    setRateLimit("");
    setListenAddr("0.0.0.0");
    setListenPort("7890");
    setUsername("");
    setPassword("");
    setEnabled(true);
    setSaving(false);
    setError(null);
  };

  const handleOpenChange = (next: boolean) => {
    if (!next) reset();
    onOpenChange(next);
  };

  const port = Number.parseInt(listenPort, 10);
  const portValid = Number.isFinite(port) && port >= 1 && port <= 65535;
  const quotaGiB = dailyQuota.trim() ? Number(dailyQuota) : 0;
  const quotaValid =
    !dailyQuota.trim() || (Number.isFinite(quotaGiB) && quotaGiB >= 0);
  const rateMbps = rateLimit.trim() ? Number(rateLimit) : 0;
  const rateValid =
    !rateLimit.trim() || (Number.isFinite(rateMbps) && rateMbps >= 0);
  const dailyQuotaBytes =
    quotaValid && quotaGiB > 0 ? Math.round(quotaGiB * 1024 ** 3) : 0;
  const rateLimitBps =
    rateValid && rateMbps > 0 ? Math.round((rateMbps * 1_000_000) / 8) : 0;
  const queryValid = savedId !== MANUAL_QUERY || expression.trim().length > 0;
  const canSubmit =
    Boolean(name.trim()) &&
    portValid &&
    quotaValid &&
    rateValid &&
    queryValid;

  const handleSubmit = async (event: FormEvent) => {
    event.preventDefault();
    if (!canSubmit) return;
    setSaving(true);
    setError(null);

    const input: CreatePoolInput = {
      name: name.trim(),
      strategy,
      minTrustClass: minTrust,
      listenPort: port,
      dailyQuotaBytes,
      rateLimitBps,
      enabled,
    };
    if (strategy === "load-balance") input.lbStrategy = lbStrategy;
    if (routeRuleSetId !== DEFAULT_RULE_SET) input.routeRuleSetId = routeRuleSetId;
    if (savedId !== MANUAL_QUERY) {
      input.savedQueryId = savedId;
    } else if (expression.trim()) {
      input.expression = expression.trim();
    }
    if (listenAddr.trim()) {
      input.listenAddr = listenAddr.trim();
    }
    if (username.trim()) {
      input.username = username.trim();
    }
    if (password.trim()) {
      input.password = password.trim();
    }

    try {
      await createPool(input);
      reset();
      onCreated();
    } catch (err) {
      setError(err instanceof Error ? err.message : t("Failed to create pool"));
    } finally {
      setSaving(false);
    }
  };

  return (
    <Dialog open={open} onOpenChange={handleOpenChange}>
      <DialogContent>
        <form onSubmit={(event) => void handleSubmit(event)}>
          <DialogHeader>
            <DialogTitle>{t("New pool")}</DialogTitle>
            <DialogDescription>
              {t("Exposes a credentialed gateway listener on the chosen port.")}
            </DialogDescription>
          </DialogHeader>
          <div className="grid gap-4 py-5">
            <Field label={t("Name")} htmlFor="pool-name">
              <Input
                id="pool-name"
                value={name}
                onChange={(event) => setName(event.target.value)}
                placeholder="Family gateway"
                autoFocus
              />
            </Field>
            <PoolMemberSelector
              idPrefix="pool-create"
              open={open}
              expression={expression}
              onExpressionChange={setExpression}
              savedQueries={savedQueries}
              savedQueryId={savedId}
              onSelectSavedQuery={(saved) => setSavedId(saved ? saved.id : MANUAL_QUERY)}
              queryHint={t("Supported: src:<uuid>, proto:, vis:, trust:, tier:, enabled:, flag:blocked, tag:value, and id:<uuid>.")}
            />
            <div className="grid gap-4 sm:grid-cols-2">
              <Field label={t("Strategy")} htmlFor="pool-strategy">
                <Select
                  value={strategy}
                  onValueChange={(value) => setStrategy(value as PoolStrategy)}
                >
                  <SelectTrigger id="pool-strategy" className="w-full">
                    <SelectValue />
                  </SelectTrigger>
                  <SelectContent>
                    {STRATEGY_OPTIONS.map((option) => (
                      <SelectItem key={option.value} value={option.value}>
                        {t(option.label)}
                      </SelectItem>
                    ))}
                  </SelectContent>
                </Select>
              </Field>
              {strategy === "load-balance" ? (
                <Field label={t("Sticky / LB algorithm")} htmlFor="pool-lb-strategy">
                  <Select
                    value={lbStrategy || "sticky-sessions"}
                    onValueChange={(value) => setLbStrategy(value as PoolLBStrategy)}
                  >
                    <SelectTrigger id="pool-lb-strategy" className="w-full">
                      <SelectValue />
                    </SelectTrigger>
                    <SelectContent>
                      {LB_STRATEGY_OPTIONS.map((option) => (
                        <SelectItem key={option.value} value={option.value}>
                          {t(option.label)}
                        </SelectItem>
                      ))}
                    </SelectContent>
                  </Select>
                </Field>
              ) : null}
              <Field label={t("Bound route rule set")} htmlFor="pool-rule-set">
                <Select value={routeRuleSetId} onValueChange={setRouteRuleSetId}>
                  <SelectTrigger id="pool-rule-set" className="w-full">
                    <SelectValue />
                  </SelectTrigger>
                  <SelectContent>
                    <SelectItem value={DEFAULT_RULE_SET}>
                      {t("Follow default rule set")}
                    </SelectItem>
                    {ruleSets.map((rs) => (
                      <SelectItem key={rs.id} value={rs.id}>
                        {rs.isDefault ? `${rs.name} · ${t("Default")}` : rs.name}
                      </SelectItem>
                    ))}
                  </SelectContent>
                </Select>
              </Field>
              <Field label={t("Minimum trust")} htmlFor="pool-min-trust">
                <Select
                  value={minTrust}
                  onValueChange={(value) => setMinTrust(value as TrustClass)}
                >
                  <SelectTrigger
                    id="pool-min-trust"
                    className="w-full"
                    aria-describedby="pool-min-trust-hint"
                  >
                    <SelectValue />
                  </SelectTrigger>
                  <SelectContent>
                    {TRUST_OPTIONS.map((value) => (
                      <SelectItem key={value} value={value}>
                        {value}
                      </SelectItem>
                    ))}
                  </SelectContent>
                </Select>
                <p
                  id="pool-min-trust-hint"
                  className="text-[11px] text-muted-foreground"
                >
                  {t("T0 strictest · T4 accepts all tiers")}
                </p>
              </Field>
              <Field label={t("Listen port")} htmlFor="pool-listen-port">
                <Input
                  id="pool-listen-port"
                  type="number"
                  min={1}
                  max={65535}
                  inputMode="numeric"
                  value={listenPort}
                  onChange={(event) => setListenPort(event.target.value)}
                  aria-invalid={listenPort.trim().length > 0 && !portValid}
                />
              </Field>
            </div>
            <Field label={t("Listen address")} htmlFor="pool-listen-addr">
              <Input
                id="pool-listen-addr"
                value={listenAddr}
                onChange={(event) => setListenAddr(event.target.value)}
                placeholder="0.0.0.0"
                className="font-mono text-sm"
              />
            </Field>
            <div className="grid gap-4 sm:grid-cols-2">
              <Field label={t("Proxy auth username (optional)")} htmlFor="pool-username">
                <Input
                  id="pool-username"
                  value={username}
                  onChange={(event) => setUsername(event.target.value)}
                  placeholder={t("Leave blank to generate automatically")}
                  className="font-mono text-sm"
                />
              </Field>
              <Field label={t("Proxy auth password (optional)")} htmlFor="pool-password">
                <Input
                  id="pool-password"
                  type="text"
                  value={password}
                  onChange={(event) => setPassword(event.target.value)}
                  placeholder={t("Leave blank to generate automatically")}
                  className="font-mono text-sm"
                />
              </Field>
            </div>
            <div className="grid gap-4 sm:grid-cols-2">
              <Field label={t("Daily quota (GiB)")} htmlFor="pool-daily-quota">
                <Input
                  id="pool-daily-quota"
                  type="number"
                  min={0}
                  step="any"
                  inputMode="decimal"
                  value={dailyQuota}
                  onChange={(event) => setDailyQuota(event.target.value)}
                  placeholder={t("0 = unlimited")}
                  aria-invalid={dailyQuota.trim().length > 0 && !quotaValid}
                  aria-describedby="pool-daily-quota-help"
                />
                <p
                  id="pool-daily-quota-help"
                  className={cn(
                    "text-xs",
                    quotaValid ? "text-muted-foreground" : "text-destructive",
                  )}
                >
                  {quotaValid
                    ? t("Leave empty or 0 for unlimited daily traffic.")
                    : t("Enter 0 or a positive number of GiB.")}
                </p>
              </Field>
              <Field label={t("Rate limit (Mbps)")} htmlFor="pool-rate-limit">
                <Input
                  id="pool-rate-limit"
                  type="number"
                  min={0}
                  step="any"
                  inputMode="decimal"
                  value={rateLimit}
                  onChange={(event) => setRateLimit(event.target.value)}
                  placeholder={t("0 = unlimited")}
                  aria-invalid={rateLimit.trim().length > 0 && !rateValid}
                  aria-describedby="pool-rate-limit-help"
                />
                <p
                  id="pool-rate-limit-help"
                  className={cn(
                    "text-xs",
                    rateValid ? "text-muted-foreground" : "text-destructive",
                  )}
                >
                  {rateValid
                    ? t("Leave empty or 0 for no rate limit.")
                    : t("Enter 0 or a positive number of Mbps.")}
                </p>
              </Field>
            </div>
            <label className="flex items-center gap-2 text-sm font-medium">
              <Checkbox
                checked={enabled}
                onCheckedChange={(checked) => setEnabled(checked === true)}
              />
              {t("Enable this pool after creation")}
            </label>
            <p className="flex items-start gap-2 rounded-md bg-warn-soft px-3 py-2 text-xs text-status-warning">
              <AlertTriangle className="mt-0.5 size-3.5 shrink-0" />
              {t("Binding to 0.0.0.0 exposes the gateway on every interface. Only do this when the port is firewalled to trusted clients.")}
            </p>
            {error ? (
              <p role="alert" className="text-sm text-destructive">
                {error}
              </p>
            ) : null}
          </div>
          <DialogFooter>
            <Button
              type="button"
              variant="outline"
              onClick={() => handleOpenChange(false)}
            >{t("Cancel")}</Button>
            <Button
              type="submit"
              disabled={saving || !canSubmit}
              aria-busy={saving}
            >
              {saving ? (
                <Loader2 className="size-4 animate-spin" />
              ) : (
                <Plus className="size-4" />
              )}
              {t("Create pool")}
            </Button>
          </DialogFooter>
        </form>
      </DialogContent>
    </Dialog>
  );
}
