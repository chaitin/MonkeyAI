import { Building2Icon, GlobeIcon, KeyRoundIcon } from "lucide-react"
import baizhiyun from "@/assets/login-providers/baizhiyun.png"
import github from "@/assets/login-providers/github.svg"
import gitlab from "@/assets/login-providers/gitlab.svg"
import google from "@/assets/login-providers/google.svg"
import microsoft from "@/assets/login-providers/microsoft.svg"
import openid from "@/assets/login-providers/openid.svg"
import { ItemMedia } from "@/components/ui/item"

const icons = {
  password: KeyRoundIcon,
  ldap: Building2Icon,
  github,
  gitlab,
  google,
  microsoft,
  baizhiyun,
  oidc: openid,
}

export function LoginMethodIcon({
  provider,
}: {
  provider: keyof typeof icons
}) {
  const Icon = icons[provider] ?? GlobeIcon
  return (
    <ItemMedia
      variant="icon"
      aria-hidden="true"
      className="group-has-[[data-slot=item-description]]/item:translate-y-0 group-has-[[data-slot=item-description]]/item:self-center"
    >
      {typeof Icon === "string" ? (
        <img
          src={Icon}
          alt=""
          className="size-5 object-contain grayscale dark:invert"
        />
      ) : (
        <Icon className="size-5" />
      )}
    </ItemMedia>
  )
}
