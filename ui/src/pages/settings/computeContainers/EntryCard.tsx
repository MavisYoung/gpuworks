import { useEffect } from "react";
import { useTranslation } from "react-i18next";
import type { ComputeContainerEntry } from "../../../computeContainerApi";
import { Input } from "../../../components/ui/input";
import { AutoTextarea } from "../../../ui-kit/AutoTextarea";
import { FormField } from "../../../ui-kit/form/FormField";
import { Notice } from "../../../ui-kit/Notice";
import { Switch } from "../../../ui-kit/Switch";
import DoorStatus from "./DoorStatus";
import PolicyCard, { type PolicyProps } from "./PolicyCard";
import { lines, usePolicyForm } from "./usePolicyForm";

/** How long after a change the server is asked what became of it. */
const SETTLE_MS = 1500;

type Values = { ssh: boolean; sshListen: string; sshAddress: string; http: boolean; httpListen: string; httpAddress: string };

const toEntry = (values: Values): ComputeContainerEntry => ({
  ssh_listen: values.ssh ? lines(values.sshListen) : [], ssh_address: values.ssh ? values.sshAddress.trim() : "",
  http_listen: values.http ? values.httpListen.trim() : "", http_address: values.http ? values.httpAddress.trim() : "",
});

/** The SSH gateway and the addresses of HTTP ports: switched here, in effect at once, with what became of them. */
export default function EntryCard({ policy, save, refresh }: PolicyProps & { refresh: () => void }) {
  const { t } = useTranslation("settings");
  const { entry, entry_state: state } = policy;
  const form = usePolicyForm<Values>({
    ssh: entry.ssh_listen.length > 0, sshListen: entry.ssh_listen.join("\n") || state.suggested_ssh_listen, sshAddress: entry.ssh_address,
    http: Boolean(entry.http_listen || entry.http_address), httpListen: entry.http_listen || (entry.http_address ? "" : state.suggested_http_listen), httpAddress: entry.http_address,
  });
  const [ssh, http] = form.watch(["ssh", "http"]);
  // The server starts listening after it has answered the change.
  const waiting = [state.ssh, state.http].some((door) => door && !door.listening && door.failures.length === 0);
  useEffect(() => {
    if (!waiting) return;
    const timer = window.setTimeout(refresh, SETTLE_MS);
    return () => window.clearTimeout(timer);
  }, [waiting, refresh, policy]);

  return (
    <PolicyCard title={t("computeContainers.entry.title")} description={t("computeContainers.entry.description")} form={form} locked={state.from_file} onSave={(values) => save({ entry: toEntry(values) })}>
      {state.from_file && <Notice tone="info" title={t("computeContainers.entry.fromFile")} />}
      {!state.from_file && (
        <FormField control={form.control} name="ssh" label={<span className="sr-only">{t("computeContainers.entry.ssh")}</span>} description={t("computeContainers.entry.sshHelp")}>
          {(binding) => <Switch label={t("computeContainers.entry.ssh")} checked={binding.value} onCheckedChange={binding.onChange} />}
        </FormField>
      )}
      {!state.from_file && ssh && (
        <div className="grid grid-cols-1 gap-4 sm:grid-cols-2">
          <FormField control={form.control} name="sshListen" label={t("computeContainers.entry.listen")} description={t("computeContainers.entry.sshListenHelp")}>
            {(binding) => <AutoTextarea {...binding} minRows={1} maxRows={4} />}
          </FormField>
          <FormField control={form.control} name="sshAddress" label={t("computeContainers.entry.sshAddress")} description={t("computeContainers.entry.sshAddressHelp")}>
            {(binding) => <Input {...binding} />}
          </FormField>
        </div>
      )}
      {state.ssh && <DoorStatus name={t("computeContainers.entry.ssh")} door={state.ssh} />}
      {!state.from_file && (
        <FormField control={form.control} name="http" label={<span className="sr-only">{t("computeContainers.entry.http")}</span>} description={t("computeContainers.entry.httpHelp")}>
          {(binding) => <Switch label={t("computeContainers.entry.http")} checked={binding.value} onCheckedChange={binding.onChange} />}
        </FormField>
      )}
      {!state.from_file && http && (
        <div className="grid grid-cols-1 gap-4 sm:grid-cols-2">
          <FormField control={form.control} name="httpListen" label={t("computeContainers.entry.httpListen")} description={t("computeContainers.entry.httpListenHelp")}>
            {(binding) => <Input {...binding} />}
          </FormField>
          <FormField control={form.control} name="httpAddress" label={t("computeContainers.entry.httpAddress")} description={t("computeContainers.entry.httpAddressHelp")}>
            {(binding) => <Input {...binding} />}
          </FormField>
        </div>
      )}
      {state.http && <DoorStatus name={t("computeContainers.entry.http")} door={state.http} />}
      {state.http_on_console_host && <Notice tone="info" title={t("computeContainers.entry.sameHost")}>{t("computeContainers.entry.sameHostHint")}</Notice>}
    </PolicyCard>
  );
}
