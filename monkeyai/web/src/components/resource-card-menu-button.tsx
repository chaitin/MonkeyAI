import type { ComponentProps } from "react"
import { Button } from "@/components/ui/button"
import { cn } from "@/lib/utils"

export function ResourceCardMenuButton(props: ComponentProps<typeof Button>) {
  return (
    <Button
      {...props}
      type="button"
      variant="ghost"
      size="icon-sm"
      className={cn("-my-1.5 -me-1.5", props.className)}
    />
  )
}
