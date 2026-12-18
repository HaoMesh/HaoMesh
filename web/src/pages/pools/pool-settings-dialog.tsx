import { useState, type FormEvent } from "react"
import { Loader2, Pencil } from "lucide-react"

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
import { updatePool, type Pool, type PoolLBStrategy, type PoolStrategy, type RouteRuleSet, type SavedQuery, type TrustClass, type UpdatePoolInput } from "@/lib/api"
import { DEFAULT_RULE_SET, LB_STRATEGY_OPTIONS, MANUAL_QUERY, STRATEGY_OPTIONS, TRUST_OPTIONS } from "@/pages/pools/pool-format"
import { PoolMemberSelector } from "@/pages/pools/pool-member-selector"

export function PoolSettingsDialog({
  pool,
  ruleSets,
  savedQueries,
  onClose,
  onSaved,
}: {
  pool: Pool | null;
  ruleSets: RouteRuleSet[];
  savedQueries: SavedQuery[];
  onClose: () => void;
  onSaved: () => void;
}) {
  const [name, setName] = useState(pool?.name ?? "");
  const [savedId, setSavedId] = useState(pool?.savedQueryId ? pool.savedQueryId : MANUAL_QUERY);
  const [expression, setExpression] = useState(pool?.expression ?? "");
  const [strategy, setStrategy] = useState<PoolStrategy>(pool?.strategy ?? "url-test");
  const [lbStrategy, setLbStrategy] = useState<PoolLBStrategy>(
    pool?.lbStrategy || "sticky-sessions",
  );
  const [routeRuleSetId, setRouteRuleSetId] = useState<string>(
    pool?.routeRuleSetId || DEFAULT_RULE_SET,
  );
  const [minTrust, setMinTrust] = useState<TrustClass>(pool?.minTrustClass ?? "T4");
  const [listenAddr, setListenAddr] = useState(pool?.listenAddr ?? "0.0.0.0");
  const [listenPort, setListenPort] = useState(String(pool?.listenPort ?? 7890));
  const [username, setUsername] = useState(pool?.username ?? "");
  const [password, setPassword] = useState("");
  const [clearPassword, setClearPassword] = useState(false);
  const [enabled, setEnabled] = useState(pool?.enabled ?? true);
  const [saving, setSaving] = useState(false);
  const [error, setError] = useState<string | null>(null);

  const port = Number.parseInt(listenPort, 10);
  const portValid = Number.isFinite(port) && port >= 1 && port <= 65535;
  const addrValid = listenAddr.trim().length > 0;
  const canSubmit = Boolean(pool && name.trim() && portValid && addrValid);

  const submit = async (event: FormEvent) => {
    event.preventDefault();
    if (!pool || !canSubmit || saving) return;
    setSaving(true);
    setError(null);
    try {
      const payload: UpdatePoolInput = {
        name: name.trim(),
        strategy,
        minTrustClass: minTrust,
        listenAddr: listenAddr.trim(),
        listenPort: port,
        username: username.trim(),
        enabled,
        lbStrategy: strategy === "load-balance" ? lbStrategy : "",
        routeRuleSetId: routeRuleSetId === DEFAULT_RULE_SET ? "" : routeRuleSetId,
      };
      if (clearPassword) {
        payload.password = "";
      } else if (password.trim()) {
        payload.password = password.trim();
      }
      if (savedId !== MANUAL_QUERY) {
        payload.savedQueryId = savedId;
      } else {
        payload.expression = expression.trim();
      }
      await updatePool(pool.id, payload);
      onSaved();
    } catch (err) {
      setError(err instanceof Error ? err.message : t("Failed to update pool"));
    } finally {
      setSaving(false);
    }
  };

  return (
    <Dialog open={Boolean(pool)} onOpenChange={(open) => (!open ? onClose() : undefined)}>
      <DialogContent>
        <form onSubmit={(event) => void submit(event)}>
          <DialogHeader>
            <DialogTitle>{t("Pool settings")}</DialogTitle>
            <DialogDescription>
              {t("Edit membership filters, listener binding, and pool options.")}
            </DialogDescription>
          </DialogHeader>
          <div className="grid gap-4 py-5">
            <Field label={t("Name")} htmlFor="pool-settings-name">
              <Input
                id="pool-settings-name"
                value={name}
                onChange={(event) => setName(event.target.value)}
                autoFocus
              />
            </Field>
            <PoolMemberSelector
              idPrefix="pool-settings"
              open={Boolean(pool)}
              expression={expression}
              onExpressionChange={setExpression}
              savedQueries={savedQueries}
              savedQueryId={savedId}
              onSelectSavedQuery={(saved) => setSavedId(saved ? saved.id : MANUAL_QUERY)}
              allowEmpty
              queryHint={t("Leave empty to match all eligible nodes, or pick a saved query snapshot.")}
            />
            <div className="grid gap-4 sm:grid-cols-2">
              <Field label={t("Strategy")} htmlFor="pool-settings-strategy">
                <Select value={strategy} onValueChange={(value) => setStrategy(value as PoolStrategy)}>
                  <SelectTrigger id="pool-settings-strategy" className="w-full">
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
                <Field label={t("Sticky / LB algorithm")} htmlFor="pool-settings-lb-strategy">
                  <Select
                    value={lbStrategy || "sticky-sessions"}
                    onValueChange={(value) => setLbStrategy(value as PoolLBStrategy)}
                  >
                    <SelectTrigger id="pool-settings-lb-strategy" className="w-full">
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
              <Field label={t("Bound route rule set")} htmlFor="pool-settings-rule-set">
                <Select value={routeRuleSetId} onValueChange={setRouteRuleSetId}>
                  <SelectTrigger id="pool-settings-rule-set" className="w-full">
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
              <Field label={t("Min trust")} htmlFor="pool-settings-trust">
                <Select value={minTrust} onValueChange={(value) => setMinTrust(value as TrustClass)}>
                  <SelectTrigger id="pool-settings-trust" className="w-full">
                    <SelectValue />
                  </SelectTrigger>
                  <SelectContent>
                    {TRUST_OPTIONS.map((trust) => (
                      <SelectItem key={trust} value={trust}>{trust}</SelectItem>
                    ))}
                  </SelectContent>
                </Select>
              </Field>
              <Field label={t("Listen port")} htmlFor="pool-settings-listen-port">
                <Input
                  id="pool-settings-listen-port"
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
            <Field label={t("Listen address")} htmlFor="pool-settings-listen-addr">
              <Input
                id="pool-settings-listen-addr"
                value={listenAddr}
                onChange={(event) => setListenAddr(event.target.value)}
                placeholder="0.0.0.0"
                aria-invalid={!addrValid}
              />
            </Field>
            <div className="grid gap-4 sm:grid-cols-2">
              <Field label={t("Proxy auth username (blank to generate)")} htmlFor="pool-settings-username">
                <Input
                  id="pool-settings-username"
                  value={username}
                  onChange={(event) => setUsername(event.target.value)}
                  placeholder={t("Leave blank to generate automatically")}
                  className="font-mono text-sm"
                />
              </Field>
              <Field label={t("Proxy auth password")} htmlFor="pool-settings-password">
                <Input
                  id="pool-settings-password"
                  type="password"
                  value={password}
                  onChange={(event) => {
                    setPassword(event.target.value);
                    if (event.target.value) setClearPassword(false);
                  }}
                  placeholder={
                    pool?.hasCustomPassword
                      ? t("Leave blank to keep the current password")
                      : t("Leave blank to auto-generate")
                  }
                  className="font-mono text-sm"
                  autoComplete="new-password"
                />
              </Field>
            </div>
            {pool?.hasCustomPassword ? (
              <label className="flex min-h-9 cursor-pointer items-center gap-2 text-xs text-muted-foreground">
                <Checkbox
                  checked={clearPassword}
                  onCheckedChange={(checked) => {
                    setClearPassword(checked === true);
                    if (checked === true) setPassword("");
                  }}
                />
                {t("Clear the custom password")}
              </label>
            ) : null}
            <label htmlFor="pool-settings-enabled" className="flex min-h-11 cursor-pointer items-center gap-2 text-sm">
              <Checkbox
                id="pool-settings-enabled"
                checked={enabled}
                onCheckedChange={(checked) => setEnabled(checked === true)}
              />
              {t("Pool enabled")}
            </label>
            <p className="rounded-md bg-warn-soft px-3 py-2 text-xs text-status-warning">
              {t("Apply the pool after changing filters, listener, strategy, trust or max nodes for the running listener to use them.")}
            </p>
            {error ? <p role="alert" className="text-sm text-destructive">{error}</p> : null}
          </div>
          <DialogFooter>
            <Button type="button" variant="outline" onClick={onClose}>{t("Cancel")}</Button>
            <Button type="submit" disabled={saving || !canSubmit} aria-busy={saving}>
              {saving ? <Loader2 className="size-4 animate-spin" /> : <Pencil className="size-4" />}
              {t("Save changes")}
            </Button>
          </DialogFooter>
        </form>
      </DialogContent>
    </Dialog>
  );
}
