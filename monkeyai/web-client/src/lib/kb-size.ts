export function formatKBSize(bytes: number) {
  const unit = bytes >= 1e12 ? 4 : bytes >= 1e9 ? 3 : bytes >= 1e6 ? 2 : bytes >= 1000 ? 1 : 0
  return Number((bytes / 1000 ** unit).toFixed(2)) + " " + ["B", "KB", "MB", "GB", "TB"][unit]
}
