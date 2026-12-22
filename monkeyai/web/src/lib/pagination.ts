export const PAGE_SIZE_OPTIONS = ["20", "50", "100", "200", "500"] as const

export function pageNumbers(page: number, pages: number) {
  const numbers = [1]
  for (let i = Math.max(2, page - 1); i <= Math.min(page + 1, pages - 1); i++)
    numbers.push(i)
  if (pages > 1) numbers.push(pages)
  return numbers
}
