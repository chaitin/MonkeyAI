import { useEffect, useState } from "react"
import { uiError, type UiMessage } from "@/lib/ui-message"

export function useNotificationQuery<T>(
  load: (signal: AbortSignal) => Promise<T>
) {
  const [revision, setRevision] = useState(0)
  const [response, setResponse] = useState<{
    load: typeof load
    revision: number
    data?: T
    error?: UiMessage
  }>()

  useEffect(() => {
    const controller = new AbortController()
    const { signal } = controller
    load(signal)
      .then((data) => {
        if (!signal.aborted) setResponse({ load, revision, data })
      })
      .catch((reason: unknown) => {
        if (!signal.aborted) {
          setResponse({
            load,
            revision,
            error: uiError(reason, "webUi.requestFailed"),
          })
        }
      })
    return () => controller.abort()
  }, [load, revision])

  const current =
    response?.load === load && response.revision === revision
      ? response
      : undefined
  return {
    data: current?.data,
    loading: !current,
    error: current?.error,
    refresh: () => setRevision((value) => value + 1),
  }
}
