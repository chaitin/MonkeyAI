import {
  Fragment,
  useCallback,
  useEffect,
  useId,
  useMemo,
  useState,
  type FormEvent,
} from "react"
import type { VirtualItem } from "@tanstack/react-virtual"
import { Folder02Icon, FolderIcon } from "@hugeicons/core-free-icons"
import { HugeiconsIcon } from "@hugeicons/react"
import { ExternalLinkIcon } from "lucide-react"
import { useTranslation } from "react-i18next"
import { uiError } from "@/lib/ui-message"
import { LocalizedMessage } from "@/components/localized-message"
import { Link } from "react-router-dom"
import { useAppToast } from "@/components/animated-toast-provider"
import { AccountDialog } from "@/components/billing/account-dialog"
import { DialogFormBody } from "@/components/form-dialog"
import { ContentSkeleton } from "@/components/content-skeleton"
import { UserAvatar } from "@/components/user-avatar"
import { useVirtualRows } from "@/hooks/use-virtual-rows"
import {
  GroupSelect,
  type GroupSelectionValue,
} from "@/components/group-select"
import { Button, buttonVariants } from "@/components/ui/button"
import { SettingsGroup, SettingsActionRow } from "@/components/settings-group"
import { SettingsGroups, SettingsPage } from "@/components/settings-layout"
import {
  Dialog,
  DialogContent,
  DialogDescription,
  DialogFooter,
  DialogHeader,
  DialogTitle,
  DialogTrigger,
} from "@/components/ui/dialog"
import {
  Collapsible,
  CollapsibleContent,
  CollapsibleTrigger,
} from "@/components/ui/collapsible"
import { Input } from "@/components/ui/input"
import type { EnvironmentBillingConfig } from "@/lib/environments"
import { Field, FieldError, FieldLabel } from "@/components/ui/field"
import {
  Item,
  ItemActions,
  ItemContent,
  ItemGroup,
  ItemSeparator,
  ItemTitle,
} from "@/components/ui/item"
import {
  Select,
  SelectContent,
  SelectGroup,
  SelectItem,
  SelectTrigger,
  SelectValue,
} from "@/components/ui/select"
import { Tabs, TabsContent, TabsList, TabsTrigger } from "@/components/ui/tabs"
import {
  Table,
  TableBody,
  TableCell,
  TableHead,
  TableHeader,
  TableRow,
} from "@/components/ui/table"
import { api } from "@/lib/api"
import { CONSOLE_ROUTES } from "@/lib/routes"
import { cn } from "@/lib/utils"
import {
  WalletSettings,
  type WalletInput,
} from "@/components/billing/wallet-settings"
import {
  credits,
  cycleNames,
  dateTime,
  validCredits,
  sortQuotaUsers,
  type QuotaMemberSort,
  type BillingSettings,
  type Policy,
  type QuotaGroup,
  type Quotas,
  type QuotaUser,
} from "@/lib/billing"

type PricingKey =
  | "input_credits_per_million_tokens"
  | "cached_input_credits_per_million_tokens"
  | "output_credits_per_million_tokens"
type PricingSettings = Pick<Policy, PricingKey>
const environmentPricingFields = [
  { key: "cpu_credits_per_core_hour", title: "CPU", unit: "billingUi.core" },
  { key: "memory_credits_per_gib_hour", title: "billingUi.memory", unit: "GB" },
] as const

const maxEnvironmentPrice = 1_000_000
const quotaRow =
  "list-row detail-link relative cursor-pointer text-sm font-normal transition-colors"
const quotaAction = "cursor-pointer font-normal text-inherit hover:no-underline"

function modelPrices(policy: Policy): PricingSettings {
  return {
    input_credits_per_million_tokens: policy.input_credits_per_million_tokens,
    cached_input_credits_per_million_tokens:
      policy.cached_input_credits_per_million_tokens,
    output_credits_per_million_tokens: policy.output_credits_per_million_tokens,
  }
}

type Target = {
  id: string
  name: string
  type: "group"
  own: string | null
  inherited: string
  allowInherit?: boolean
}

function PricingLink({
  to,
  label,
  disabled,
}: {
  to: string
  label: string
  disabled: boolean
}) {
  return disabled ? (
    <Button
      type="button"
      variant="ghost"
      size="icon-sm"
      aria-label={label}
      disabled
    >
      <ExternalLinkIcon aria-hidden />
    </Button>
  ) : (
    <Link
      to={to}
      aria-label={label}
      title={label}
      className={buttonVariants({ variant: "ghost", size: "icon-sm" })}
    >
      <ExternalLinkIcon aria-hidden />
    </Link>
  )
}

function PricingDialog<Key extends string>({
  title,
  description,
  values,
  fields,
  disabled,
  busy,
  onSave,
  children,
}: {
  title: string
  description: string
  values: Record<Key, string>
  fields: { key: Key; label: string; hourlyUnit?: string }[]
  disabled: boolean
  busy: boolean
  onSave: (values: Record<Key, string>) => Promise<boolean>
  children?: React.ReactNode
}) {
  const { t, i18n } = useTranslation()
  const id = useId()
  const [draft, setDraft] = useState<Record<Key, string> | null>(null)
  const inputs = fields.map((field) => {
    const value = (draft ?? values)[field.key]
    let error = ""
    if (!validCredits(value)) {
      error = t("pages.billingSettings.modelPricing.valueInvalid")
    } else if (field.hourlyUnit && Number(value) > maxEnvironmentPrice) {
      error = t("billingUi.priceLimit", {
        limit: maxEnvironmentPrice.toLocaleString(i18n.language),
      })
    }
    return { ...field, value, error }
  })
  const canSave =
    !disabled &&
    !busy &&
    draft !== null &&
    inputs.every(({ error }) => !error) &&
    inputs.some(({ key, value }) => value !== values[key])

  async function submit(event: FormEvent) {
    event.preventDefault()
    if (draft && canSave && (await onSave(draft))) setDraft(null)
  }

  return (
    <Dialog
      open={draft !== null}
      onOpenChange={(open) => {
        if (!busy) setDraft(open ? values : null)
      }}
    >
      <DialogTrigger
        disabled={disabled || busy}
        title={title}
        render={<Button type="button" variant="secondary" size="sm" />}
      >
        {t("pages.billingSettings.modelPricing.configure")}
      </DialogTrigger>
      <DialogContent data-form-layout="" showCloseButton={!busy}>
        <form onSubmit={submit}>
          <DialogHeader>
            <DialogTitle>{title}</DialogTitle>
            <DialogDescription>{description}</DialogDescription>
          </DialogHeader>
          <DialogFormBody>
            {inputs.map(({ key, label, hourlyUnit, value, error }, index) => {
              const inputID = id + "-" + key
              return (
                <Field key={key} data-invalid={!!error || undefined}>
                  <FieldLabel htmlFor={inputID}>
                    {label}
                    {hourlyUnit && (
                      <span className="text-xs font-normal text-muted-foreground">
                        {t("billingUi.hourlyUnit", { unit: hourlyUnit })}
                      </span>
                    )}
                  </FieldLabel>
                  <Input
                    id={inputID}
                    name={key}
                    inputMode="decimal"
                    autoFocus={index === 0}
                    value={value}
                    disabled={busy}
                    aria-invalid={!!error}
                    aria-describedby={error ? inputID + "-error" : undefined}
                    onChange={(event) =>
                      setDraft({
                        ...(draft ?? values),
                        [key]: event.target.value,
                      })
                    }
                  />
                  {error && (
                    <FieldError id={inputID + "-error"}>{error}</FieldError>
                  )}
                </Field>
              )
            })}
            {children}
          </DialogFormBody>
          <DialogFooter>
            <Button
              type="button"
              variant="outline"
              disabled={busy}
              onClick={() => setDraft(null)}
            >
              {t("pages.billingSettings.modelPricing.cancel")}
            </Button>
            <Button type="submit" loading={busy} disabled={!canSave}>
              {t("pages.billingSettings.save")}
            </Button>
          </DialogFooter>
        </form>
      </DialogContent>
    </Dialog>
  )
}

export function BillingSettingsPage() {
  const { t, i18n } = useTranslation()
  const { showToast } = useAppToast()
  const [settings, setSettings] = useState<BillingSettings | null>(null)
  const [quotas, setQuotas] = useState<Quotas | null>(null)
  const environment = settings?.policy.environment
  const [cycle, setCycle] = useState("weekly")
  const [resetDialogOpen, setResetDialogOpen] = useState(false)
  const [resetSelection, setResetSelection] = useState<GroupSelectionValue>({
    groupIds: [],
    userIds: [],
  })
  const [mode, setMode] = useState("local")
  const [enabled, setEnabled] = useState(true)
  const [busy, setBusy] = useState("")
  const [settingsLoadFailed, setSettingsLoadFailed] = useState(false)
  const [quotasLoadFailed, setQuotasLoadFailed] = useState(false)
  const [walletVersion, setWalletVersion] = useState(0)
  const [query, setQuery] = useState("")
  const [memberSort, setMemberSort] = useState<QuotaMemberSort>("name-asc")
  const [memberViewport, setMemberViewport] = useState<HTMLDivElement | null>(
    null
  )
  const [memberOffset, setMemberOffset] = useState(0)
  const [target, setTarget] = useState<Target | null>(null)
  const [quotaValue, setQuotaValue] = useState("")
  const [quotaMode, setQuotaMode] = useState<"inherit" | "custom">("custom")
  const [accountUserID, setAccountUserID] = useState<string | null>(null)
  const quotaUsers = quotas?.users
  const memberLocale = i18n.resolvedLanguage ?? i18n.language
  const visibleUsers = useMemo(() => {
    const normalizedQuery = query.toLowerCase()
    return sortQuotaUsers(
      (quotaUsers ?? []).filter((user) =>
        `${user.name} ${user.email}`.toLowerCase().includes(normalizedQuery)
      ),
      memberSort,
      memberLocale
    )
  }, [quotaUsers, query, memberSort, memberLocale])
  const memberKeys = useMemo(
    () => visibleUsers.map((user) => user.id),
    [visibleUsers]
  )
  const resetUsers = useMemo(
    () =>
      (quotaUsers ?? []).map((user) => ({
        id: user.id,
        name: user.name,
        email: user.email,
        avatarUrl: user.avatar_url,
        groupIds: user.group_ids,
      })),
    [quotaUsers]
  )
  const groupNames = useMemo(
    () => new Map(quotas?.groups.map((group) => [group.id, group.name])),
    [quotas?.groups]
  )
  // 折叠费率或分组会改变成员列表在主滚动区中的起点。
  const bindMemberList = useCallback(
    (memberList: HTMLTableSectionElement | null) => {
      const viewport = memberList?.closest<HTMLDivElement>(
        '[data-slot="console-content"]'
      )
      const groups = memberList?.closest('[data-slot="settings-groups"]')
      if (!memberList || !viewport || !groups) return
      setMemberViewport(viewport)
      const measure = () =>
        setMemberOffset(
          memberList.getBoundingClientRect().top -
            viewport.getBoundingClientRect().top +
            viewport.scrollTop
        )
      measure()
      const observer = new ResizeObserver(measure)
      observer.observe(groups)
      observer.observe(viewport)
      return () => observer.disconnect()
    },
    []
  )
  const memberVirtualizer = useVirtualRows({
    keys: memberKeys,
    scrollElement: memberViewport,
    scrollMargin: memberOffset,
    estimateSize: 48,
    gap: 0,
  })

  const loadSettings = useCallback(
    (signal?: AbortSignal) =>
      api<BillingSettings>("/api/admin/v1/billing/settings", { signal })
        .then((result) => {
          if (signal?.aborted) return
          setSettings(result)
          setSettingsLoadFailed(false)
          setCycle(
            result.policy.pending_cycle ?? result.policy.quota_refresh_cycle
          )
          setMode(result.policy.charging_mode)
          setEnabled(result.policy.enabled)
          setWalletVersion((value) => value + 1)
        })
        .catch((error: Error) => {
          if (signal?.aborted) return
          setSettingsLoadFailed(true)
          showToast({ status: "error", title: error.message })
        }),
    [showToast]
  )
  const loadQuotas = useCallback(
    (signal?: AbortSignal) =>
      api<Quotas>("/api/admin/v1/billing/quotas", { signal })
        .then((result) => {
          if (signal?.aborted) return
          setQuotas(result)
          setQuotasLoadFailed(false)
        })
        .catch((error: Error) => {
          if (signal?.aborted) return
          setQuotasLoadFailed(true)
          showToast({ status: "error", title: error.message })
        }),
    [showToast]
  )
  const load = useCallback(
    (signal?: AbortSignal) =>
      Promise.all([loadSettings(signal), loadQuotas(signal)]),
    [loadSettings, loadQuotas]
  )
  useEffect(() => {
    const controller = new AbortController()
    void load(controller.signal)
    return () => controller.abort()
  }, [load])
  const format = (value: string) => credits(value, i18n.language)
  const integerQuotaValue = (value: string) => value.split(".", 1)[0]
  const formatQuota = (value: string) =>
    credits(value, i18n.language, 0, "floor")
  const validQuota = (value: string) => /^\d{1,12}$/.test(value)
  const openQuota = (value: Target) => {
    setTarget(value)
    setQuotaValue(integerQuotaValue(value.own ?? value.inherited))
    setQuotaMode(
      value.own === null && value.allowInherit !== false ? "inherit" : "custom"
    )
  }
  const saveQuota = async (event: FormEvent) => {
    event.preventDefault()
    if (
      !target ||
      !settings ||
      !quotas ||
      busy ||
      (quotaMode === "custom" && !validQuota(quotaValue))
    )
      return
    setBusy("quota")
    try {
      const result = await api<Quotas>("/api/admin/v1/billing/quotas", {
        method: "PUT",
        body: JSON.stringify({
          revision: settings.policy.revision,
          changes: [
            {
              subject_type: target.type,
              id: target.id,
              credits: quotaMode === "inherit" ? null : quotaValue,
            },
          ],
        }),
      })
      setQuotas(result)
      setSettings({
        ...settings,
        policy: { ...settings.policy, revision: result.revision },
      })
      setTarget(null)
      showToast({
        status: "success",
        title: (
          <LocalizedMessage
            message={{ key: "billingUi.quotaSaved" }}
            dates={{ date: result.effective_at }}
          />
        ),
      })
    } catch (error) {
      showToast({
        status: "error",
        title: (
          <LocalizedMessage message={uiError(error, "webUi.requestFailed")} />
        ),
      })
    } finally {
      setBusy("")
    }
  }
  const save = async (
    section: string,
    input?: WalletInput | PricingSettings | EnvironmentBillingConfig,
    cycleOverride?: string
  ): Promise<boolean> => {
    if (!settings || busy) return false
    setBusy(section)
    try {
      const values =
        section === "cycle"
          ? { quota_refresh_cycle: cycleOverride ?? cycle }
          : (input ?? { charging_mode: mode, enabled })
      const result = await api<BillingSettings>(
        `/api/admin/v1/billing/settings/${section}`,
        {
          method: "PATCH",
          body: JSON.stringify({
            revision: settings.policy.revision,
            ...values,
          }),
        }
      )
      setSettings(result)
      if (section === "cycle")
        setCycle(
          result.policy.pending_cycle ?? result.policy.quota_refresh_cycle
        )
      setQuotas((current) =>
        current ? { ...current, revision: result.policy.revision } : current
      )
      showToast({
        status: "success",
        title: (
          <LocalizedMessage
            message={{
              key:
                section === "wallet"
                  ? result.policy.charging_mode === "remote" &&
                    result.policy.enabled
                    ? "billingUi.walletSaved"
                    : "billingUi.walletSavedEnable"
                  : section === "cycle"
                    ? "billingUi.resetSaved"
                    : section === "environment"
                      ? "billingUi.environmentSaved"
                      : "billingUi.settingsSaved",
            }}
            dates={{ date: result.next_refresh_at }}
          />
        ),
      })
    } catch (e) {
      showToast({
        status: "error",
        title: <LocalizedMessage message={uiError(e, "webUi.requestFailed")} />,
      })
      if (section === "wallet") throw e
      return false
    } finally {
      setBusy("")
    }
    return true
  }
  const resetCurrentQuotas = async (event: FormEvent) => {
    event.preventDefault()
    if (
      (resetSelection.groupIds.length === 0 &&
        resetSelection.userIds.length === 0) ||
      busy
    )
      return
    setBusy("reset")
    try {
      const result = await api<{ reset_count: number }>(
        "/api/admin/v1/billing/quotas/reset",
        {
          method: "POST",
          body: JSON.stringify({
            group_ids: resetSelection.groupIds,
            user_ids: resetSelection.userIds,
          }),
        }
      )
      setResetDialogOpen(false)
      showToast({
        status: "success",
        title: (
          <LocalizedMessage
            message={{
              key: "pages.billingSettings.quotaRefresh.resetSuccess",
              values: {
                count: result.reset_count,
              },
            }}
          />
        ),
      })
      void load()
    } catch (reason) {
      showToast({ status: "error", title: (reason as Error).message })
    } finally {
      setBusy("")
    }
  }
  const refreshQuotas = () => {
    void loadQuotas()
  }
  const dirtyMode =
    settings &&
    (mode !== settings.policy.charging_mode ||
      enabled !== settings.policy.enabled)
  const savedLocalBilling =
    settings?.policy.enabled && settings.policy.charging_mode === "local"
  const savedBillingStateLabel = t(
    `pages.billingSettings.groupQuota.${settings?.policy.enabled ? "remoteBilling" : "billingDisabled"}`
  )
  const quotaCycleName = t(
    `pages.billingSettings.quotaRefresh.cycleLabels.${cycle}`
  )
  const periodicQuotaLabel = (value: string) =>
    t("pages.billingSettings.groupQuota.summary", {
      cycle: quotaCycleName,
      credits: formatQuota(value),
    })
  const userItem = (user: QuotaUser, row: VirtualItem) => {
    const disabled = user.status === "disabled"
    const name = user.name || user.email || user.id
    const groups =
      user.group_ids
        ?.map((id) => groupNames.get(id))
        .filter(Boolean)
        .join(", ") || "—"
    const balance =
      user.balance_credits === undefined
        ? "—"
        : formatQuota(user.balance_credits)
    return (
      <TableRow
        key={user.id}
        ref={memberVirtualizer.measureElement}
        data-index={row.index}
        data-virtual-key={user.id}
        aria-rowindex={row.index + 2}
        className={cn(quotaRow, disabled && "text-muted-foreground")}
      >
        <TableCell className="ps-[var(--card-spacing)]">
          <div className="flex min-w-0 items-center gap-2">
            <UserAvatar src={user.avatar_url} />
            <div className="min-w-0">
              <Button
                type="button"
                variant="link"
                size="sm"
                aria-haspopup="dialog"
                className={cn(
                  quotaAction,
                  "max-w-full after:absolute after:inset-0"
                )}
                onClick={() => {
                  memberVirtualizer.pin("menu", user.id, true)
                  setAccountUserID(user.id)
                }}
                title={
                  user.email && user.email !== name
                    ? name + " · " + user.email
                    : name
                }
              >
                <bdi className="truncate">{name}</bdi>
              </Button>
              <span className="block truncate sm:hidden" title={groups}>
                {groups}
              </span>
            </div>
          </div>
        </TableCell>
        <TableCell className="hidden truncate sm:table-cell" title={groups}>
          {groups}
        </TableCell>
        <TableCell className="whitespace-normal pe-[var(--card-spacing)] text-end tabular-nums [overflow-wrap:anywhere]">
          {savedLocalBilling ? balance : savedBillingStateLabel}
        </TableCell>
      </TableRow>
    )
  }
  const renderGroup = (
    g: QuotaGroup,
    inherited: string,
    depth = 0
  ): React.ReactNode => {
    if (!quotas || depth > 100) return null
    const value = g.credits
    const effective = value ?? inherited
    const children = quotas.groups.filter((child) => child.parent_id === g.id)
    const openGroupQuota = () =>
      openQuota({
        id: g.id,
        name: g.name,
        type: "group",
        own: value,
        inherited,
        allowInherit: g.allow_inherit,
      })
    return (
      <Collapsible key={g.id} defaultOpen={children.length > 0}>
        <div className={cn(quotaRow, "-mx-1 rounded-md")}>
          <Button
            type="button"
            variant="link"
            size="sm"
            className={cn(
              quotaAction,
              "w-full justify-between gap-2 pe-2 text-start"
            )}
            style={{
              paddingInlineStart: `calc(min(${depth * 1.25}rem, 25%) + 2.5rem)`,
            }}
            onClick={openGroupQuota}
          >
            <span title={g.name} className="min-w-0 flex-1 truncate text-start">
              {g.name}
            </span>
            <span className="shrink-0 tabular-nums">
              {savedLocalBilling
                ? periodicQuotaLabel(effective)
                : savedBillingStateLabel}
            </span>
          </Button>
          <CollapsibleTrigger
            disabled={!children.length}
            render={
              <Button
                type="button"
                variant="ghost"
                size="icon-sm"
                className="group row-trigger absolute top-0 z-10 cursor-pointer disabled:opacity-100"
                style={{
                  insetInlineStart: `calc(min(${depth * 1.25}rem, 25%) + 0.25rem)`,
                }}
                aria-label={t("billingUi.toggleGroup", { name: g.name })}
              />
            }
          >
            <HugeiconsIcon
              icon={FolderIcon}
              className="size-4 text-yellow-600 group-aria-expanded:hidden dark:text-yellow-400"
              strokeWidth={2}
            />
            <HugeiconsIcon
              icon={Folder02Icon}
              className="hidden size-4 text-yellow-600 group-aria-expanded:block dark:text-yellow-400"
              strokeWidth={2}
            />
          </CollapsibleTrigger>
        </div>
        <CollapsibleContent
          className={children.length > 0 ? "pt-1" : undefined}
        >
          <div className="flex flex-col gap-1">
            {children.map((child) => renderGroup(child, effective, depth + 1))}
          </div>
        </CollapsibleContent>
      </Collapsible>
    )
  }
  const loadState = (failed: boolean, retry: () => void) => (
    <div className="flex min-h-40 flex-1 items-center justify-center">
      {failed ? (
        <Button variant="outline" onClick={retry}>
          {t("statistics.retry")}
        </Button>
      ) : (
        <ContentSkeleton />
      )}
    </div>
  )
  const retrySettings = () => {
    setSettingsLoadFailed(false)
    void loadSettings()
  }
  const retryQuotaCards = () => {
    if (settingsLoadFailed) retrySettings()
    if (quotasLoadFailed) {
      setQuotasLoadFailed(false)
      void loadQuotas()
    }
  }
  const cycleItems = Object.keys(cycleNames).map((value) => ({
    value,
    label: t(`pages.billingSettings.quotaRefresh.cycles.${value}`),
  }))
  const modeItems = [
    {
      value: "disabled",
      label: t("pages.billingSettings.chargingMethod.modes.disabled"),
    },
    {
      value: "local",
      label: t("pages.billingSettings.chargingMethod.modes.local"),
    },
    {
      value: "remote",
      label: t("pages.billingSettings.chargingMethod.modes.remote"),
    },
  ]
  const memberSortItems = [
    {
      value: "name-asc",
      label: t("pages.billingSettings.groupQuota.nameAscending"),
    },
    {
      value: "credits-asc",
      label: t("pages.billingSettings.groupQuota.creditsAscending"),
    },
  ] satisfies { value: QuotaMemberSort; label: string }[]
  const selectedMode = enabled ? mode : "disabled"
  const pricingDisabled = !!settings && !enabled
  return (
    <SettingsPage
      title={t("pages.billingSettings.title")}
      description={t("pages.billingSettings.description")}
    >
      <SettingsGroups className="mx-auto max-w-[960px]">
        <SettingsGroup
          title={t("pages.billingSettings.chargingMethod.title")}
          description={
            settings && enabled && mode === "remote"
              ? t(
                  "pages.billingSettings.chargingMethod.modeDescriptions.remote"
                )
              : undefined
          }
          actions={
            (dirtyMode || busy === "mode") && (
              <Button
                size="sm"
                disabled={
                  (enabled &&
                    mode === "remote" &&
                    !settings?.wallet.configured) ||
                  !!busy
                }
                onClick={() => void save("mode")}
              >
                {busy === "mode"
                  ? t("resources.saving")
                  : t("pages.billingSettings.save")}
              </Button>
            )
          }
        >
          {settings ? (
            <ItemGroup className="block">
              <SettingsActionRow
                label={t("pages.billingSettings.chargingMethod.mode")}
              >
                <Select
                  items={modeItems}
                  value={selectedMode}
                  onValueChange={(value) => {
                    if (value === null) return
                    if (value === "disabled") {
                      setEnabled(false)
                      return
                    }
                    setMode(value)
                    setEnabled(true)
                  }}
                >
                  <SelectTrigger
                    size="sm"
                    aria-label={t("pages.billingSettings.chargingMethod.mode")}
                  >
                    <SelectValue />
                  </SelectTrigger>
                  <SelectContent align="start">
                    <SelectGroup>
                      {modeItems.map((item) => (
                        <SelectItem key={item.value} value={item.value}>
                          {item.label}
                        </SelectItem>
                      ))}
                    </SelectGroup>
                  </SelectContent>
                </Select>
              </SettingsActionRow>
              {enabled && mode === "local" && (
                <>
                  <ItemSeparator />
                  <SettingsActionRow
                    label={t("pages.billingSettings.quotaRefresh.itemTitle")}
                  >
                    <Select
                      items={cycleItems}
                      value={cycle}
                      disabled={!!busy}
                      onValueChange={(value) => {
                        if (value && value !== cycle)
                          void save("cycle", undefined, value)
                      }}
                    >
                      <SelectTrigger
                        size="sm"
                        aria-label={t(
                          "pages.billingSettings.quotaRefresh.itemTitle"
                        )}
                      >
                        <SelectValue />
                      </SelectTrigger>
                      <SelectContent align="end">
                        <SelectGroup>
                          {cycleItems.map((item) => (
                            <SelectItem key={item.value} value={item.value}>
                              {item.label}
                            </SelectItem>
                          ))}
                        </SelectGroup>
                      </SelectContent>
                    </Select>
                  </SettingsActionRow>
                  <ItemSeparator />
                  <SettingsActionRow
                    label={t(
                      "pages.billingSettings.quotaRefresh.nextResetTitle"
                    )}
                    description={dateTime(
                      settings.next_refresh_at,
                      undefined,
                      i18n.language
                    )}
                  >
                    <Button
                      type="button"
                      variant="secondary"
                      size="sm"
                      disabled={!!busy || !quotas}
                      onClick={() => {
                        setResetSelection({ groupIds: [], userIds: [] })
                        setResetDialogOpen(true)
                      }}
                    >
                      {t("pages.billingSettings.quotaRefresh.resetNow")}
                    </Button>
                  </SettingsActionRow>
                </>
              )}
              {enabled && mode === "remote" && (
                <>
                  <ItemSeparator />
                  <Item size="sm" role="listitem">
                    <ItemContent className="min-w-0">
                      <WalletSettings
                        key={walletVersion}
                        info={settings.wallet}
                        busy={!!busy}
                        onSave={(input) => save("wallet", input)}
                      />
                    </ItemContent>
                  </Item>
                </>
              )}
            </ItemGroup>
          ) : (
            loadState(settingsLoadFailed, retrySettings)
          )}
        </SettingsGroup>
        <SettingsGroup
          title={t("pages.billingSettings.pricingRules")}
          className={pricingDisabled ? "opacity-60" : undefined}
        >
          {settings ? (
            <ItemGroup className="block">
              <SettingsActionRow
                label={t("pages.models.title")}
                description={t("pages.billingSettings.modelRateSummary", {
                  input: format(
                    settings.policy.input_credits_per_million_tokens
                  ),
                  cached: format(
                    settings.policy.cached_input_credits_per_million_tokens
                  ),
                  output: format(
                    settings.policy.output_credits_per_million_tokens
                  ),
                })}
              >
                <PricingDialog
                  title={t("pages.billingSettings.modelPricing.title")}
                  description={t(
                    "pages.billingSettings.modelPricing.dialogDescription"
                  )}
                  values={modelPrices(settings.policy)}
                  fields={[
                    {
                      key: "input_credits_per_million_tokens",
                      label: t("pages.billingSettings.modelPricing.inputToken"),
                    },
                    {
                      key: "cached_input_credits_per_million_tokens",
                      label: t(
                        "pages.billingSettings.modelPricing.cachedInputToken"
                      ),
                    },
                    {
                      key: "output_credits_per_million_tokens",
                      label: t(
                        "pages.billingSettings.modelPricing.outputToken"
                      ),
                    },
                  ]}
                  disabled={pricingDisabled}
                  busy={!!busy}
                  onSave={(prices) => save("pricing", prices)}
                >
                  <Link
                    to={CONSOLE_ROUTES.models}
                    target="_blank"
                    rel="noreferrer"
                    className={buttonVariants({
                      variant: "link",
                      size: "sm",
                      className: "self-start",
                    })}
                  >
                    {t("pages.billingSettings.modelPricing.manageMultiplier")}
                    <ExternalLinkIcon data-icon="inline-end" />
                  </Link>
                </PricingDialog>
              </SettingsActionRow>
              <ItemSeparator />
              <SettingsActionRow
                label={t("pages.billingDetails.categories.tool")}
                description={t("pages.billingSettings.perCall")}
              >
                <PricingLink
                  to={CONSOLE_ROUTES.tools}
                  label={t("pages.billingSettings.toolPricing.manage")}
                  disabled={pricingDisabled}
                />
              </SettingsActionRow>
              {environment && (
                <>
                  <ItemSeparator />
                  <SettingsActionRow
                    label={t("environmentAdmin.environmentsTitle")}
                    description={t(
                      "pages.billingSettings.environmentRateSummary",
                      {
                        cpu: format(environment.cpu_credits_per_core_hour),
                        memory: format(environment.memory_credits_per_gib_hour),
                      }
                    )}
                  >
                    <PricingDialog
                      title={t("billingUi.environmentPricing")}
                      description={t("billingUi.environmentPricingHint")}
                      values={environment}
                      fields={environmentPricingFields.map(
                        ({ key, title, unit }) => ({
                          key,
                          label: t(title, { defaultValue: title }),
                          hourlyUnit: t(unit, { defaultValue: unit }),
                        })
                      )}
                      disabled={pricingDisabled}
                      busy={!!busy}
                      onSave={(prices) => save("environment", prices)}
                    />
                  </SettingsActionRow>
                </>
              )}
            </ItemGroup>
          ) : (
            loadState(settingsLoadFailed, retrySettings)
          )}
        </SettingsGroup>
        <SettingsGroup
          title={t("pages.billingSettings.groupQuota.title")}
          actions={
            <Link
              to={CONSOLE_ROUTES.membersAndGroups}
              className={buttonVariants({ size: "sm", variant: "secondary" })}
            >
              {t("pages.billingSettings.groupQuota.manageGroups")}
            </Link>
          }
        >
          {quotas && settings ? (
            <div className="flex flex-col gap-1">
              {quotas.groups
                .filter((g) => !g.parent_id)
                .map((g) => renderGroup(g, "10000"))}
            </div>
          ) : (
            loadState(settingsLoadFailed || quotasLoadFailed, retryQuotaCards)
          )}
        </SettingsGroup>
        <SettingsGroup
          title={t("pages.billingSettings.groupQuota.memberTitle")}
          actions={
            <div className="flex max-w-full flex-wrap items-center gap-2">
              <Input
                value={query}
                onChange={(event) => setQuery(event.target.value)}
                placeholder={t(
                  "pages.membersAndGroups.searchMembersPlaceholder"
                )}
                aria-label={t("pages.membersAndGroups.searchMembers")}
                className="h-8 w-32 min-w-0"
              />
              <Select
                items={memberSortItems}
                value={memberSort}
                onValueChange={(value) => {
                  if (value !== null) setMemberSort(value as QuotaMemberSort)
                }}
              >
                <SelectTrigger
                  size="sm"
                  className="w-28 shrink-0"
                  aria-label={t("pages.billingSettings.groupQuota.memberSort")}
                  title={
                    memberSortItems.find((item) => item.value === memberSort)
                      ?.label
                  }
                >
                  <SelectValue />
                </SelectTrigger>
                <SelectContent align="end">
                  <SelectGroup>
                    {memberSortItems.map((item) => (
                      <SelectItem key={item.value} value={item.value}>
                        {item.label}
                      </SelectItem>
                    ))}
                  </SelectGroup>
                </SelectContent>
              </Select>
            </div>
          }
        >
          {quotas && settings ? (
            <div className="-m-[var(--card-spacing)] min-w-0">
              <Table
                className="table-fixed"
                aria-label={t("pages.billingSettings.groupQuota.memberTitle")}
                aria-rowcount={visibleUsers.length + 1}
              >
                <TableHeader>
                  <TableRow>
                    <TableHead className="ps-[var(--card-spacing)]">
                      {t("pages.membersAndGroups.membersTitle")}
                    </TableHead>
                    <TableHead className="hidden sm:table-cell sm:w-1/3">
                      {t("pages.billingSettings.memberGroups")}
                    </TableHead>
                    <TableHead className="w-2/5 whitespace-normal pe-[var(--card-spacing)] text-end sm:w-1/4">
                      {t("billingUi.balance")}
                    </TableHead>
                  </TableRow>
                </TableHeader>
                <TableBody
                  ref={bindMemberList}
                  onFocusCapture={memberVirtualizer.onFocusCapture}
                  onBlurCapture={memberVirtualizer.onBlurCapture}
                >
                  {memberVirtualizer.items.map((row, index, rows) => {
                    // 焦点行可能被固定在可见区之外，按实际间隔保留表格高度。
                    const gap =
                      row.start - (rows[index - 1]?.end ?? memberOffset)
                    const after =
                      memberOffset + memberVirtualizer.totalSize - row.end
                    return (
                      <Fragment key={row.key}>
                        {gap > 0 && (
                          <TableRow
                            aria-hidden="true"
                            style={{ height: gap }}
                          />
                        )}
                        {userItem(visibleUsers[row.index], row)}
                        {index === rows.length - 1 && after > 0 && (
                          <TableRow
                            aria-hidden="true"
                            style={{ height: after }}
                          />
                        )}
                      </Fragment>
                    )
                  })}
                  {visibleUsers.length === 0 && (
                    <TableRow>
                      <TableCell
                        colSpan={3}
                        className="whitespace-normal text-center text-muted-foreground"
                      >
                        {t("pages.membersAndGroups.noMembersFound")}
                      </TableCell>
                    </TableRow>
                  )}
                </TableBody>
              </Table>
            </div>
          ) : (
            loadState(settingsLoadFailed || quotasLoadFailed, retryQuotaCards)
          )}
        </SettingsGroup>
      </SettingsGroups>
      <Dialog
        open={resetDialogOpen}
        onOpenChange={(open) => {
          if (busy !== "reset") setResetDialogOpen(open)
        }}
      >
        <DialogContent>
          <form onSubmit={resetCurrentQuotas}>
            <DialogHeader>
              <DialogTitle>
                {t("pages.billingSettings.quotaRefresh.resetDialogTitle")}
              </DialogTitle>
              <DialogDescription>
                {t("pages.billingSettings.quotaRefresh.resetDialogDescription")}
              </DialogDescription>
            </DialogHeader>
            <Field className="my-6">
              <FieldLabel htmlFor="billing-reset-targets">
                {t("pages.billingSettings.quotaRefresh.resetTargets")}
              </FieldLabel>
              <GroupSelect
                id="billing-reset-targets"
                options={(quotas?.groups ?? []).map((group) => ({
                  id: group.id,
                  parentId: group.parent_id,
                  name: group.name,
                }))}
                users={resetUsers}
                value={resetSelection}
                onValueChange={setResetSelection}
                label={t("pages.billingSettings.quotaRefresh.resetTargets")}
                placeholder={t(
                  "pages.billingSettings.quotaRefresh.resetPlaceholder"
                )}
                emptyText={t(
                  "pages.billingSettings.quotaRefresh.resetNoResults"
                )}
                locale={i18n.resolvedLanguage ?? i18n.language}
                defaultExpanded
                collapsible
                multiple
                selectionMode="both"
                searchable
                searchPlaceholder={t(
                  "pages.billingSettings.quotaRefresh.resetSearch"
                )}
                noResultsText={t(
                  "pages.billingSettings.quotaRefresh.resetNoResults"
                )}
                cascadeGroups
                disabled={busy === "reset"}
              />
            </Field>
            <DialogFooter>
              <Button
                type="button"
                variant="outline"
                disabled={busy === "reset"}
                onClick={() => setResetDialogOpen(false)}
              >
                {t("pages.billingSettings.quotaRefresh.cancel")}
              </Button>
              <Button
                type="submit"
                loading={busy === "reset"}
                variant="destructive"
                disabled={
                  busy === "reset" ||
                  (resetSelection.groupIds.length === 0 &&
                    resetSelection.userIds.length === 0)
                }
              >
                {t("pages.billingSettings.quotaRefresh.resetNow")}
              </Button>
            </DialogFooter>
          </form>
        </DialogContent>
      </Dialog>
      <Dialog
        open={!!target}
        onOpenChange={(open) => {
          if (!open && busy !== "quota") setTarget(null)
        }}
      >
        <DialogContent>
          <form onSubmit={saveQuota}>
            <DialogHeader>
              <DialogTitle>
                {t("billingUi.quotaFor", { name: target?.name })}
              </DialogTitle>
              <DialogDescription>{t("billingUi.quotaHint")}</DialogDescription>
            </DialogHeader>
            <Tabs
              className="my-6"
              value={quotaMode}
              onValueChange={(value) =>
                setQuotaMode(value as "inherit" | "custom")
              }
            >
              <TabsList className="w-full">
                <TabsTrigger
                  value="inherit"
                  disabled={target?.allowInherit === false}
                >
                  {t("pages.billingSettings.groupQuota.modes.inherit")}
                </TabsTrigger>
                <TabsTrigger value="custom">
                  {t("pages.billingSettings.groupQuota.modes.custom")}
                </TabsTrigger>
              </TabsList>
              <TabsContent value="inherit" className="pt-3">
                <Item variant="outline">
                  <ItemContent>
                    <ItemTitle className="font-normal">
                      {t("billingUi.parentQuota")}
                    </ItemTitle>
                  </ItemContent>
                  <ItemActions>
                    <span className="text-sm tabular-nums text-muted-foreground">
                      {t("billingUi.credits", {
                        credits: formatQuota(target?.inherited ?? "0"),
                      })}
                    </span>
                  </ItemActions>
                </Item>
              </TabsContent>
              <TabsContent value="custom" className="pt-3">
                <Field>
                  <FieldLabel htmlFor="quota-value">
                    {t("billingUi.periodCredits")}
                  </FieldLabel>
                  <Input
                    id="quota-value"
                    inputMode="numeric"
                    pattern="[0-9]*"
                    value={quotaValue}
                    onChange={(event) => {
                      if (/^\d{0,12}$/.test(event.target.value))
                        setQuotaValue(event.target.value)
                    }}
                    autoFocus
                  />
                </Field>
              </TabsContent>
            </Tabs>
            <DialogFooter>
              <Button
                type="button"
                variant="secondary"
                disabled={busy === "quota"}
                onClick={() => setTarget(null)}
              >
                {t("authUi.cancel")}
              </Button>
              <Button
                type="submit"
                loading={busy === "quota"}
                disabled={
                  busy === "quota" ||
                  (quotaMode === "custom" && !validQuota(quotaValue))
                }
              >
                {t("pages.billingSettings.save")}
              </Button>
            </DialogFooter>
          </form>
        </DialogContent>
      </Dialog>
      {accountUserID && (
        <AccountDialog
          key={accountUserID}
          userId={accountUserID}
          onClose={() => {
            memberVirtualizer.pin("focus", accountUserID, true)
            memberVirtualizer.pin("menu", accountUserID, false)
            setAccountUserID(null)
            refreshQuotas()
          }}
          onChanged={refreshQuotas}
        />
      )}
    </SettingsPage>
  )
}
