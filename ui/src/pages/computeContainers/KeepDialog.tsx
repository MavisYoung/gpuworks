import { useForm } from "react-hook-form";
import { z } from "zod";
import { zodResolver } from "@hookform/resolvers/zod";
import { useTranslation } from "react-i18next";
import { computeContainerApi } from "../../computeContainerApi";
import { FormField } from "../../ui-kit/form/FormField";
import { NumberInput } from "../../ui-kit/NumberInput";
import { message } from "../../ui-kit/feedback";
import FormDialog from "./FormDialog";

/** Puts the idle stop off. The site's limit is the server's to apply. */
export default function KeepDialog({ id, onClose, onDone }: { id: string; onClose: () => void; onDone: () => void }) {
  const { t } = useTranslation("computeContainers");
  const schema = z.object({ hours: z.number({ error: t("keep.hoursRequired") }).int().min(1, t("keep.hoursRequired")) });
  const form = useForm<z.infer<typeof schema>>({ resolver: zodResolver(schema), shouldFocusError: false });
  return (
    <FormDialog title={t("keep.title")} submitLabel={t("action.keep")} form={form} onClose={onClose} onSubmit={async ({ hours }) => {
      await computeContainerApi.keep(id, hours);
      message.success(t("keep.done"));
      onDone();
    }}>
      <FormField control={form.control} name="hours" label={t("keep.hours")} required>
        {(binding) => <NumberInput {...binding} min={1} precision={0} value={binding.value ?? null} onChange={(value) => binding.onChange(value ?? undefined)} />}
      </FormField>
    </FormDialog>
  );
}
