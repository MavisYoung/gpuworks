import { useTranslation } from "react-i18next";
import { Input } from "../../../components/ui/input";
import { AutoTextarea } from "../../../ui-kit/AutoTextarea";
import { FormField } from "../../../ui-kit/form/FormField";
import { OptionSelect } from "../../../ui-kit/OptionSelect";
import { Switch } from "../../../ui-kit/Switch";
import PolicyCard, { type PolicyProps } from "./PolicyCard";
import { lines, usePolicyForm } from "./usePolicyForm";

const MODES = ["open", "internet", "allowlist"] as const;

/** What containers reach, and who may reach their HTTP ports. */
export default function NetworkCard({ policy, save }: PolicyProps) {
  const { t } = useTranslation("settings");
  const form = usePolicyForm({
    network_mode: policy.network_mode, allow: policy.allow_networks.join("\n"), deny: policy.deny_networks.join("\n"),
    container_network: policy.container_network, public_ports: policy.public_ports,
  });
  const mode = form.watch("network_mode");
  return (
    <PolicyCard title={t("computeContainers.network.title")} form={form} onSave={({ allow, deny, ...values }) => save({ ...values, allow_networks: lines(allow), deny_networks: lines(deny) })}>
      <FormField control={form.control} name="network_mode" label={t("computeContainers.network.mode")} description={t(`computeContainers.network.${mode}Help`)}>
        {(binding) => <OptionSelect id={binding.id} value={binding.value} onChange={binding.onChange} options={MODES.map((value) => ({ value, label: t(`computeContainers.network.${value}`) }))} />}
      </FormField>
      <FormField control={form.control} name="allow" label={t("computeContainers.network.allow")} description={t("computeContainers.network.allowHelp")}>
        {(binding) => <AutoTextarea {...binding} minRows={2} maxRows={10} />}
      </FormField>
      {mode !== "allowlist" && (
        <FormField control={form.control} name="deny" label={t("computeContainers.network.deny")} description={t("computeContainers.network.denyHelp")}>
          {(binding) => <AutoTextarea {...binding} minRows={2} maxRows={10} />}
        </FormField>
      )}
      <FormField control={form.control} name="container_network" label={t("computeContainers.network.container")} description={t("computeContainers.network.containerHelp")}>
        {(binding) => <Input {...binding} />}
      </FormField>
      <FormField control={form.control} name="public_ports" label={<span className="sr-only">{t("computeContainers.network.publicPorts")}</span>} description={t("computeContainers.network.publicPortsHelp")}>
        {(binding) => <Switch label={t("computeContainers.network.publicPorts")} checked={binding.value} onCheckedChange={binding.onChange} />}
      </FormField>
    </PolicyCard>
  );
}
