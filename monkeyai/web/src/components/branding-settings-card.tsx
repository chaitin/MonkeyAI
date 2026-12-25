import type { ReactNode } from "react"
import { useTranslation } from "react-i18next"
import {
  BrandLogoSettings,
  type BrandLogoDraft,
} from "@/components/brand-logo-settings"
import { LockedFeatureOverlay } from "@/components/locked-feature-overlay"
import { Button } from "@/components/ui/button"
import { SettingsGroup } from "@/components/settings-group"
import { FieldLabel } from "@/components/ui/field"
import { Input } from "@/components/ui/input"
import {
  Item,
  ItemActions,
  ItemContent,
  ItemGroup,
  ItemSeparator,
} from "@/components/ui/item"

export function BrandingSettingsCard({
  teamName,
  toolName,
  logoDraft,
  canCustomizeBranding,
  locked,
  lockedAction,
  brandInfoDirty,
  brandSaving,
  setTeamName,
  setToolName,
  setLogoDraft,
  onSave,
}: {
  teamName: string
  toolName: string
  logoDraft: BrandLogoDraft
  canCustomizeBranding: boolean
  locked: boolean
  lockedAction: ReactNode
  brandInfoDirty: boolean
  brandSaving: boolean
  setTeamName: (name: string) => void
  setToolName: (name: string) => void
  setLogoDraft: (draft: BrandLogoDraft) => void
  onSave: () => void
}) {
  const { t } = useTranslation()
  return (
    <SettingsGroup
      className="relative isolate"
      title={t("pages.otherSettings.brandInfo.title")}
      description={t("pages.otherSettings.brandInfo.description")}
      actions={
        canCustomizeBranding &&
        brandInfoDirty && (
          <>
            <Button
              type="button"
              disabled={brandSaving || !teamName.trim() || !toolName.trim()}
              loading={brandSaving}
              onClick={onSave}
            >
              {t("pages.otherSettings.brandInfo.save")}
            </Button>
          </>
        )
      }
    >
      <ItemGroup className="block">
        <Item size="sm" role="listitem">
          <ItemContent>
            <FieldLabel htmlFor="team-name">
              {t("pages.otherSettings.brandInfo.teamName")}
            </FieldLabel>
          </ItemContent>
          <ItemActions className="w-2/3 max-w-64">
            <Input
              id="team-name"
              disabled={brandSaving || !canCustomizeBranding}
              value={teamName}
              onChange={(event) => setTeamName(event.target.value)}
            />
          </ItemActions>
        </Item>
        <ItemSeparator />
        <Item size="sm" role="listitem">
          <ItemContent>
            <FieldLabel htmlFor="tool-name">
              {t("pages.otherSettings.brandInfo.toolName")}
            </FieldLabel>
          </ItemContent>
          <ItemActions className="w-2/3 max-w-64">
            <Input
              id="tool-name"
              disabled={brandSaving || !canCustomizeBranding}
              value={toolName}
              onChange={(event) => setToolName(event.target.value)}
            />
          </ItemActions>
        </Item>
        <ItemSeparator />
        <BrandLogoSettings
          value={logoDraft}
          onValueChange={setLogoDraft}
          disabled={brandSaving || !canCustomizeBranding}
          loading={brandSaving && logoDraft !== null}
        />
      </ItemGroup>
      {locked && (
        <LockedFeatureOverlay
          action={lockedAction}
          message={t("licenseCapabilities.brandingLocked")}
        />
      )}
    </SettingsGroup>
  )
}
