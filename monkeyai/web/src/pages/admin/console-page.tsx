import { Skeleton } from "@/components/ui/skeleton"
import { useTranslation } from "react-i18next"

export function ConsolePage() {
  const { t } = useTranslation()
  return (
    <section
      role="status"
      aria-label={t("resources.tableLoading")}
      className="flex flex-1 flex-col gap-4 p-4 pt-px motion-safe:animate-pulse [&_[data-slot=skeleton]]:animate-none"
    >
      <div aria-hidden="true" className="grid auto-rows-min gap-4 md:grid-cols-3">
        <Skeleton className="legacy-aspect-video aspect-video rounded-xl" />
        <Skeleton className="legacy-aspect-video aspect-video rounded-xl" />
        <Skeleton className="legacy-aspect-video aspect-video rounded-xl" />
      </div>
      <Skeleton aria-hidden="true" className="min-h-96 flex-1 rounded-xl" />
    </section>
  )
}
