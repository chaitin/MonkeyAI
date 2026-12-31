import { ContentSkeleton } from "@/components/content-skeleton"
import { Fragment, useEffect, useState } from "react"
import {
  ChevronDownIcon,
  EllipsisIcon,
  RotateCcwIcon,
  Trash2Icon,
  UploadIcon,
} from "lucide-react"
import { useTranslation } from "react-i18next"
import { useAppToast } from "@/components/animated-toast-provider"
import { ObjectStorageSettings } from "@/components/object-storage-settings"
import { ResourceImportDialog } from "@/components/resource-import-dialog"
import { SettingsGroup, SettingsActionRow } from "@/components/settings-group"
import {
  AlertDialog,
  AlertDialogAction,
  AlertDialogCancel,
  AlertDialogContent,
  AlertDialogDescription,
  AlertDialogFooter,
  AlertDialogHeader,
  AlertDialogTitle,
} from "@/components/ui/alert-dialog"
import { Badge } from "@/components/ui/badge"
import { Button } from "@/components/ui/button"
import {
  Collapsible,
  CollapsibleContent,
  CollapsibleTrigger,
} from "@/components/ui/collapsible"
import {
  DropdownMenu,
  DropdownMenuContent,
  DropdownMenuItem,
  DropdownMenuSeparator,
  DropdownMenuTrigger,
} from "@/components/ui/dropdown-menu"
import {
  Item,
  ItemActions,
  ItemContent,
  ItemDescription,
  ItemGroup,
  ItemSeparator,
  ItemTitle,
} from "@/components/ui/item"
import {
  Popover,
  PopoverContent,
  PopoverTitle,
  PopoverTrigger,
} from "@/components/ui/popover"
import {
  Select,
  SelectContent,
  SelectItem,
  SelectTrigger,
  SelectValue,
} from "@/components/ui/select"
import { api, ApiError } from "@/lib/api"
import {
  clientPlatform,
  distributionBase,
  type ClientPreview,
} from "@/lib/client-distribution"
import { TABLE_DATE_TIME_OPTIONS } from "@/lib/date-time"

type Storage = ClientPreview["destination"]
type Source = "online" | Storage
type Release = {
  id: string
  version: string
  created_at: string
  storage_kind: Storage | "unknown"
  targets: string[]
}
type State = {
  mode: "online" | "offline"
  revision: number
  active: string
  version: string
  storage_kind: Storage
  releases?: Release[]
}
type Pending = { action: "rollback" | "delete"; release: Release }

const sources = ["online", "instance", "oss"] as const

function releaseDate(release: Release, language: string) {
  return new Date(release.created_at).toLocaleString(
    language,
    TABLE_DATE_TIME_OPTIONS
  )
}

function ReleaseRow({
  release,
  status,
  disabled,
  onAction,
}: {
  release: Release
  status?: "active" | "pendingVersion"
  disabled: boolean
  onAction: (action: "rollback" | "delete") => void
}) {
  const { t, i18n } = useTranslation()
  const date = releaseDate(release, i18n.language)
  const identity = `${release.version} · ${date}`
  const platforms = t("distributionUi.platformCount", {
    count: release.targets.length,
  })

  return (
    <Item size="sm" role="listitem">
      <ItemContent className="min-w-min basis-32">
        <ItemTitle className="max-w-full flex-wrap break-all">
          <bdi>{release.version}</bdi>
          {status && (
            <Badge
              variant={status === "active" ? "successOutline" : "secondary"}
            >
              {t("distributionUi." + status)}
            </Badge>
          )}
        </ItemTitle>
        <ItemDescription className="line-clamp-none text-xs">
          <time dateTime={release.created_at} className="tabular-nums">
            {date}
          </time>
          {" · "}
          {t("distributionUi." + release.storage_kind)}
        </ItemDescription>
      </ItemContent>
      <ItemActions className={status ? "pe-10" : undefined}>
        {release.targets.length > 0 && (
          <Popover>
            <PopoverTrigger
              render={<Button variant="secondary" size="sm" />}
              aria-label={`${platforms} · ${identity}`}
            >
              {platforms}
              <ChevronDownIcon data-icon="inline-end" />
            </PopoverTrigger>
            <PopoverContent align="end">
              <PopoverTitle>
                <bdi>{release.version}</bdi> · {platforms}
              </PopoverTitle>
              <div className="flex flex-wrap gap-1.5">
                {release.targets.map((target) => (
                  <Badge key={target} variant="outline">
                    <bdi>{clientPlatform(target)}</bdi>
                  </Badge>
                ))}
              </div>
            </PopoverContent>
          </Popover>
        )}
        {!status && (
          <DropdownMenu>
            <DropdownMenuTrigger
              disabled={disabled}
              render={<Button variant="ghost" size="icon-sm" />}
              aria-label={`${t("common.more")} · ${identity}`}
            >
              <EllipsisIcon />
            </DropdownMenuTrigger>
            <DropdownMenuContent align="end">
              <DropdownMenuItem onClick={() => onAction("rollback")}>
                <RotateCcwIcon />
                {t("distributionUi.rollback")}
              </DropdownMenuItem>
              <DropdownMenuSeparator />
              <DropdownMenuItem
                variant="destructive"
                onClick={() => onAction("delete")}
              >
                <Trash2Icon />
                {t("distributionUi.delete")}
              </DropdownMenuItem>
            </DropdownMenuContent>
          </DropdownMenu>
        )}
      </ItemActions>
    </Item>
  )
}

export function ClientDistributionSettings() {
  const { t, i18n } = useTranslation()
  const { showToast } = useAppToast()
  const l = (key: string) => t("distributionUi." + key)
  const [state, setState] = useState<State | null>(null)
  const [draft, setDraft] = useState<Source | null>(() =>
    window.location.hash === "#object-storage" ? "oss" : null
  )
  const [reload, refresh] = useState(0)
  const [busy, setBusy] = useState(false)
  const [error, setError] = useState("")
  const [importing, setImporting] = useState<Storage | null>(null)
  const [pending, setPending] = useState<Pending | null>(null)
  const [selectedRelease, setSelectedRelease] = useState<string | null>(null)
  const [limit, setLimit] = useState(5)
  const [historyOpen, setHistoryOpen] = useState(false)
  const allReleases = state?.releases ?? []
  const active = allReleases.find((item) => item.id === state?.active)
  // 顶层 storage_kind 是导入默认值，更新源由生效包的存储位置决定。
  const current =
    state?.mode === "offline" ? (active?.storage_kind ?? "unknown") : "online"
  const source = draft ?? current
  const changed = source !== current
  const needsStorage = source === "oss" && state?.storage_kind !== "oss"
  const showVersion = source !== "online" && !needsStorage
  const releases = showVersion
    ? allReleases.filter((item) => item.storage_kind === source)
    : []
  const chooseVersion =
    changed && releases.length > 0 && active?.storage_kind === "unknown"
  const target = chooseVersion
    ? releases.find((item) => item.id === selectedRelease)
    : (releases.find((item) => item.id === state?.active) ?? releases[0])
  const modeLocked = source !== "online" && !target
  const reloadState = () => {
    setError("")
    setSelectedRelease(null)
    setState(null)
    refresh((n) => n + 1)
  }

  useEffect(() => {
    if (window.location.hash === "#distribution")
      document
        .getElementById("distribution")
        ?.scrollIntoView({ block: "start" })
    const c = new AbortController()
    void api<State>(distributionBase + "/", { signal: c.signal })
      .then((s) => {
        if (!c.signal.aborted) setState(s)
      })
      .catch((e) => {
        if (!c.signal.aborted) setError(e.message)
      })
    return () => c.abort()
  }, [reload])

  async function change(command: Pending | "mode") {
    if (!state || busy || (command === "mode" && modeLocked)) return
    setBusy(true)
    const revision = state.revision
    try {
      if (command === "mode") {
        await api(distributionBase + "/mode", {
          method: "PATCH",
          body: JSON.stringify({
            mode: source === "online" ? "online" : "offline",
            target: target?.id,
            revision,
          }),
        })
      } else if (command.action === "rollback") {
        await api(distributionBase + "/rollback", {
          method: "POST",
          body: JSON.stringify({ target: command.release.id, revision }),
        })
      } else {
        await api(
          distributionBase +
            "/releases/" +
            encodeURIComponent(command.release.id) +
            "?revision=" +
            revision,
          { method: "DELETE" }
        )
      }
      showToast({
        status: "success",
        title: l(
          command === "mode"
            ? "saved"
            : command.action === "rollback"
              ? "rolledBack"
              : "deleted"
        ),
      })
      setDraft(null)
      reloadState()
    } catch (e) {
      showToast({ status: "error", title: (e as Error).message })
      if (e instanceof ApiError && e.status === 412) {
        setDraft(null)
        reloadState()
      }
    } finally {
      setBusy(false)
      setPending(null)
    }
  }

  return (
    <SettingsGroup
      id="client-distribution"
      title={l("title")}
      description={l("sourceHint")}
      actions={
        state &&
        (source === "instance" || source === "oss") && (
          <Button
            size="sm"
            disabled={busy || needsStorage}
            onClick={() => setImporting(source)}
          >
            <UploadIcon data-icon="inline-start" />
            {l("importPackage")}
          </Button>
        )
      }
    >
      {state && (
        <Collapsible open={historyOpen} onOpenChange={setHistoryOpen}>
          <ItemGroup className="block">
            <SettingsActionRow
              label={<label htmlFor="dist-mode">{l("mode")}</label>}
            >
              <Select<Source>
                value={source === "unknown" ? null : source}
                disabled={busy}
                onValueChange={(v) => {
                  setHistoryOpen(false)
                  setLimit(5)
                  setSelectedRelease(null)
                  setDraft(v === current ? null : v)
                }}
              >
                <SelectTrigger id="dist-mode" size="sm">
                  <SelectValue placeholder={l("selectSource")}>
                    {source === "unknown" ? undefined : l(source)}
                  </SelectValue>
                </SelectTrigger>
                <SelectContent>
                  {sources.map((v) => (
                    <SelectItem key={v} value={v}>
                      {l(v)}
                    </SelectItem>
                  ))}
                </SelectContent>
              </Select>
              {changed && current === "unknown" && (
                <Button
                  size="sm"
                  variant="ghost"
                  disabled={busy}
                  onClick={() => {
                    setSelectedRelease(null)
                    setDraft(null)
                  }}
                >
                  {l("cancel")}
                </Button>
              )}
              {changed && (
                <Button
                  size="sm"
                  variant="secondary"
                  disabled={busy || modeLocked}
                  onClick={() => void change("mode")}
                >
                  {l("save")}
                </Button>
              )}
            </SettingsActionRow>
            {source === "oss" && (
              <>
                <ItemSeparator />
                <ObjectStorageSettings
                  disabled={busy}
                  onChanged={reloadState}
                />
              </>
            )}
            {showVersion && (
              <>
                <ItemSeparator />
                <SettingsActionRow
                  label={l(changed ? "pendingVersion" : "current")}
                  description={
                    changed ? (
                      <span role="status">
                        {target
                          ? t("distributionUi.switchTo", {
                              version: target.version,
                            })
                          : !chooseVersion && l("importFirst")}
                      </span>
                    ) : (
                      <bdi className="break-all tabular-nums">
                        {state.version || l("none")}
                      </bdi>
                    )
                  }
                >
                  {chooseVersion && (
                    <Select
                      value={target?.id ?? null}
                      disabled={busy}
                      onValueChange={setSelectedRelease}
                    >
                      <SelectTrigger aria-label={l("selectVersion")} size="sm">
                        <SelectValue placeholder={l("selectVersion")}>
                          {target?.version}
                        </SelectValue>
                      </SelectTrigger>
                      <SelectContent>
                        {releases.map((release) => (
                          <SelectItem key={release.id} value={release.id}>
                            {release.version} ·{" "}
                            {releaseDate(release, i18n.language)}
                          </SelectItem>
                        ))}
                      </SelectContent>
                    </Select>
                  )}
                  {releases.length > 0 && (
                    <CollapsibleTrigger
                      render={<Button size="sm" variant="secondary" />}
                    >
                      {l("history")}
                      <span className="tabular-nums">({releases.length})</span>
                      <ChevronDownIcon
                        data-icon="inline-end"
                        className={historyOpen ? "rotate-180" : undefined}
                      />
                    </CollapsibleTrigger>
                  )}
                </SettingsActionRow>
              </>
            )}
          </ItemGroup>
          {releases.length > 0 && (
            <CollapsibleContent className="space-y-3 pt-3">
              <ItemSeparator />
              <ItemGroup className="block" aria-label={l("history")}>
                {releases.slice(0, limit).map((release, index) => (
                  <Fragment key={release.id}>
                    {index > 0 && <ItemSeparator />}
                    <ReleaseRow
                      release={release}
                      status={
                        release.id !== target?.id
                          ? undefined
                          : changed
                            ? "pendingVersion"
                            : "active"
                      }
                      disabled={busy || changed}
                      onAction={(action) => setPending({ action, release })}
                    />
                  </Fragment>
                ))}
              </ItemGroup>
              {releases.length > limit && (
                <Button
                  className="w-full"
                  size="sm"
                  variant="ghost"
                  onClick={() => setLimit(limit + 5)}
                >
                  {t("common.more")}
                </Button>
              )}
            </CollapsibleContent>
          )}
        </Collapsible>
      )}
      {!state && !error && (
        <ContentSkeleton label={l("loading")} />
      )}
      {error && (
        <ItemGroup>
          <SettingsActionRow
            label={
              <span role="alert" className="text-destructive">
                {error}
              </span>
            }
          >
            <Button variant="secondary" size="sm" onClick={reloadState}>
              {t("statistics.retry")}
            </Button>
          </SettingsActionRow>
        </ItemGroup>
      )}
      {importing && (
        <ResourceImportDialog
          initialUpload={null}
          clientDestination={importing}
          onClose={() => setImporting(null)}
          onChanged={reloadState}
          onImported={(notice = "published") => {
            setImporting(null)
            showToast({ status: "success", title: l(notice) })
            reloadState()
          }}
        />
      )}
      <AlertDialog
        open={!!pending}
        onOpenChange={(open) => {
          if (!open && !busy) setPending(null)
        }}
      >
        <AlertDialogContent>
          <AlertDialogHeader>
            <AlertDialogTitle>{pending && l(pending.action)}</AlertDialogTitle>
          </AlertDialogHeader>
          <AlertDialogDescription>
            {pending &&
              t(
                pending.action === "delete"
                  ? "distributionUi.deleteConfirm"
                  : "distributionUi.rollbackConfirm",
                {
                  version: pending.release.version,
                  date: releaseDate(pending.release, i18n.language),
                  source: l(pending.release.storage_kind),
                }
              )}
          </AlertDialogDescription>
          <AlertDialogFooter>
            <AlertDialogCancel disabled={busy}>{l("cancel")}</AlertDialogCancel>
            <AlertDialogAction
              loading={busy}
              disabled={busy}
              variant={
                pending?.action === "rollback" ? "default" : "destructive"
              }
              onClick={() => pending && void change(pending)}
            >
              {pending && l(pending.action)}
            </AlertDialogAction>
          </AlertDialogFooter>
        </AlertDialogContent>
      </AlertDialog>
    </SettingsGroup>
  )
}
