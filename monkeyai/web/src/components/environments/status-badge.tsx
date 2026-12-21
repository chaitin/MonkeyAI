import { useTranslation } from "react-i18next"
import { Badge } from "@/components/ui/badge"
import { environmentState, type Environment } from "@/lib/environments"

const hostVariants = {
  online: "default",
  offline: "destructive",
  pending: "outline",
  expired: "outline",
  revoked: "secondary",
} as const

export function HostStatus({ status }: { status: keyof typeof hostVariants }) {
  const { t } = useTranslation()
  return (
    <Badge variant={hostVariants[status]}>
      {t(`pages.engineHosts.${status}`)}
    </Badge>
  )
}

function environmentVariant(state: string) {
  switch (state) {
    case "running":
      return "successOutline"
    case "failed":
      return "destructiveOutline"
    case "deleted":
      return "secondary"
    default:
      return "warningOutline"
  }
}

export function EnvironmentStatus({
  environment,
}: {
  environment: Environment
}) {
  const { t } = useTranslation()
  const state = environmentState(environment)
  return (
    <Badge variant={environmentVariant(state)}>
      {t(`environmentAdmin.states.${state}`)}
    </Badge>
  )
}
