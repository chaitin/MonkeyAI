import {
  Building2Icon,
  CloudIcon,
  GitBranchIcon,
  GitMergeIcon,
  GlobeIcon,
  KeyRoundIcon,
  PanelsTopLeftIcon,
  type LucideIcon,
} from "lucide-react"
import { ItemMedia } from "@/components/ui/item"

const icons = {
  password: KeyRoundIcon,
  ldap: Building2Icon,
  github: GitBranchIcon,
  gitlab: GitMergeIcon,
  google: GlobeIcon,
  microsoft: PanelsTopLeftIcon,
  baizhiyun: CloudIcon,
  oidc: GlobeIcon,
}

export function LoginMethodIcon({
  provider,
}: {
  provider: keyof typeof icons
}) {
  return <SettingsItemIcon icon={icons[provider] ?? GlobeIcon} />
}

export function SettingsItemIcon({ icon: Icon }: { icon: LucideIcon }) {
  return (
    <ItemMedia variant="icon">
      <Icon aria-hidden="true" />
    </ItemMedia>
  )
}
