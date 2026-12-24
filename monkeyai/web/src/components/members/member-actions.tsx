import {
  Delete02Icon,
  MoreHorizontalIcon,
  PowerIcon,
  PowerOffIcon,
  ResetPasswordIcon,
  UserRoundCogIcon,
  UserRoundIcon,
  ViewIcon,
} from "@hugeicons/core-free-icons"
import { HugeiconsIcon } from "@hugeicons/react"
import { useTranslation } from "react-i18next"

import { Button } from "@/components/ui/button"
import {
  DropdownMenu,
  DropdownMenuContent,
  DropdownMenuGroup,
  DropdownMenuItem,
  DropdownMenuTrigger,
} from "@/components/ui/dropdown-menu"

export type MemberActionUser = {
  id: string
  name: string
  email: string
  avatar_url?: string | null
  role: "admin" | "user"
  status: "active" | "disabled"
}

export function MemberActions({
  user,
  savingID,
  currentUserID,
  disabled,
  onViewDetails,
  onToggleStatus,
  onToggleRole,
  onResetPassword,
  onDelete,
}: {
  user: MemberActionUser
  savingID: string
  currentUserID?: string
  disabled?: boolean
  onViewDetails: (userID: string) => void
  onToggleStatus: (user: MemberActionUser) => void
  onToggleRole: (user: MemberActionUser) => void
  onResetPassword: (user: MemberActionUser) => void
  onDelete: (user: MemberActionUser) => void
}) {
  const { t } = useTranslation()
  const isCurrentUser = user.id === currentUserID

  return (
    <DropdownMenu>
      <DropdownMenuTrigger
        render={
          <Button
            type="button"
            variant="ghost"
            size="icon-sm"
            className="row-action"
            disabled={disabled || savingID === user.id}
            aria-label={t("pages.membersAndGroups.memberActions", {
              member: user.name,
            })}
          />
        }
      >
        <HugeiconsIcon icon={MoreHorizontalIcon} strokeWidth={2} />
      </DropdownMenuTrigger>
      <DropdownMenuContent align="end" className="min-w-40">
        <DropdownMenuGroup>
          <DropdownMenuItem onClick={() => onViewDetails(user.id)}>
            <HugeiconsIcon icon={ViewIcon} strokeWidth={2} />
            {t("pages.membersAndGroups.viewDetails")}
          </DropdownMenuItem>
          <DropdownMenuItem
            disabled={isCurrentUser}
            onClick={() => onToggleStatus(user)}
          >
            <HugeiconsIcon
              icon={user.status === "disabled" ? PowerIcon : PowerOffIcon}
              strokeWidth={2}
            />
            {t(
              user.status === "disabled"
                ? "pages.membersAndGroups.enableMember"
                : "pages.membersAndGroups.disableMember"
            )}
          </DropdownMenuItem>
          <DropdownMenuItem onClick={() => onResetPassword(user)}>
            <HugeiconsIcon icon={ResetPasswordIcon} strokeWidth={2} />
            {t("pages.membersAndGroups.resetPassword")}
          </DropdownMenuItem>
          <DropdownMenuItem
            disabled={isCurrentUser}
            onClick={() => onToggleRole(user)}
          >
            <HugeiconsIcon
              icon={user.role === "admin" ? UserRoundIcon : UserRoundCogIcon}
              strokeWidth={2}
            />
            {t(
              user.role === "admin"
                ? "pages.membersAndGroups.removeAdministrator"
                : "pages.membersAndGroups.makeAdministrator"
            )}
          </DropdownMenuItem>
          <DropdownMenuItem
            variant="destructive"
            disabled={isCurrentUser}
            onClick={() => onDelete(user)}
          >
            <HugeiconsIcon icon={Delete02Icon} strokeWidth={2} />
            {t("pages.membersAndGroups.deleteMember")}
          </DropdownMenuItem>
        </DropdownMenuGroup>
      </DropdownMenuContent>
    </DropdownMenu>
  )
}
