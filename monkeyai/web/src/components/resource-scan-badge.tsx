import { useTranslation } from "react-i18next"
import { Badge } from "@/components/ui/badge"
import {
  Tooltip,
  TooltipContent,
  TooltipTrigger,
} from "@/components/ui/tooltip"
import { resultViews } from "@/lib/resource-security-scan"
import type { AuditVerdict } from "@/lib/scan-verdict"

export function ResourceScanBadge({
  verdict,
  selectable = false,
}: {
  verdict?: AuditVerdict | null
  selectable?: boolean
}) {
  const { t } = useTranslation()
  if (!verdict) return null
  const view = resultViews[verdict]
  const label = t("pages.skills.securityScan." + view.title)
  return (
    <Tooltip>
      <Badge
        variant={view.badge}
        className="cursor-default px-1.5"
        render={
          <TooltipTrigger render={<span />} tabIndex={selectable ? -1 : 0} />
        }
        aria-label={label}
      >
        <view.icon aria-hidden="true" strokeWidth={1.5} />
      </Badge>
      <TooltipContent>{label}</TooltipContent>
    </Tooltip>
  )
}
