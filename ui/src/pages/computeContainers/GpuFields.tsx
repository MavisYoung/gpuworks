import { useWatch, type UseFormReturn } from "react-hook-form";
import { useTranslation } from "react-i18next";
import type { ComputeContainerOffer, ComputeContainerOffers } from "../../computeContainerApi";
import { formatBytes } from "../../format";
import { FormField } from "../../ui-kit/form/FormField";
import { MultiSelect } from "../../ui-kit/MultiSelect";
import { Notice } from "../../ui-kit/Notice";
import { NumberInput } from "../../ui-kit/NumberInput";
import { OptionSelect } from "../../ui-kit/OptionSelect";
import { cpuCores, resourcesText } from "./containerDisplay";
import { offerKey, type CreateValues } from "./createForm";

const AUTO = "auto";

const range = (values: number[], format: (value: number) => string | number) => {
  const [low, high] = [Math.min(...values), Math.max(...values)];
  return low === high ? String(format(low)) : `${format(low)}–${format(high)}`;
};

export default function GpuFields({ form, offers, cpuOnly }: { form: UseFormReturn<CreateValues>; offers: ComputeContainerOffer[]; cpuOnly: ComputeContainerOffers["cpu_only"] }) {
  const { t } = useTranslation("computeContainers");
  const [model, count, node, gpuIndexes] = useWatch({ control: form.control, name: ["model", "count", "node", "gpuIndexes"] });
  const offer = offers.find((item) => offerKey(item) === model);
  const chosen = offer?.nodes.find((item) => item.uuid === node);
  const nodes = chosen ? [chosen] : offer?.nodes ?? [];
  const place = (next: string) => { form.setValue("node", next); form.setValue("gpuIndexes", []); };

  return (
    <>
      {offers.length === 0 && <Notice tone="info" title={t("create.noOffers")} />}
      <div className="grid grid-cols-1 gap-4 sm:grid-cols-[minmax(0,1fr)_9rem]">
        {count !== 0 ? (
          <FormField control={form.control} name="model" label={t("create.model")} required
            description={nodes.length ? t("resources.range", {
              cpu: range(nodes.map((item) => item.cpu_millis_per_gpu), cpuCores),
              memory: range(nodes.map((item) => item.memory_bytes_per_gpu), (bytes) => formatBytes(bytes, { compact: true })),
            }) : undefined}>
            {(binding) => <OptionSelect id={binding.id} aria-invalid={binding["aria-invalid"]} aria-describedby={binding["aria-describedby"]} value={binding.value} onChange={(value) => { binding.onChange(value); place(""); }}
              options={offers.map((item) => ({ value: offerKey(item), label: t("create.modelOption", { model: item.model, free: item.free, total: item.total }) }))} />}
          </FormField>
        ) : <p className="m-0 self-end pb-2 text-fg-muted">{t("create.cpuOnly", { resources: resourcesText(t, cpuOnly.cpu_millis, cpuOnly.memory_bytes) })}</p>}
        <FormField control={form.control} name="count" label={t("create.count")} description={t("create.countZero")}>
          {(binding) => <NumberInput {...binding} min={0} max={offer?.max_on_one_node} precision={0}
            disabled={gpuIndexes.length > 0} value={gpuIndexes.length || binding.value} />}
        </FormField>
      </div>
      {offer && count !== 0 && (
        <div className="grid grid-cols-1 gap-4 sm:grid-cols-2">
          <FormField control={form.control} name="node" label={t("create.node")}>
            {(binding) => <OptionSelect id={binding.id} value={binding.value || AUTO} onChange={(value) => place(value === AUTO ? "" : value)}
              options={[{ value: AUTO, label: t("create.nodeAuto") }, ...offer.nodes.map((item) => ({
                value: item.uuid,
                label: t("create.nodeOption", { name: item.name, free: item.gpus.filter((gpu) => gpu.free).length, resources: resourcesText(t, item.cpu_millis_per_gpu, item.memory_bytes_per_gpu) }),
              }))]} />}
          </FormField>
          {chosen && (
            <FormField control={form.control} name="gpuIndexes" label={t("create.gpus")}>
              {(binding) => <MultiSelect id={binding.id} value={binding.value} onChange={binding.onChange} placeholder={t("create.gpusAuto")}
                options={chosen.gpus.map((gpu) => ({ value: String(gpu.index), label: t(gpu.free ? "create.gpuFree" : "create.gpuBusy", { index: gpu.index }) }))} />}
            </FormField>
          )}
        </div>
      )}
    </>
  );
}
