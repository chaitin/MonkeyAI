import {
  CloudSection,
  CloudGrid,
} from "@/components/environments/cloud-section"
import {
  AlertDialog,
  AlertDialogContent,
  AlertDialogHeader,
  AlertDialogTitle,
  AlertDialogDescription,
  AlertDialogFooter,
} from "@/components/ui/alert-dialog"
import { useCallback, useEffect, useMemo, useRef, useState } from "react"
import { Link } from "react-router-dom"
import { CONSOLE_ROUTES } from "@/lib/routes"
import { useTranslation } from "react-i18next"
import { api } from "@/lib/api"
import { useAppToast } from "@/components/animated-toast-provider"
import { LocalizedMessage } from "@/components/localized-message"
import { translateMessage, uiError, type UiMessage } from "@/lib/ui-message"
import { Button } from "@/components/ui/button"
import { Badge } from "@/components/ui/badge"
import { ResourceUsageDetail } from "@/components/environments/resource-usage-detail"
import { bytes, percent, usagePercent } from "@/lib/resource-usage"
import { CircularProgress } from "@/components/ui/circular-progress"
import { Progress } from "@/components/ui/progress"
import {
  Trace,
  TraceCollapsible,
  TraceCollapsibleContent,
  TraceCollapsibleTrigger,
  TraceDescription,
  TraceIcon,
  TraceLine,
  TraceTitle,
} from "@/components/ui/trace"
import {
  Tooltip,
  TooltipContent,
  TooltipTrigger,
} from "@/components/ui/tooltip"
import {
  Card,
  CardHeader,
  CardFooter,
  CardTitle,
  CardDescription,
} from "@/components/ui/card"
import { cn } from "@/lib/utils"
import { HostStatus } from "@/components/environments/status-badge"
import { ResourceAuthorizationBadge } from "@/components/resource-authorization-badge"
import type { Grant } from "@/lib/resources"
import {
  loadEngineHosts,
  loadHostResources,
  prepareHostResources,
  hostImportCommand,
  type HostResourceStep,
  type HostResources,
} from "@/lib/engine-hosts"
import { hostDriver } from "@/lib/environments"
import {
  HostUpgrade,
  type HostUpgradeState,
} from "@/components/environments/host-upgrade"
import { HostSetupDialog } from "@/components/environments/host-setup-dialog"
import { SpecificationsDialog } from "@/components/environments/specifications-dialog"
import { SystemImagesDialog } from "@/components/environments/system-images-dialog"
import { HugeiconsIcon } from "@hugeicons/react"
import {
  Box,
  Circle,
  CircleAlert,
  CircleCheck,
  Cpu,
  Download,
  Info,
  Layers,
  LoaderCircle,
  Package,
  RotateCw,
  Server,
  SquareTerminal,
} from "lucide-react"
import {
  Add01Icon,
  MoreHorizontalIcon,
  PlayIcon,
  PauseIcon,
  Edit02Icon,
  Delete02Icon,
  ArrowRight01Icon,
  DotIcon,
} from "@hugeicons/core-free-icons"
import {
  DropdownMenu,
  DropdownMenuContent,
  DropdownMenuGroup,
  DropdownMenuItem,
  DropdownMenuSeparator,
  DropdownMenuTrigger,
} from "@/components/ui/dropdown-menu"
import { OSIcon } from "@/components/environments/os-icon"
import { HostCommand } from "@/components/environments/host-command"
import { rememberCommand } from "@/lib/host-command"
import { useAuth } from "@/hooks/use-auth"
import { useCloudListData } from "@/hooks/use-environment-data"
import { ScrollArea } from "@/components/ui/scroll-area"
import {
  Dialog,
  DialogContent,
  DialogHeader,
  DialogTitle,
  DialogDescription,
  DialogFooter,
} from "@/components/ui/dialog"
import {
  Collapsible,
  CollapsibleTrigger,
  CollapsibleContent,
} from "@/components/ui/collapsible"

type Usage = {
  total_bytes: number
  used_bytes: number
  available_bytes: number
}
type HostSystem = {
  network?: {
    receive_bytes_per_second: number
    transmit_bytes_per_second: number
  }
  disk_io?: { read_bytes_per_second: number; write_bytes_per_second: number }
  private_ips?: string[]
  public_ips?: string[]
  hostname: string
  os_name: string
  kernel_version: string
  cpu?: { model: string; logical_cores: number; usage_percent?: number }
  memory?: Usage
  disk?: Usage & { path: string }
}
function rate(value?: number) {
  if (value === undefined || !Number.isFinite(value) || value < 0) return "—"
  const units = ["Bps", "KBps", "MBps", "GBps"]
  const index = Math.min(
    3,
    Math.max(0, Math.floor(Math.log10(Math.max(1, value)) / 3))
  )
  return `${(value / 1000 ** index).toFixed(index === 0 ? 0 : 1)} ${units[index]}`
}
function relativeTime(
  value: string,
  now: number,
  formatter: Intl.RelativeTimeFormat
) {
  const timestamp = Date.parse(value)
  if (!Number.isFinite(timestamp)) return "—"
  const elapsed = Math.max(0, now - timestamp)
  const units: [Intl.RelativeTimeFormatUnit, number][] = [
    ["year", 365 * 86_400_000],
    ["month", 30 * 86_400_000],
    ["day", 86_400_000],
    ["hour", 3_600_000],
    ["minute", 60_000],
    ["second", 1000],
  ]
  const [unit, duration] = units.find(
    ([, duration]) => elapsed >= duration
  ) ?? ["second", 1000]
  return formatter
    .format(-Math.floor(elapsed / duration), unit)
    .replace(/([0-9])(?=[一-龥])/g, "$1 ")
}
const missingValue = <span className="text-muted-foreground">—</span>
const authorizationNames: ReadonlyMap<string, string> = new Map()

function displayValue(value: string) {
  const trimmed = value.trim()
  return trimmed === "" || /^[−–—-]$/.test(trimmed) ? missingValue : value
}

function ReportAge({
  value,
  formatter,
}: {
  value: string
  formatter: Intl.RelativeTimeFormat
}) {
  const [receivedAt] = useState(Date.now)
  return relativeTime(value, receivedAt, formatter)
}

function usage(value?: Usage) {
  return value && usagePercent(value.used_bytes, value.total_bytes)
}

type Host = {
  grants: Grant[]
  id: string
  name: string
  architecture: string
  version: string
  status: "pending" | "active" | "revoked"
  online: boolean
  enabled: boolean
  user_id: string
  environment_count?: number
  upgrade?: HostUpgradeState
  activated_at: string | null
  last_seen_at: string | null
  report: {
    driver?: string
    environment_protocol?: number
    at?: string
    os?: string
    system?: HostSystem
    prerequisites_met?: boolean
    checks?: { name: string; passed: boolean; detail: string }[]
  }
}
type Enrollment = {
  host_id: string
  command: string
  version: string
  expires_at: string
}

const resourceIcons = new Map([
  ["Engine", Server],
  ["runtime", SquareTerminal],
  ["环境镜像", Layers],
])

function HostStep({ step }: { step: HostResourceStep }) {
  const { t, i18n } = useTranslation()
  const [expanded, setExpanded] = useState<boolean>()
  const running = step.state === "running"
  const failed = step.state === "failed"
  const pending = step.state === "pending"
  const labels = {
    pending: t("environmentAdmin.states.pending"),
    running: t("environmentAdmin.states.preparing"),
    failed: t("environmentAdmin.operationStates.failed"),
    done: t("environmentAdmin.operationStates.succeeded"),
    cached: t("pages.engineHosts.resourceSteps.cached"),
  }
  const title = t("pages.engineHosts.resourceSteps." + step.id, {
    defaultValue: step.detail ?? step.id,
  })
  const state = labels[step.state]
  const elapsed = step.duration_ms ?? 0
  const duration = new Intl.NumberFormat(i18n.resolvedLanguage, {
    style: "unit",
    unit: elapsed < 1000 ? "millisecond" : "second",
    unitDisplay: "narrow",
    maximumFractionDigits: 1,
  }).format(elapsed < 1000 ? elapsed : elapsed / 1000)
  const received = step.bytes ?? 0
  const total = step.total ?? 0
  const progress = total > 0 ? Math.min(100, (received * 100) / total) : null
  const Icon = pending
    ? Circle
    : failed
      ? CircleAlert
      : running
        ? LoaderCircle
        : CircleCheck
  const line = (
    <TraceLine
      status={
        pending ? "pending" : failed ? "error" : running ? "running" : undefined
      }
      className={cn(
        !pending && !failed && "group-hover/trace-trigger:text-foreground",
        running && "text-foreground"
      )}
    >
      <TraceIcon>
        <Icon
          className={cn(running && "animate-spin motion-reduce:animate-none")}
        />
      </TraceIcon>
      <TraceTitle title={title}>{title}</TraceTitle>
      {failed || step.state === "cached" ? (
        <TraceDescription
          className={failed ? "text-destructive" : "text-muted-foreground"}
        >
          {state}
        </TraceDescription>
      ) : (
        <span className="sr-only">{state}</span>
      )}
      {!pending && (!running || elapsed >= 1000) && (
        <TraceDescription className="text-xs text-muted-foreground">
          {duration}
        </TraceDescription>
      )}
    </TraceLine>
  )
  if (pending) return line
  return (
    <TraceCollapsible
      open={expanded ?? (running || failed)}
      onOpenChange={setExpanded}
    >
      <TraceCollapsibleTrigger
        className={cn(failed && "text-destructive hover:text-destructive")}
      >
        {line}
      </TraceCollapsibleTrigger>
      <TraceCollapsibleContent>
        <div className="min-w-0 space-y-2 rounded-xl bg-muted px-3 py-2.5 text-xs text-foreground">
          {step.detail && (
            <div className="[overflow-wrap:anywhere]" dir="auto">
              {step.detail}
            </div>
          )}
          {step.resource && (
            <div
              dir="ltr"
              className="break-all font-mono text-muted-foreground"
            >
              {step.resource}
            </div>
          )}
          {(received > 0 || total > 0) && (
            <div
              dir="ltr"
              className="flex flex-wrap justify-between gap-1 tabular-nums text-muted-foreground"
            >
              <span>
                {bytes(received)}
                {total > 0 && " / " + bytes(total)}
              </span>
              {progress !== null && <span>{Math.floor(progress)}%</span>}
            </div>
          )}
          {running && progress !== null && (
            <Progress
              value={progress}
              aria-label={title}
              className="[&_[data-slot=progress-track]]:bg-foreground/10"
            />
          )}
          {failed && step.error && (
            <div
              dir="auto"
              className="whitespace-pre-wrap break-all text-destructive"
            >
              {step.error}
            </div>
          )}
        </div>
      </TraceCollapsibleContent>
    </TraceCollapsible>
  )
}

function HostResourceTrace({ resources }: { resources: HostResources }) {
  const { t } = useTranslation()
  if (resources.steps?.length) {
    return (
      <Trace role="status" aria-atomic="false" className="gap-3">
        {resources.steps.map((step) => (
          <HostStep
            key={
              step.id +
              (step.state === "failed"
                ? "-failed"
                : step.state === "pending"
                  ? "-pending"
                  : "")
            }
            step={step}
          />
        ))}
      </Trace>
    )
  }
  const { state, step, bytes: received = 0, total, missing, error } = resources
  const hasTotal = total !== undefined && total > 0
  const currentStep = step || t("environmentAdmin.states.preparing")

  return (
    <Trace className="gap-3" role="status">
      {state === "preparing" ? (
        <>
          <TraceLine status="running" className="w-full flex-wrap">
            <TraceIcon>
              <LoaderCircle className="animate-spin motion-reduce:animate-none" />
            </TraceIcon>
            <TraceTitle className="whitespace-normal break-words">
              {currentStep}
            </TraceTitle>
            {(received > 0 || hasTotal) && (
              <TraceDescription
                className="ms-auto text-xs text-muted-foreground"
                dir="ltr"
              >
                {bytes(received)}
                {hasTotal && " / " + bytes(total)}
              </TraceDescription>
            )}
          </TraceLine>
          {hasTotal && (
            <Progress
              value={Math.min(100, (received / total) * 100)}
              aria-label={currentStep}
            />
          )}
        </>
      ) : (
        missing?.map((name) => {
          const Icon = resourceIcons.get(name) ?? Package
          return (
            <TraceLine
              key={name}
              status="pending"
              className="w-full text-foreground data-[status=pending]:opacity-100"
            >
              <TraceIcon className="text-muted-foreground">
                <Icon />
              </TraceIcon>
              <TraceTitle className="font-medium">{name}</TraceTitle>
              <TraceDescription className="ms-auto text-xs text-muted-foreground">
                {t("environmentAdmin.states.pending")}
              </TraceDescription>
            </TraceLine>
          )
        })
      )}
      {error && (
        <TraceLine status="error" role="alert" className="items-start">
          <TraceIcon className="mt-0.5">
            <CircleAlert />
          </TraceIcon>
          <TraceTitle className="whitespace-pre-wrap break-all">
            {error}
          </TraceTitle>
        </TraceLine>
      )}
    </Trace>
  )
}

export function EngineHostsPage({
  onHostSaved,
}: { onHostSaved?: () => void } = {}) {
  const { showToast } = useAppToast()
  const { t, i18n } = useTranslation()
  const locale = i18n.resolvedLanguage ?? i18n.language
  const relativeFormatter = useMemo(
    () => new Intl.RelativeTimeFormat(locale, { numeric: "always" }),
    [locale]
  )
  const { user } = useAuth()
  const userId = user?.id ?? ""
  const text = (key: string, options?: Record<string, string | number>) =>
    t(`pages.engineHosts.${key}`, options)
  const [formError, setFormError] = useState<UiMessage>("")
  const [open, setOpen] = useState(false)
  const [busy, setBusy] = useState(false)
  const [enrollment, setEnrollment] = useState<Enrollment | null>(null)
  const [resources, setResources] = useState<HostResources | null>(null)
  const resourceRequest = useRef<AbortController | null>(null)
  const [now, setNow] = useState(() => Date.now())
  const [deleting, setDeleting] = useState<Host | null>(null)
  const [deleteError, setDeleteError] = useState<UiMessage>("")
  const [scheduling, setScheduling] = useState<string | null>(null)

  const [managingImages, setManagingImages] = useState(false)
  const [managingSpecifications, setManagingSpecifications] = useState(false)
  const [configuring, setConfiguring] = useState<Host | null>(null)
  const [checking, setChecking] = useState<Host | null>(null)
  const result = useCloudListData<{ items: Host[]; total: number }>(
    "/api/admin/v1/engine-hosts",
    loadEngineHosts<Host>
  )
  const hosts = result.data?.items ?? []
  const refresh = result.refresh
  const detail = hosts.find((host) => host.id === checking?.id) ?? checking
  const detailAddresses = [
    ...new Set([
      ...(detail?.report.system?.public_ips ?? []),
      ...(detail?.report.system?.private_ips ?? []),
    ]),
  ].join(", ")

  useEffect(() => {
    if (!open || !enrollment) return
    const timer = setInterval(() => setNow(Date.now()), 1000)
    return () => clearInterval(timer)
  }, [open, enrollment])

  const showResourcesOrCommand = useCallback(
    async (next: HostResources) => {
      setFormError("")
      if (next.state !== "ready" && next.state !== "legacy") {
        setResources(next)
        return
      }
      // 就绪后停止轮询；签发失败只能由用户主动重试。
      setResources(null)
      setBusy(true)
      try {
        const command = await api<Enrollment>(
          "/api/admin/v1/engine-host-enrollments",
          { method: "POST", body: "{}" }
        )
        setNow(Date.now())
        setEnrollment(command)
        rememberCommand(userId, command)
        refresh()
      } catch (err) {
        setFormError(uiError(err, "pages.engineHosts.createFailed"))
      } finally {
        setBusy(false)
      }
    },
    [refresh, userId]
  )

  useEffect(() => {
    if (!open || resources?.state !== "preparing") return
    const controller = new AbortController()
    let timer: ReturnType<typeof setTimeout>
    async function refreshStatus() {
      try {
        const next = await loadHostResources(controller.signal)
        if (controller.signal.aborted) return
        await showResourcesOrCommand(next)
        if (next.state !== "preparing") return
      } catch (err) {
        if (controller.signal.aborted) return
        setFormError(uiError(err, "pages.engineHosts.loadFailed"))
      }
      timer = setTimeout(refreshStatus, 1500)
    }
    timer = setTimeout(refreshStatus, 1500)
    return () => {
      controller.abort()
      clearTimeout(timer)
    }
  }, [open, resources?.state, showResourcesOrCommand])

  useEffect(() => () => resourceRequest.current?.abort(), [])

  async function create(prepare = false) {
    if (busy || resourceRequest.current) return
    const controller = new AbortController()
    resourceRequest.current = controller
    setBusy(true)
    setFormError("")
    try {
      const next = await (prepare
        ? prepareHostResources(controller.signal)
        : loadHostResources(controller.signal))
      if (controller.signal.aborted) return
      await showResourcesOrCommand(next)
    } catch (err) {
      if (!controller.signal.aborted) {
        setFormError(uiError(err, "pages.engineHosts.loadFailed"))
      }
    } finally {
      resourceRequest.current = null
      if (!controller.signal.aborted) {
        setOpen(true)
        setBusy(false)
      }
    }
  }
  async function changeScheduling(host: Host, enabled: boolean) {
    if (scheduling) return
    setScheduling(host.id)
    try {
      await api(`/api/admin/v1/environment-hosts/${host.id}/scheduling`, {
        method: "PATCH",
        body: JSON.stringify({ enabled }),
      })
      showToast({
        status: "success",
        title: (
          <LocalizedMessage
            message={{
              key: enabled
                ? "pages.engineHosts.schedulingEnabled"
                : "pages.engineHosts.schedulingDisabled",
            }}
          />
        ),
      })
      refresh()
    } catch (error) {
      showToast({
        status: "error",
        title: (
          <LocalizedMessage
            message={uiError(error, "pages.engineHosts.schedulingFailed")}
          />
        ),
      })
    } finally {
      setScheduling(null)
    }
  }
  async function copy(value = enrollment?.command) {
    if (!value) return
    try {
      await navigator.clipboard.writeText(value)
      showToast({
        status: "success",
        title: (
          <LocalizedMessage message={{ key: "pages.engineHosts.copied" }} />
        ),
      })
      setFormError("")
    } catch {
      showToast({
        status: "error",
        title: (
          <LocalizedMessage message={{ key: "pages.engineHosts.copyFailed" }} />
        ),
      })
    }
  }
  async function deleteHost() {
    if (!deleting || busy) return
    setBusy(true)
    setDeleteError("")
    try {
      await api(`/api/admin/v1/engine-hosts/${deleting.id}/record`, {
        method: "DELETE",
      })
      if (enrollment?.host_id === deleting.id) setEnrollment(null)
      if (checking?.id === deleting.id) setChecking(null)
      showToast({
        status: "success",
        title: (
          <LocalizedMessage
            message={{ key: "pages.engineHosts.deleteSuccess" }}
          />
        ),
      })
      setDeleting(null)
      refresh()
    } catch (err) {
      setDeleteError(uiError(err, "pages.engineHosts.deleteFailed"))
    } finally {
      setBusy(false)
    }
  }
  const minutesRemaining = enrollment
    ? Math.ceil((Date.parse(enrollment.expires_at) - now) / 60_000)
    : 0
  const expired = minutesRemaining <= 0
  const close = (value: boolean) => {
    if (busy) return
    setOpen(value)
    if (!value) {
      setResources(null)
      setEnrollment(null)
      setFormError("")
    }
  }
  return (
    <>
      <CloudSection
        title={text("title")}
        headerAction={
          <div className="flex flex-wrap items-center justify-end gap-2">
            <Button
              type="button"
              variant="outline"
              onClick={() => setManagingImages(true)}
            >
              <Box className="size-4" aria-hidden="true" />
              {t("environmentAdmin.systemImages.title")}
            </Button>
            <Button
              type="button"
              variant="outline"
              onClick={() => setManagingSpecifications(true)}
            >
              <Cpu className="size-4" aria-hidden="true" />
              {t("environmentAdmin.specifications.title")}
            </Button>
            <Button
              variant={result.data?.total === 0 ? "default" : "outline"}
              disabled={busy}
              onClick={() => void create()}
            >
              {busy && !open && !deleting ? (
                <LoaderCircle className="animate-spin" aria-hidden="true" />
              ) : (
                <HugeiconsIcon icon={Add01Icon} aria-hidden="true" />
              )}
              {text("add")}
            </Button>
          </div>
        }
      >
        <CloudGrid
          singleColumn
          title={text("title")}
          {...result}
          empty={!hosts.length}
        >
          {hosts.map((host) => {
            const label =
              host.name.trim() ||
              host.report.system?.hostname?.trim() ||
              t("environmentAdmin.unnamedHost")
            const status =
              host.status === "revoked"
                ? "revoked"
                : host.status === "pending"
                  ? "pending"
                  : host.online
                    ? "online"
                    : "offline"
            const system = host.report.system
            const addresses = [
              ...new Set([
                ...(system?.public_ips ?? []),
                ...(system?.private_ips ?? []),
              ]),
            ].join(", ")
            return (
              <Card
                key={host.id}
                size="sm"
                className={cn(
                  "min-w-0",
                  !host.enabled &&
                    "bg-muted ring-gray-300 dark:bg-muted dark:ring-gray-700"
                )}
              >
                <CardHeader>
                  <div className="flex min-w-0 items-start gap-3">
                    <OSIcon name={system?.os_name} avatar />
                    <div className="min-w-0 flex-1">
                      <CardTitle className="flex min-w-0 items-center gap-2">
                        <button
                          type="button"
                          className="min-w-0 truncate text-start transition-colors hover:text-blue-600 dark:hover:text-blue-400"
                          title={label}
                          onClick={() => setChecking(host)}
                        >
                          {label}
                        </button>
                        <HostStatus status={status} />
                        {host.status === "active" && (
                          <HostUpgrade
                            host={host}
                            refresh={refresh}
                            dialog
                            badge
                          />
                        )}
                        {!host.enabled && (
                          <Badge variant="outline">{text("disabled")}</Badge>
                        )}
                      </CardTitle>
                      <CardDescription className="flex min-w-0 items-center gap-1">
                        <span className="shrink-0">
                          {system?.os_name || missingValue}
                        </span>
                        <HugeiconsIcon
                          icon={DotIcon}
                          className="size-4 shrink-0"
                          aria-hidden="true"
                        />
                        <span
                          className="truncate"
                          title={addresses || text("ipPending")}
                        >
                          {addresses || text("ipPending")}
                        </span>
                      </CardDescription>
                    </div>
                    <DropdownMenu>
                      <DropdownMenuTrigger
                        render={
                          <Button
                            aria-label={t("common.more")}
                            size="icon-sm"
                            type="button"
                            variant="ghost"
                          />
                        }
                      >
                        <HugeiconsIcon
                          icon={MoreHorizontalIcon}
                          strokeWidth={2}
                          aria-hidden="true"
                        />
                      </DropdownMenuTrigger>
                      <DropdownMenuContent align="end">
                        <DropdownMenuGroup>
                          <DropdownMenuItem
                            disabled={
                              host.enabled ||
                              host.status !== "active" ||
                              scheduling !== null ||
                              busy
                            }
                            onClick={() => void changeScheduling(host, true)}
                          >
                            <HugeiconsIcon
                              icon={PlayIcon}
                              strokeWidth={2}
                              aria-hidden="true"
                            />
                            {text("enable")}
                          </DropdownMenuItem>
                          <DropdownMenuItem
                            disabled={
                              !host.enabled ||
                              host.status !== "active" ||
                              scheduling !== null ||
                              busy
                            }
                            onClick={() => void changeScheduling(host, false)}
                          >
                            <HugeiconsIcon
                              icon={PauseIcon}
                              strokeWidth={2}
                              aria-hidden="true"
                            />
                            {text("disable")}
                          </DropdownMenuItem>
                        </DropdownMenuGroup>
                        <DropdownMenuSeparator />
                        <DropdownMenuGroup>
                          <DropdownMenuItem
                            disabled={host.status !== "active" || busy}
                            onClick={() => setConfiguring(host)}
                          >
                            <HugeiconsIcon
                              icon={Edit02Icon}
                              strokeWidth={2}
                              aria-hidden="true"
                            />
                            {t("environmentAdmin.configure")}
                          </DropdownMenuItem>
                          <DropdownMenuItem onClick={() => setChecking(host)}>
                            <Info aria-hidden="true" />
                            {t("environmentAdmin.details")}
                          </DropdownMenuItem>
                        </DropdownMenuGroup>
                        <DropdownMenuSeparator />
                        <DropdownMenuGroup>
                          <DropdownMenuItem
                            variant="destructive"
                            disabled={busy}
                            onClick={() => {
                              setDeleting(host)
                              setDeleteError("")
                            }}
                          >
                            <HugeiconsIcon
                              icon={Delete02Icon}
                              strokeWidth={2}
                              aria-hidden="true"
                            />
                            {t("environmentAdmin.targets.deleted")}
                          </DropdownMenuItem>
                        </DropdownMenuGroup>
                      </DropdownMenuContent>
                    </DropdownMenu>
                  </div>
                </CardHeader>
                <CardFooter
                  className={cn(
                    "min-w-0 flex-wrap gap-2 border-t",
                    !host.enabled && "border-gray-300 dark:border-gray-700"
                  )}
                >
                  <ResourceAuthorizationBadge
                    grants={host.grants}
                    groupNames={authorizationNames}
                    memberNames={authorizationNames}
                  />
                  {typeof host.environment_count === "number" && (
                    <Badge
                      variant="outline"
                      className="border-blue-200 bg-blue-50 tabular-nums text-blue-800 dark:border-blue-800 dark:bg-blue-950 dark:text-blue-200 [&:is(a)]:hover:bg-blue-100 [&:is(a)]:hover:text-blue-900 dark:[&:is(a)]:hover:bg-blue-900 dark:[&:is(a)]:hover:text-blue-100"
                      render={
                        <Link
                          to={`${CONSOLE_ROUTES.cloudHosts}?${new URLSearchParams({ host_id: host.id, host_name: label })}`}
                        />
                      }
                      aria-label={text("viewEnvironments", {
                        name: label,
                        count: host.environment_count,
                      })}
                      title={text("environmentCountHint")}
                    >
                      {text("environmentCountBadge", {
                        count: host.environment_count,
                      })}
                    </Badge>
                  )}
                  {host.status !== "pending" && host.architecture && (
                    <Badge
                      variant="outline"
                      className="border-violet-200 bg-violet-50 text-violet-800 dark:border-violet-800 dark:bg-violet-950 dark:text-violet-200"
                      title={text("architecture")}
                    >
                      {host.architecture}
                    </Badge>
                  )}
                  {system?.cpu && system.cpu.logical_cores > 0 && (
                    <Tooltip>
                      <Badge
                        variant="outline"
                        className="cursor-default"
                        render={
                          <TooltipTrigger render={<span />} tabIndex={0} />
                        }
                      >
                        <CircularProgress value={system.cpu.usage_percent} />
                        {text("cpuCapacityBadge", {
                          count: system.cpu.logical_cores,
                        })}
                      </Badge>
                      <TooltipContent>
                        {text("cpuUsage")}: {percent(system.cpu.usage_percent)}
                      </TooltipContent>
                    </Tooltip>
                  )}
                  {system?.memory && system.memory.total_bytes > 0 && (
                    <Tooltip>
                      <Badge
                        variant="outline"
                        className="cursor-default"
                        render={
                          <TooltipTrigger render={<span />} tabIndex={0} />
                        }
                      >
                        <CircularProgress value={usage(system.memory)} />
                        {text("memoryCapacityBadge", {
                          size: Math.ceil(
                            system.memory.total_bytes / 1024 ** 3
                          ),
                        })}
                      </Badge>
                      <TooltipContent>
                        {text("memoryUsage")}: {percent(usage(system.memory))}
                      </TooltipContent>
                    </Tooltip>
                  )}
                  {system?.disk && system.disk.total_bytes > 0 && (
                    <Tooltip>
                      <Badge
                        variant="outline"
                        className="cursor-default"
                        render={
                          <TooltipTrigger render={<span />} tabIndex={0} />
                        }
                      >
                        <CircularProgress value={usage(system.disk)} />
                        {text("diskCapacityBadge", {
                          size: Math.ceil(system.disk.total_bytes / 1024 ** 3),
                        })}
                      </Badge>
                      <TooltipContent>
                        {text("diskUsage")}: {percent(usage(system.disk))}
                      </TooltipContent>
                    </Tooltip>
                  )}
                </CardFooter>
              </Card>
            )
          })}
        </CloudGrid>
      </CloudSection>
      {managingImages && (
        <SystemImagesDialog
          hosts={result.data?.items}
          refreshHosts={refresh}
          onClose={() => setManagingImages(false)}
        />
      )}
      {managingSpecifications && (
        <SpecificationsDialog
          onClose={() => setManagingSpecifications(false)}
          onSave={() => {
            setManagingSpecifications(false)
            showToast({
              status: "success",
              title: (
                <LocalizedMessage
                  message={{ key: "environmentAdmin.specifications.saved" }}
                />
              ),
            })
          }}
        />
      )}
      {configuring && (
        <HostSetupDialog
          host={configuring}
          close={() => setConfiguring(null)}
          saved={() => {
            setConfiguring(null)
            showToast({
              status: "success",
              title: (
                <LocalizedMessage
                  message={{ key: "environmentAdmin.setupSaved" }}
                />
              ),
            })
            refresh()
            onHostSaved?.()
          }}
        />
      )}
      <Dialog
        open={!!checking}
        onOpenChange={(value) => {
          if (!value) setChecking(null)
        }}
      >
        <DialogContent
          className="flex max-h-[85vh] flex-col overflow-hidden sm:max-w-2xl"
          closeLabel={text("close")}
        >
          <DialogHeader>
            <DialogTitle>{text("details")}</DialogTitle>
          </DialogHeader>
          <ScrollArea className="-me-6 flex min-h-0 flex-1 flex-col [&_[data-slot=scroll-area-viewport]]:min-h-0">
            {detail && (
              <div className="space-y-6 pe-6">
                <section className="space-y-4 rounded-xl bg-muted/40 p-4">
                  <div className="flex items-center gap-3">
                    <OSIcon name={detail.report.system?.os_name} avatar />
                    <div className="min-w-0 flex-1">
                      <p className="break-words text-base font-semibold">
                        {displayValue(
                          detail.name.trim() ||
                            detail.report.system?.hostname?.trim() ||
                            t("environmentAdmin.unnamedHost")
                        )}
                      </p>
                      <p className="mt-1 flex flex-wrap items-center gap-1 text-xs text-muted-foreground">
                        <span>
                          {detail.report.system?.os_name || missingValue}
                        </span>
                        <HugeiconsIcon
                          icon={DotIcon}
                          className="size-4 shrink-0"
                          aria-hidden="true"
                        />
                        <span
                          className="min-w-0 truncate"
                          title={detailAddresses || "—"}
                        >
                          {detailAddresses || "—"}
                        </span>
                      </p>
                    </div>
                    <HostStatus
                      status={
                        detail.status === "revoked"
                          ? "revoked"
                          : detail.status === "pending"
                            ? "pending"
                            : detail.online
                              ? "online"
                              : "offline"
                      }
                    />
                  </div>
                </section>
                <Collapsible defaultOpen className="rounded-lg border">
                  <CollapsibleTrigger
                    type="button"
                    className="group flex w-full items-center gap-3 rounded-t-lg px-4 py-3 text-start hover:bg-accent/50 focus-visible:outline-none focus-visible:ring-[3px] focus-visible:ring-inset focus-visible:ring-ring/50"
                  >
                    <span className="font-medium">
                      {text("engineInformation")}
                    </span>
                    <HugeiconsIcon
                      icon={ArrowRight01Icon}
                      strokeWidth={2}
                      aria-hidden="true"
                      className="ms-auto size-4 transition-transform group-aria-expanded:rotate-90 [[dir=rtl]_&]:rotate-180 [[dir=rtl]_&]:group-aria-expanded:-rotate-90"
                    />
                  </CollapsibleTrigger>
                  <CollapsibleContent keepMounted className="border-t">
                    <dl className="divide-y">
                      {(
                        [
                          [
                            t("environmentAdmin.driver"),
                            hostDriver(detail.report) || text("notReported"),
                          ],
                          [
                            t("environmentAdmin.activatedAt"),
                            detail.activated_at
                              ? new Date(detail.activated_at).toLocaleString()
                              : missingValue,
                          ],
                          [
                            t("environmentAdmin.version"),
                            <span className="flex flex-wrap items-center justify-end gap-2">
                              {detail.status === "active" && (
                                <HostUpgrade
                                  key={detail.id}
                                  host={detail}
                                  refresh={refresh}
                                  dialog
                                />
                              )}
                              <span>{displayValue(detail.version || "")}</span>
                            </span>,
                          ] as const,
                        ] as const
                      ).map(([label, value]) => (
                        <div
                          key={label}
                          className={cn(
                            "flex items-center justify-between gap-4 px-4 text-sm",
                            label === t("environmentAdmin.version") &&
                              detail.status === "active" &&
                              detail.upgrade?.update_available
                              ? "py-2.5"
                              : "py-3"
                          )}
                        >
                          <dt className="shrink-0 text-muted-foreground">
                            {label}
                          </dt>
                          <dd className="min-w-0 break-all text-right">
                            {typeof value === "string"
                              ? displayValue(value)
                              : value}
                          </dd>
                        </div>
                      ))}
                    </dl>
                  </CollapsibleContent>
                </Collapsible>
                <Collapsible defaultOpen className="rounded-lg border">
                  <CollapsibleTrigger
                    type="button"
                    className="group flex w-full items-center gap-3 rounded-t-lg px-4 py-3 text-start hover:bg-accent/50 focus-visible:outline-none focus-visible:ring-[3px] focus-visible:ring-inset focus-visible:ring-ring/50"
                  >
                    <span className="font-medium">{text("resourceUsage")}</span>
                    <HugeiconsIcon
                      icon={ArrowRight01Icon}
                      strokeWidth={2}
                      aria-hidden="true"
                      className="ms-auto size-4 transition-transform group-aria-expanded:rotate-90 [[dir=rtl]_&]:rotate-180 [[dir=rtl]_&]:group-aria-expanded:-rotate-90"
                    />
                  </CollapsibleTrigger>
                  <CollapsibleContent keepMounted className="border-t">
                    <dl className="divide-y">
                      {(
                        [
                          [
                            "CPU",
                            detail.report.system?.cpu ? (
                              <ResourceUsageDetail
                                value={detail.report.system.cpu.usage_percent}
                              >
                                {text("cores", {
                                  count: detail.report.system.cpu.logical_cores,
                                })}
                              </ResourceUsageDetail>
                            ) : (
                              missingValue
                            ),
                          ],
                          [
                            text("memory"),
                            detail.report.system?.memory ? (
                              <ResourceUsageDetail
                                value={usage(detail.report.system.memory)}
                              >
                                {bytes(detail.report.system.memory.used_bytes)}{" "}
                                /{" "}
                                {bytes(detail.report.system.memory.total_bytes)}
                              </ResourceUsageDetail>
                            ) : (
                              missingValue
                            ),
                          ],
                          [
                            text("disk"),
                            detail.report.system?.disk ? (
                              <ResourceUsageDetail
                                value={usage(detail.report.system.disk)}
                              >
                                {bytes(detail.report.system.disk.used_bytes)} /{" "}
                                {bytes(detail.report.system.disk.total_bytes)}
                              </ResourceUsageDetail>
                            ) : (
                              missingValue
                            ),
                          ],
                          [
                            text("networkThroughput"),
                            detail.report.system?.network ? (
                              <span className="inline-flex flex-wrap items-center justify-end gap-1">
                                <span>
                                  {text("receiveRate")}{" "}
                                  {displayValue(
                                    rate(
                                      detail.report.system?.network
                                        ?.receive_bytes_per_second
                                    )
                                  )}
                                </span>
                                <HugeiconsIcon
                                  icon={DotIcon}
                                  className="size-4 shrink-0 text-muted-foreground"
                                  aria-hidden="true"
                                />
                                <span>
                                  {text("transmitRate")}{" "}
                                  {displayValue(
                                    rate(
                                      detail.report.system?.network
                                        ?.transmit_bytes_per_second
                                    )
                                  )}
                                </span>
                              </span>
                            ) : (
                              missingValue
                            ),
                          ],
                          [
                            text("diskThroughput"),
                            detail.report.system?.disk_io ? (
                              <span className="inline-flex flex-wrap items-center justify-end gap-1">
                                <span>
                                  {text("readRate")}{" "}
                                  {displayValue(
                                    rate(
                                      detail.report.system?.disk_io
                                        ?.read_bytes_per_second
                                    )
                                  )}
                                </span>
                                <HugeiconsIcon
                                  icon={DotIcon}
                                  className="size-4 shrink-0 text-muted-foreground"
                                  aria-hidden="true"
                                />
                                <span>
                                  {text("writeRate")}{" "}
                                  {displayValue(
                                    rate(
                                      detail.report.system?.disk_io
                                        ?.write_bytes_per_second
                                    )
                                  )}
                                </span>
                              </span>
                            ) : (
                              missingValue
                            ),
                          ],
                        ] as const
                      ).map(([label, value]) => (
                        <div
                          key={label}
                          className="flex items-center justify-between gap-4 px-4 py-3 text-sm"
                        >
                          <dt className="shrink-0 text-muted-foreground">
                            {label}
                          </dt>
                          <dd className="min-w-0 break-all text-right tabular-nums">
                            {typeof value === "string"
                              ? displayValue(value)
                              : value}
                          </dd>
                        </div>
                      ))}
                    </dl>
                  </CollapsibleContent>
                </Collapsible>
                <Collapsible defaultOpen className="rounded-lg border">
                  <CollapsibleTrigger
                    type="button"
                    className="group flex w-full items-center gap-3 rounded-t-lg px-4 py-3 text-start hover:bg-accent/50 focus-visible:outline-none focus-visible:ring-[3px] focus-visible:ring-inset focus-visible:ring-ring/50"
                  >
                    <span className="font-medium">{text("systemDetails")}</span>
                    <HugeiconsIcon
                      icon={ArrowRight01Icon}
                      strokeWidth={2}
                      aria-hidden="true"
                      className="ms-auto size-4 transition-transform group-aria-expanded:rotate-90 [[dir=rtl]_&]:rotate-180 [[dir=rtl]_&]:group-aria-expanded:-rotate-90"
                    />
                  </CollapsibleTrigger>
                  <CollapsibleContent keepMounted className="border-t">
                    <dl className="divide-y">
                      {(
                        [
                          [
                            text("hostname"),
                            detail.report.system?.hostname || missingValue,
                          ],
                          [
                            text("system"),
                            detail.report.system?.os_name &&
                            detail.report.system.os_name.toLowerCase() !==
                              "linux"
                              ? detail.report.system.os_name
                              : missingValue,
                          ],
                          [
                            text("kernel"),
                            detail.report.system?.kernel_version ||
                              missingValue,
                          ],
                          [
                            text("architecture"),
                            detail.status === "pending"
                              ? missingValue
                              : detail.architecture || missingValue,
                          ],
                          [
                            text("cpuModel"),
                            detail.report.system?.cpu?.model || missingValue,
                          ],
                          [
                            text("privateIP"),
                            detail.report.system?.private_ips?.join(", ") ||
                              missingValue,
                          ],
                          [
                            text("publicIP"),
                            detail.report.system?.public_ips?.join(", ") ||
                              missingValue,
                          ],
                          [
                            text("dataDir"),
                            detail.report.system?.disk?.path || missingValue,
                          ],
                        ] as const
                      ).map(([label, value]) => (
                        <div
                          key={label}
                          className="flex items-center justify-between gap-4 px-4 py-3 text-sm"
                        >
                          <dt className="shrink-0 text-muted-foreground">
                            {label}
                          </dt>
                          <dd className="min-w-0 break-all text-right">
                            {typeof value === "string"
                              ? displayValue(value)
                              : value}
                          </dd>
                        </div>
                      ))}
                    </dl>
                  </CollapsibleContent>
                </Collapsible>
              </div>
            )}
          </ScrollArea>
          {detail && (
            <DialogFooter className="shrink-0 items-center sm:justify-between">
              <p className="text-xs text-muted-foreground">
                {text("reportTime")}
                {"："}
                {detail.last_seen_at ? (
                  <time
                    dateTime={detail.last_seen_at}
                    title={new Date(detail.last_seen_at).toLocaleString()}
                  >
                    <ReportAge
                      key={detail.last_seen_at}
                      value={detail.last_seen_at}
                      formatter={relativeFormatter}
                    />
                  </time>
                ) : (
                  missingValue
                )}
              </p>
              <div className="flex items-center gap-2">
                {detail.status === "pending" && (
                  <HostCommand
                    host={detail}
                    refresh={refresh}
                    onRenewed={(value) => {
                      setChecking((current) =>
                        current
                          ? {
                              ...current,
                              id: value.host_id,
                              version: value.version,
                            }
                          : current
                      )
                    }}
                  />
                )}
                <Button size="sm" onClick={() => setChecking(null)}>
                  {text("close")}
                </Button>
              </div>
            </DialogFooter>
          )}
        </DialogContent>
      </Dialog>
      <Dialog open={open} onOpenChange={close}>
        <DialogContent
          className="max-h-[90dvh] min-w-0 overflow-y-auto [&>*]:min-w-0"
          closeLabel={text("close")}
        >
          <DialogHeader>
            <DialogTitle>{text("add")}</DialogTitle>
            <DialogDescription className="text-balance leading-relaxed">
              {text(
                enrollment
                  ? "commandHint"
                  : resources
                    ? "resourceHint"
                    : "installHint"
              )}
            </DialogDescription>
          </DialogHeader>
          {formError && (
            <p role="alert" className="text-sm text-destructive">
              {translateMessage(t, formError)}
            </p>
          )}
          {enrollment ? (
            <div className="space-y-4">
              <figure className="min-w-0 space-y-2">
                <figcaption className="text-sm font-medium">
                  {text("command")}
                </figcaption>
                <pre className="whitespace-pre-wrap break-all rounded-lg bg-muted p-3 font-mono text-xs leading-relaxed">
                  <code className="select-all">
                    {expired ? "" : enrollment.command}
                  </code>
                </pre>
              </figure>
              <DialogFooter className="flex-row flex-wrap items-center">
                <p
                  role="status"
                  className={
                    expired
                      ? "text-sm text-destructive"
                      : "text-sm text-muted-foreground"
                  }
                >
                  {expired
                    ? text("commandExpired")
                    : text("expiresInMinutes", { count: minutesRemaining })}
                </p>
                <div className="ms-auto flex items-center gap-2">
                  <Button variant="outline" onClick={() => close(false)}>
                    {text("close")}
                  </Button>
                  <Button disabled={expired} onClick={() => void copy()}>
                    {text("copy")}
                  </Button>
                </div>
              </DialogFooter>
            </div>
          ) : (
            <div className="space-y-4">
              {resources && (
                <div className="min-w-0 space-y-3 break-words text-sm">
                  <HostResourceTrace resources={resources} />
                  {resources.mode === "offline" &&
                    resources.state !== "preparing" && (
                      <>
                        <p>
                          {text(
                            resources.package
                              ? "resourcesLegacy"
                              : "resourcesOffline"
                          )}
                        </p>
                        {resources.package && (
                          <code className="break-all">{resources.package}</code>
                        )}
                        {resources.package && !!resources.downloads?.length && (
                          <p>{text("resourcesRuntimeSupplement")}</p>
                        )}
                        {resources.downloads?.map((item) => (
                          <div
                            key={item.component + (item.arch ?? "")}
                            className="min-w-0 space-y-1 rounded-lg border p-3"
                          >
                            <div className="flex flex-wrap items-center justify-between gap-2">
                              <span className="font-medium" dir="ltr">
                                {item.component === "engine"
                                  ? "Engine"
                                  : "runtime"}{" "}
                                {item.version} {item.arch}
                                {item.size ? " · " + bytes(item.size) : ""}
                              </span>
                              <Button
                                variant="outline"
                                size="sm"
                                onClick={() => void copy(item.url)}
                              >
                                {text("copyResourceURL")}
                              </Button>
                            </div>
                            <div
                              className="space-y-1 break-all font-mono text-xs"
                              dir="ltr"
                            >
                              <p className="select-all">{item.name}</p>
                              <p className="select-all text-muted-foreground">
                                {item.url}
                              </p>
                              <p>
                                SHA-256:{" "}
                                <span className="select-all">
                                  {item.sha256}
                                </span>
                              </p>
                            </div>
                          </div>
                        ))}
                        <code
                          dir="ltr"
                          className="block select-all break-all rounded-lg bg-muted p-3 text-xs"
                        >
                          {hostImportCommand(resources)}
                        </code>
                        <div className="flex flex-wrap gap-2">
                          <Button
                            variant="outline"
                            size="sm"
                            disabled={!hostImportCommand(resources)}
                            onClick={() =>
                              void copy(hostImportCommand(resources))
                            }
                          >
                            {text("copy")}
                          </Button>
                        </div>
                      </>
                    )}
                </div>
              )}
              {busy && (
                <p role="status" className="text-sm text-muted-foreground">
                  {text(resources ? "loading" : "creating")}
                </p>
              )}
              <DialogFooter>
                <Button
                  variant="outline"
                  disabled={busy}
                  onClick={() => close(false)}
                >
                  {text("close")}
                </Button>
                {!busy &&
                  resources?.state !== "preparing" &&
                  (resources?.mode === "online" &&
                  ["missing", "failed"].includes(resources.state) ? (
                    <Button onClick={() => void create(true)}>
                      {resources.state === "failed" ? (
                        <>
                          <RotateCw
                            data-icon="inline-start"
                            aria-hidden="true"
                          />
                          {text("retry")}
                        </>
                      ) : (
                        <>
                          <Download
                            data-icon="inline-start"
                            aria-hidden="true"
                          />
                          {text("resourcesDownload")}
                        </>
                      )}
                    </Button>
                  ) : (
                    <Button onClick={() => void create()}>
                      {text(
                        resources?.mode === "offline"
                          ? "resourcesRecheck"
                          : "retry"
                      )}
                    </Button>
                  ))}
              </DialogFooter>
            </div>
          )}
        </DialogContent>
      </Dialog>
      <AlertDialog
        open={!!deleting}
        onOpenChange={(value) => {
          if (!value && !busy) setDeleting(null)
        }}
      >
        <AlertDialogContent>
          <AlertDialogHeader>
            <AlertDialogTitle>
              {text("delete")}：
              {deleting?.name.trim() ||
                deleting?.report.system?.hostname?.trim() ||
                t("environmentAdmin.unnamedHost")}
            </AlertDialogTitle>
          </AlertDialogHeader>
          <AlertDialogDescription>{text("deleteHint")}</AlertDialogDescription>
          {deleteError && (
            <p role="alert" className="text-sm text-destructive">
              {translateMessage(t, deleteError)}
            </p>
          )}
          <AlertDialogFooter>
            <Button
              variant="outline"
              disabled={busy}
              onClick={() => setDeleting(null)}
            >
              {text("cancel")}
            </Button>
            <Button
              variant="destructive"
              disabled={busy}
              onClick={() => void deleteHost()}
            >
              {busy ? text("processing") : text("delete")}
            </Button>
          </AlertDialogFooter>
        </AlertDialogContent>
      </AlertDialog>
    </>
  )
}
