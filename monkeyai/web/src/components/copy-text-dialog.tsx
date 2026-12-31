import type { ReactNode } from "react"
import { Button } from "@/components/ui/button"
import {
  DialogClose,
  DialogContent,
  DialogDescription,
  DialogFooter,
  DialogHeader,
  DialogTitle,
} from "@/components/ui/dialog"

type CopyTextDialogContentProps = {
  title: string
  description?: string
  label?: string
  value: string | null
  status?: ReactNode
  closeLabel: string
  copyLabel: string
  onCopy: (value: string) => void
  children?: ReactNode
}

export function CopyTextDialogContent({
  title,
  description,
  label,
  value,
  status,
  closeLabel,
  copyLabel,
  onCopy,
  children,
}: CopyTextDialogContentProps) {
  return (
    <DialogContent
      className="max-h-[90dvh] min-w-0 overflow-y-auto [&>*]:min-w-0"
      closeLabel={closeLabel}
    >
      <DialogHeader>
        <DialogTitle>{title}</DialogTitle>
        {description && (
          <DialogDescription className="text-balance leading-relaxed">
            {description}
          </DialogDescription>
        )}
      </DialogHeader>
      {children}
      {value !== null && (
        <div className="space-y-4">
          <figure className="min-w-0 space-y-2">
            {label && (
              <figcaption className="text-sm font-medium">{label}</figcaption>
            )}
            <pre
              dir="ltr"
              className="whitespace-pre-wrap break-all rounded-lg bg-muted p-3 font-mono text-xs leading-relaxed"
            >
              <code className="select-all">{value}</code>
            </pre>
          </figure>
          <DialogFooter className="flex-row flex-wrap items-center">
            {status}
            <div className="ms-auto flex items-center gap-2">
              <DialogClose render={<Button type="button" variant="outline" />}>
                {closeLabel}
              </DialogClose>
              <Button
                type="button"
                disabled={!value}
                onClick={() => onCopy(value)}
              >
                {copyLabel}
              </Button>
            </div>
          </DialogFooter>
        </div>
      )}
    </DialogContent>
  )
}
