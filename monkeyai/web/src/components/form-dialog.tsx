import {
  cloneElement,
  useState,
  type ComponentProps,
  type ReactElement,
  type ReactNode,
} from "react"
import { ChevronDownIcon, ChevronRightIcon } from "lucide-react"
import { useTranslation } from "react-i18next"
import { Button } from "@/components/ui/button"
import {
  Collapsible,
  CollapsibleContent,
  CollapsibleTrigger,
} from "@/components/ui/collapsible"
import { FieldError, FieldGroup } from "@/components/ui/field"
import { ScrollArea } from "@/components/ui/scroll-area"
import { useFieldValidation } from "@/hooks/use-field-validation"
import { cn } from "@/lib/utils"

export function DialogFormBody({
  children,
  className,
  ...props
}: ComponentProps<"div">) {
  return (
    <ScrollArea
      data-form-scroll=""
      className="-mx-6 -my-2 flex min-h-0 min-w-0 flex-col"
    >
      <FieldGroup
        data-form-body=""
        className={cn("px-6 py-2", className)}
        onInvalidCapture={(event) => {
          if (!(event.target instanceof HTMLElement) || event.defaultPrevented)
            return
          const section = event.target.closest("details")
          if (section) section.open = true
        }}
        {...props}
      >
        {children}
      </FieldGroup>
    </ScrollArea>
  )
}

export function AdvancedOptions({
  id,
  children,
  open,
  onOpenChange,
}: {
  id: string
  children: ReactNode
  open?: boolean
  onOpenChange?: (open: boolean) => void
}) {
  const { t } = useTranslation()
  return (
    <Collapsible
      open={open}
      onOpenChange={onOpenChange}
      className="min-w-0 rounded-lg border"
    >
      <CollapsibleTrigger
        id={`${id}-trigger`}
        type="button"
        className="group flex w-full items-center gap-3 rounded-t-lg px-4 py-3 text-start hover:bg-accent/50 focus-visible:outline-none focus-visible:ring-[3px] focus-visible:ring-inset focus-visible:ring-ring/50"
      >
        <span className="font-medium">{t("pages.models.advancedOptions")}</span>
        <ChevronRightIcon
          aria-hidden="true"
          className="ms-auto size-4 transition-transform group-aria-expanded:rotate-90 [[dir=rtl]_&]:rotate-180 [[dir=rtl]_&]:group-aria-expanded:-rotate-90"
        />
      </CollapsibleTrigger>
      <CollapsibleContent
        id={`${id}-options`}
        keepMounted
        className="border-t p-4"
      >
        {children}
      </CollapsibleContent>
    </Collapsible>
  )
}

export function FieldDisclosure({
  title,
  children,
  className,
  defaultOpen = false,
}: {
  title: string
  children: ReactNode
  className?: string
  defaultOpen?: boolean
}) {
  const [open, setOpen] = useState(defaultOpen)
  return (
    <Collapsible
      open={open}
      onOpenChange={setOpen}
      className={cn("min-w-0", className)}
      onInvalidCapture={() => setOpen(true)}
    >
      <CollapsibleTrigger
        render={
          <Button
            type="button"
            variant="ghost"
            size="sm"
            className="w-full justify-between"
          />
        }
      >
        {title}
        <ChevronDownIcon
          aria-hidden="true"
          className={open ? "rotate-180" : undefined}
        />
      </CollapsibleTrigger>
      <CollapsibleContent keepMounted>
        <FieldGroup className="pt-3">{children}</FieldGroup>
      </CollapsibleContent>
    </Collapsible>
  )
}

export function ValidatedControl({
  children,
}: {
  children: ReactElement<ComponentProps<"input"> | ComponentProps<"textarea">>
}) {
  const { errorId, message, handlers, feedback } = useFieldValidation(
    children.props
  )
  return (
    <>
      {cloneElement(children, { ...handlers, ...children.props, ...feedback })}
      {message && <FieldError id={errorId}>{message}</FieldError>}
    </>
  )
}
