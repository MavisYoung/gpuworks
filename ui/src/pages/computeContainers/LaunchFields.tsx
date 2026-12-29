import { useWatch, type UseFormReturn } from "react-hook-form";
import { useTranslation } from "react-i18next";
import { Input } from "../../components/ui/input";
import { FormField } from "../../ui-kit/form/FormField";
import { Segmented } from "../../ui-kit/Segmented";
import type { CreateValues } from "./createForm";

/** What the container runs besides SSH. */
export default function LaunchFields({ form }: { form: UseFormReturn<CreateValues> }) {
  const { t } = useTranslation("computeContainers");
  const launch = useWatch({ control: form.control, name: "launch" });
  return (
    <fieldset className="m-0 flex flex-col gap-3 border-0 p-0">
      <legend className="mb-2 p-0 font-medium">{t("create.launch")}</legend>
      <div>
        <Segmented label={t("create.launch")} value={launch} onChange={(value) => form.setValue("launch", value as CreateValues["launch"])}
          options={[{ value: "none", label: t("create.launchNone") }, { value: "image", label: t("create.launchImage") }, { value: "command", label: t("create.launchCommand") }]} />
        <p className="mt-1 text-label text-fg-muted">{t(launch === "none" ? "create.launchNoneHelp" : "create.launchProgramHelp")}</p>
      </div>
      {launch === "command" && (
        <FormField control={form.control} name="command" label={t("create.command")} description={t("create.commandHelp")} required>
          {(binding) => <Input {...binding} placeholder="jupyter lab --ip 0.0.0.0 --allow-root" />}
        </FormField>
      )}
    </fieldset>
  );
}
