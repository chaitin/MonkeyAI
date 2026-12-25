import type { TFunction } from "i18next"
import { CONSOLE_ROUTES } from "@/lib/routes"
import { categoryColors, statsColor } from "@/components/statistics-palette"
import {
  sessionOutcomes,
  type ModelMessageDistribution,
  type SessionOverview,
} from "@/lib/statistics"

const key = "pages.sessionReporting.taskAnalysis"

function distributionFormat(locale: string, total: number) {
  const percent = new Intl.NumberFormat(locale, {
    style: "percent",
    maximumFractionDigits: 1,
  })
  return {
    amount: new Intl.NumberFormat(locale).format,
    share: (value: number) => percent.format(total ? value / total : 0),
  }
}

export function modelDistribution(
  t: TFunction,
  locale: string,
  days: number,
  distribution?: ModelMessageDistribution
) {
  const total = distribution?.total_messages ?? 0
  const { amount, share } = distributionFormat(locale, total)
  const ranked = (distribution?.models ?? [])
    .flatMap(({ id, name, messages }) =>
      id && messages > 0
        ? [{ id, label: name || t(key + ".unknownModel"), count: messages }]
        : []
    )
    .sort((a, b) => b.count - a.count || a.id.localeCompare(b.id))
  const unknown = total - ranked.reduce((sum, item) => sum + item.count, 0)
  // 消息历史最多排除 5 项，单列的未知模型也须从「其他」中排除。
  const limit =
    ranked.length + Number(unknown > 0) > 6 ? 5 - Number(unknown > 0) : 6
  const entries = ranked.slice(0, limit)
  const rest = ranked.slice(limit)
  if (rest.length) {
    const count = rest.length.toLocaleString(locale)
    entries.push({
      id: "other",
      label:
        t(key + ".otherModels") +
        (locale.startsWith("zh") ? "（" + count + "）" : " (" + count + ")"),
      count: rest.reduce((sum, item) => sum + item.count, 0),
    })
  }
  if (unknown > 0) {
    entries.push({
      id: "unknown",
      label: t(key + ".unknownModel"),
      count: unknown,
    })
  }
  function historyLink(id: string, label: string) {
    if (!distribution?.from || !distribution.until) return
    const params = new URLSearchParams({
      from: distribution.from,
      until: distribution.until,
    })
    if (id === "other") {
      const ids = entries
        .filter((item) => item.id !== "other")
        .map((item) => item.id)
      params.set("exclude_model_ids", ids.join(","))
    } else {
      params.set("model_id", id)
      if (id !== "unknown") params.set("model_name", label)
    }
    return CONSOLE_ROUTES.conversationHistory + "?" + params
  }
  return {
    title: t(key + ".modelMessageDistribution"),
    periodLabel:
      days === 1 ? t("analytics.lastDay") : t(key + ".period", { count: days }),
    barLabel: t("analytics.modelShare"),
    description: t("analytics.byModel", { amount: amount(total) }),
    emptyText: t(
      distribution ? "analytics.noMessages" : "analytics.unavailable"
    ),
    items: entries.map((item, index) => ({
      ...item,
      to: historyLink(item.id, item.label),
      color:
        item.id === "unknown" || (item.id === "other" && !unknown)
          ? statsColor.unknown
          : categoryColors[index],
      detail: t(key + ".modelMessageDistributionDetail", {
        model: item.label,
        amount: amount(item.count),
        percent: share(item.count),
      }),
      legendValue: amount(item.count) + " · " + share(item.count),
    })),
    note:
      unknown > 0
        ? t("analytics.unknownModel", {
            amount: amount(unknown),
            share: share(unknown),
          })
        : undefined,
  }
}

const [blue, teal, purple, amber, rose, slate] = categoryColors
const outcomeColors = {
  complete: blue,
  error: rose,
  interrupted: amber,
  max_turns: purple,
  output_limit: teal,
  unknown: slate,
}

export function outcomeDistribution(
  t: TFunction,
  locale: string,
  data: SessionOverview["last_24h"]
) {
  const { amount, share } = distributionFormat(locale, data.messages)
  return {
    title: t(key + ".conversationResults"),
    periodLabel: t("pages.realtimeStatus.period24h"),
    description: t("analytics.outcomes", { amount: amount(data.messages) }),
    emptyText: t("analytics.noMessages"),
    items: sessionOutcomes.map((id) => {
      const label = t(key + ".outcomes." + id)
      const count = data.outcomes[id]
      return {
        id,
        label,
        count,
        color: outcomeColors[id],
        detail: t(key + ".resultDetail", {
          outcome: label,
          amount: amount(count),
          percent: share(count),
        }),
      }
    }),
  }
}
