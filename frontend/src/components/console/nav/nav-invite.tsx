import * as React from "react"
import { Copy, UserPlus } from "lucide-react"
import { toast } from "sonner"
import dayjs from "dayjs"
import { useTranslation } from "react-i18next"

import type { DomainInvitationItem } from "@/api/Api"
import { Avatar, AvatarFallback, AvatarImage } from "@/components/ui/avatar"
import { Button } from "@/components/ui/button"
import {
  Dialog,
  DialogContent,
  DialogDescription,
  DialogHeader,
  DialogTitle,
} from "@/components/ui/dialog"
import { Input } from "@/components/ui/input"
import { SidebarMenu, SidebarMenuButton, SidebarMenuItem } from "@/components/ui/sidebar"
import { Spinner } from "@/components/ui/spinner"
import { useCommonData } from "@/components/console/data-provider"
import { apiRequest } from "@/utils/requestUtils"
import {
  markPointsActivityOpened,
  POINTS_ACTIVITY_STORAGE_KEYS,
  shouldHidePointsActivity,
} from "./points-activity-visibility"

export default function NavInvite() {
  const { t } = useTranslation()
  const { user } = useCommonData()
  const [hidden, setHidden] = React.useState(() => shouldHidePointsActivity(POINTS_ACTIVITY_STORAGE_KEYS.invite))
  const [open, setOpen] = React.useState(false)
  const [invitations, setInvitations] = React.useState<DomainInvitationItem[]>([])
  const [invitationCount, setInvitationCount] = React.useState(0)
  const [isInvitationsLoading, setIsInvitationsLoading] = React.useState(false)
  const [hasLoadedInvitations, setHasLoadedInvitations] = React.useState(false)
  const invitationLink = `https://monkeycode-ai.com/?ic=${user.id || ""}`

  const getInvitationInitial = (name?: string) => name?.trim().charAt(0).toUpperCase() || "?"
  const formatInvitationTime = (timestamp?: number) => {
    if (!timestamp) {
      return t("consoleShell.rewards.invite.unknownRegistrationTime")
    }

    const parsed = dayjs.unix(timestamp)
    return parsed.isValid()
      ? t("consoleShell.rewards.invite.registeredAgo", { time: parsed.fromNow() })
      : t("consoleShell.rewards.invite.unknownRegistrationTime")
  }

  const fetchInvitations = React.useCallback(async () => {
    setIsInvitationsLoading(true)
    await apiRequest("v1UsersInvitationsList", {
      page: 1,
      size: 20,
    }, [], (resp) => {
      if (resp.code === 0) {
        const items = resp.data?.items || []
        setInvitations(items)
        setInvitationCount(resp.data?.count || items.length)
        setHasLoadedInvitations(true)
      } else {
        toast.error(resp.message || t("consoleShell.rewards.invite.fetchFailed"))
      }
    })
    setHasLoadedInvitations(true)
    setIsInvitationsLoading(false)
  }, [t])

  React.useEffect(() => {
    if (!open) {
      return
    }

    fetchInvitations()
  }, [fetchInvitations, open])

  const handleCopyInvitationLink = async () => {
    try {
      await navigator.clipboard.writeText(invitationLink)
      toast.success(t("consoleShell.rewards.invite.copySuccess"))
    } catch {
      toast.error(t("consoleShell.rewards.invite.copyFailed"))
    }
  }

  const handleOpenInviteDialog = () => {
    markPointsActivityOpened(POINTS_ACTIVITY_STORAGE_KEYS.invite)
    setHidden(true)
    setOpen(true)
  }

  if (hidden && !open) {
    return null
  }

  return (
    <>
      {!hidden && (
        <SidebarMenu>
          <SidebarMenuItem>
            <SidebarMenuButton
              tooltip={t("consoleShell.rewards.invite.title")}
              onClick={handleOpenInviteDialog}
            >
              <UserPlus className="size-4" />
              <span className="truncate font-medium">{t("consoleShell.rewards.invite.title")}</span>
            </SidebarMenuButton>
          </SidebarMenuItem>
        </SidebarMenu>
      )}
      <Dialog open={open} onOpenChange={setOpen}>
        <DialogContent className="sm:max-w-lg">
          <DialogHeader>
            <DialogTitle>{t("consoleShell.rewards.invite.title")}</DialogTitle>
            <DialogDescription>
              {t("consoleShell.rewards.invite.description")}
            </DialogDescription>
          </DialogHeader>
          <div className="flex gap-2">
            <Input value={invitationLink} readOnly />
            <Button variant="outline" onClick={handleCopyInvitationLink}>
              <Copy className="size-4" />
              {t("consoleShell.rewards.invite.copy")}
            </Button>
          </div>
          <div className="rounded-md border">
            <div className="flex items-center justify-between border-b px-3 py-2">
              <div className="text-sm font-medium">{t("consoleShell.rewards.invite.invitedCount", { count: invitationCount.toLocaleString() })}</div>
              <div className="text-xs text-muted-foreground">{t("consoleShell.rewards.invite.maxVisible")}</div>
            </div>
            <div className="max-h-64 overflow-y-auto p-2">
              {isInvitationsLoading || !hasLoadedInvitations ? (
                <div className="flex items-center justify-center py-6 text-sm text-muted-foreground">
                  <Spinner />
                  <span className="ml-2">{t("consoleShell.rewards.invite.loading")}</span>
                </div>
              ) : invitations.length > 0 ? (
                <div className="space-y-2">
                  {invitations.map((invitation) => (
                    <div
                      key={invitation.id || `${invitation.name || "unknown"}-${invitation.invited_at || 0}`}
                      className="flex items-center justify-between gap-3 rounded-md px-2 py-2 hover:bg-muted/50"
                    >
                      <div className="flex min-w-0 items-center gap-3">
                        <Avatar className="size-8">
                          <AvatarImage src={invitation.avatar_url} alt={invitation.name || t("consoleShell.rewards.invite.avatarAlt")} />
                          <AvatarFallback>{getInvitationInitial(invitation.name)}</AvatarFallback>
                        </Avatar>
                        <div className="min-w-0">
                          <div className="truncate text-sm font-medium">
                            {invitation.name || t("consoleShell.rewards.invite.unnamedUser")}
                          </div>
                          <div className="text-xs text-muted-foreground">
                            {formatInvitationTime(invitation.invited_at)}
                          </div>
                        </div>
                      </div>
                    </div>
                  ))}
                </div>
              ) : (
                <div className="py-6 text-center text-sm text-muted-foreground">
                  {t("consoleShell.rewards.invite.empty")}
                </div>
              )}
            </div>
          </div>
        </DialogContent>
      </Dialog>
    </>
  )
}
