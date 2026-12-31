import { useEffect, useState, type ReactNode } from "react"
import { useAppToast } from "@/components/animated-toast-provider"
import { LocalizedMessage } from "@/components/localized-message"
import { uiError } from "@/lib/ui-message"
import { useAuth } from "@/hooks/use-auth"
import { ApiError, api } from "@/lib/api"
import { base } from "@/lib/resources"
import {
  SkillTagsContext,
  type SkillTag,
  type SkillTagsContextValue,
} from "@/lib/skill-tags"
export function SkillTagsProvider({ children }: { children: ReactNode }) {
  const { user } = useAuth()
  const { showToast } = useAppToast()
  const [tags, setTags] = useState<SkillTag[]>([])
  const [result, setResult] = useState<{ user: typeof user; error?: string }>()
  const [attempt, setAttempt] = useState(0)
  useEffect(() => {
    if (user?.role !== "admin") return
    let active = true
    api<{ items: SkillTag[] }>(base + "/tags")
      .then((r) => {
        if (active) {
          setTags(r.items)
          setResult({ user })
        }
      })
      .catch((e) => {
        if (active) {
          setTags([])
          setResult({ user, error: e.message })
        }
      })
    return () => {
      active = false
    }
  }, [attempt, user])
  const current = user?.role === "admin" && result?.user === user ? result : null
  const save = async (id: string | undefined, name: string) => {
    try {
      const normalized = name.trim().replace(/\s+/g, " ")
      if (!normalized) return "failed" as const
      const tag = await api<SkillTag>(base + "/tags" + (id ? `/${id}` : ""), {
        method: id ? "PUT" : "POST",
        body: JSON.stringify({ name: normalized }),
      })
      setTags((current) =>
        id ? current.map((t) => (t.id === id ? tag : t)) : [...current, tag]
      )
      return "saved" as const
    } catch (e) {
      if (e instanceof ApiError && e.status === 409) return "conflict" as const
      showToast({
        status: "error",
        title: <LocalizedMessage message={uiError(e, "webUi.tagSaveFailed")} />,
      })
      return "failed" as const
    }
  }
  const value: SkillTagsContextValue = {
    tags: current ? tags : [],
    loading: user?.role === "admin" && !current,
    error: current?.error,
    retry: () => {
      setResult(undefined)
      setAttempt((value) => value + 1)
    },
    addTag: (name) => save(undefined, name),
    renameTag: save,
    deleteTag: async (id) => {
      try {
        await api(base + `/tags/${id}`, { method: "DELETE" })
        setTags((current) => current.filter((t) => t.id !== id))
        return true
      } catch (e) {
        showToast({
          status: "error",
          title: <LocalizedMessage message={uiError(e, "webUi.tagDeleteFailed")} />,
        })
        return false
      }
    },
  }
  return (
    <SkillTagsContext.Provider value={value}>
      {children}
    </SkillTagsContext.Provider>
  )
}
