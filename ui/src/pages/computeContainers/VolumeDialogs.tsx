import { useEffect, useState } from "react";
import { useForm } from "react-hook-form";
import { z } from "zod";
import { zodResolver } from "@hookform/resolvers/zod";
import { useTranslation } from "react-i18next";
import { api, type Storage } from "../../api";
import { apiErrorText } from "../../apiError";
import { computeContainerApi, type ComputeContainerVolume } from "../../computeContainerApi";
import { Input } from "../../components/ui/input";
import { FormField } from "../../ui-kit/form/FormField";
import { Notice } from "../../ui-kit/Notice";
import { NumberInput } from "../../ui-kit/NumberInput";
import { OptionSelect } from "../../ui-kit/OptionSelect";
import FormDialog from "./FormDialog";
import { storageOptions } from "./VolumeFields";
import { GIB } from "./volumeDisplay";

type Done = { onClose: () => void; onDone: () => void };

export function CreateVolumeDialog({ onClose, onDone }: Done) {
  const { t } = useTranslation("computeContainers");
  const { t: tCommon } = useTranslation("common");
  const schema = z.object({
    name: z.string().trim().min(1, t("create.nameRequired")),
    storageId: z.string().min(1, t("create.storageRequired")),
    limitGiB: z.number().nullable(),
  });
  const form = useForm<z.infer<typeof schema>>({ resolver: zodResolver(schema), shouldFocusError: false, defaultValues: { name: "", storageId: "", limitGiB: null } });
  const [storages, setStorages] = useState<Storage[]>([]);
  const [failure, setFailure] = useState("");
  useEffect(() => {
    let live = true;
    api.storages().then(({ items }) => {
      if (!live) return;
      setStorages(items);
      const preset = items.find((item) => item.is_default);
      if (preset && !form.getValues("storageId")) form.setValue("storageId", String(preset.id));
    }, (cause: unknown) => { if (live) setFailure(apiErrorText(tCommon, cause)); });
    return () => { live = false; };
  }, [form, tCommon]);
  return (
    <FormDialog title={t("volumes.create")} submitLabel={t("volumes.create")} form={form} onClose={onClose} onSubmit={async (values) => {
      await computeContainerApi.createVolume({
        name: values.name,
        storage_id: Number(values.storageId),
        ...(values.limitGiB === null ? {} : { limit_bytes: Math.round(values.limitGiB * GIB) }),
      });
      onDone();
    }}>
      {failure && <Notice tone="danger" role="alert" title={failure} />}
      <FormField control={form.control} name="name" label={t("create.volumeName")} description={t("create.nameRule")} required>
        {(binding) => <Input {...binding} autoFocus />}
      </FormField>
      <FormField control={form.control} name="storageId" label={t("create.storage")} required>
        {(binding) => <OptionSelect id={binding.id} aria-invalid={binding["aria-invalid"]} value={binding.value} onChange={binding.onChange} options={storageOptions(t, storages)} />}
      </FormField>
      <FormField control={form.control} name="limitGiB" label={t("create.limit")} description={t("create.limitEmpty")}>
        {(binding) => <NumberInput {...binding} min={0} unit="GiB" />}
      </FormField>
    </FormDialog>
  );
}

export function ResizeVolumeDialog({ volume, onClose, onDone }: Done & { volume: ComputeContainerVolume }) {
  const { t } = useTranslation("computeContainers");
  const schema = z.object({ limitGiB: z.number({ error: t("volumes.limitZero") }) });
  const form = useForm<z.infer<typeof schema>>({ resolver: zodResolver(schema), shouldFocusError: false, defaultValues: { limitGiB: volume.limit_bytes / GIB } });
  return (
    <FormDialog title={t("volumes.resizeTitle", { name: volume.name })} submitLabel={t("volumes.save")} form={form} onClose={onClose} onSubmit={async ({ limitGiB }) => {
      await computeContainerApi.resizeVolume(volume.id, Math.round(limitGiB * GIB));
      onDone();
    }}>
      <FormField control={form.control} name="limitGiB" label={t("create.limit")} description={t("volumes.limitZero")} required>
        {(binding) => <NumberInput {...binding} min={0} unit="GiB" value={binding.value ?? null} onChange={(value) => binding.onChange(value ?? undefined)} />}
      </FormField>
    </FormDialog>
  );
}

export function RestoreVolumeDialog({ volume, onClose, onDone }: Done & { volume: ComputeContainerVolume }) {
  const { t } = useTranslation("computeContainers");
  const schema = z.object({ name: z.string() });
  const form = useForm<z.infer<typeof schema>>({ resolver: zodResolver(schema), shouldFocusError: false, defaultValues: { name: "" } });
  return (
    <FormDialog title={t("volumes.restoreTitle", { name: volume.name })} submitLabel={t("volumes.restore")} form={form} onClose={onClose} onSubmit={async ({ name }) => {
      await computeContainerApi.restoreVolume(volume.id, name.trim() || undefined);
      onDone();
    }}>
      <FormField control={form.control} name="name" label={t("volumes.restoreName")} description={t("volumes.restoreEmpty")}>
        {(binding) => <Input {...binding} />}
      </FormField>
    </FormDialog>
  );
}
