import { useTranslation } from "react-i18next";
import { GIB } from "../../computeContainers/volumeDisplay";
import PolicyCard, { NumberField, type PolicyProps } from "./PolicyCard";
import { usePolicyForm } from "./usePolicyForm";

/** How long things are kept: idle containers, waiting starts, deleted volumes; and how many and how large volumes and saved images get. */
export default function KeepingCard({ policy, save }: PolicyProps) {
  const { t } = useTranslation("settings");
  const { idle_hours, idle_notice_minutes, max_keep_hours, wait_hours, volume_trash_hours, max_volumes, max_saved_images } = policy;
  const form = usePolicyForm<{ idle_hours: number; idle_notice_minutes: number; max_keep_hours: number; wait_hours: number; volume_trash_hours: number; max_volumes: number; max_saved_images: number; volumeLimit: number; imageLimit: number }>({
    idle_hours, idle_notice_minutes, max_keep_hours, wait_hours, volume_trash_hours, max_volumes, max_saved_images, volumeLimit: policy.volume_limit_bytes / GIB, imageLimit: policy.image_limit_bytes / GIB,
  });
  const hours = t("computeContainers.hours");
  return (
    <PolicyCard title={t("computeContainers.keeping.title")} form={form} onSave={({ volumeLimit, imageLimit, ...values }) => save({
      ...values, volume_limit_bytes: Math.round(volumeLimit * GIB), image_limit_bytes: Math.round(imageLimit * GIB),
    })}>
      <div className="grid grid-cols-1 gap-4 sm:grid-cols-2">
        <NumberField form={form} name="idle_hours" label={t("computeContainers.keeping.idle")} description={t("computeContainers.keeping.idleHelp")} unit={hours} />
        <NumberField form={form} name="idle_notice_minutes" label={t("computeContainers.keeping.notice")} unit={t("computeContainers.minutes")} />
        <NumberField form={form} name="max_keep_hours" label={t("computeContainers.keeping.keep")} unit={hours} />
        <NumberField form={form} name="wait_hours" label={t("computeContainers.keeping.wait")} unit={hours} />
        <NumberField form={form} name="max_volumes" label={t("computeContainers.keeping.maxVolumes")} description={t("computeContainers.keeping.maxVolumesHelp")} />
        <NumberField form={form} name="max_saved_images" label={t("computeContainers.keeping.maxImages")} description={t("computeContainers.zeroNoLimit")} />
        <NumberField form={form} name="volumeLimit" label={t("computeContainers.keeping.volumeLimit")} description={t("computeContainers.zeroNoLimit")} unit="GiB" />
        <NumberField form={form} name="imageLimit" label={t("computeContainers.keeping.imageLimit")} description={t("computeContainers.zeroNoLimit")} unit="GiB" />
        <NumberField form={form} name="volume_trash_hours" label={t("computeContainers.keeping.trash")} description={t("computeContainers.keeping.trashHelp")} unit={hours} />
      </div>
    </PolicyCard>
  );
}
