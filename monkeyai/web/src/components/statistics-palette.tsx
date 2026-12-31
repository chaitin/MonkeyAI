export const categoryColors = [
  "#3b82f6",
  "#2dd4bf",
  "#a78bfa",
  "#fbbf24",
  "#fb7185",
  "#94a3b8",
] as const

export const statsColor = {
  input: "var(--chart-2)",
  output: "var(--chart-4)",
  new: "var(--chart-4)",
  active: "var(--chart-2)",
  volume: "var(--chart-2)",
  credits: "var(--chart-4)",
  unknown: categoryColors[5],
} as const
