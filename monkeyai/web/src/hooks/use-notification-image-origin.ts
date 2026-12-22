import { useEffect, useState } from "react"

import { api } from "@/lib/api"
import { httpsOrigin } from "@/lib/notification-content"

export function useNotificationImageOrigin(enabled = true) {
  const [origin, setOrigin] = useState("")
  useEffect(() => {
    if (!enabled) return
    const controller = new AbortController()
    const { signal } = controller
    api<{ issuer: string }>("/.well-known/oauth-authorization-server", {
      signal,
    })
      .then(({ issuer }) => {
        if (!signal.aborted) setOrigin(httpsOrigin(issuer))
      })
      .catch(() => {
        if (!signal.aborted) setOrigin("")
      })
    return () => controller.abort()
  }, [enabled])
  return origin
}
