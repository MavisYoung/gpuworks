import { useForm } from "react-hook-form";
import { z } from "zod";
import { zodResolver } from "@hookform/resolvers/zod";
import { useTranslation } from "react-i18next";
import { usePolling } from "../../api";
import { computeContainerApi, type SSHKey } from "../../computeContainerApi";
import ResourceTable, { type ResourceColumn } from "../../components/resourceTable/ResourceTable";
import { TableAction } from "../../components/resourceTable/TableAction";
import { Button } from "../../components/ui/button";
import { Input } from "../../components/ui/input";
import { Textarea } from "../../components/ui/textarea";
import { formatTime } from "../../i18n/datetime";
import { ConfirmPopover } from "../../ui-kit/ConfirmPopover";
import { FormField } from "../../ui-kit/form/FormField";
import { Notice } from "../../ui-kit/Notice";
import FormDialog from "./FormDialog";

export default function SSHKeysTab({ addOpen, onAddOpen }: { addOpen: boolean; onAddOpen: (open: boolean) => void }) {
  const { t } = useTranslation("computeContainers");
  const list = usePolling(() => computeContainerApi.sshKeys(), 0, []);
  const refresh = () => { void list.refresh(); };
  const columns: ResourceColumn<SSHKey>[] = [
    { key: "name", title: t("columns.name"), width: 200, role: "name", render: (_: unknown, row) => row.name, sortValue: (row) => row.name },
    { key: "fingerprint", title: t("columns.fingerprint"), width: 460, lines: 2, render: (_: unknown, row) => <code>{row.fingerprint}</code> },
    { key: "created_at", title: t("columns.created"), width: 170, render: (_: unknown, row) => formatTime(row.created_at), sortValue: (row) => row.created_at },
    {
      key: "actions", title: t("columns.actions"), width: 90, role: "actions",
      render: (_: unknown, row) => (
        <ConfirmPopover destructive title={t("keys.removeTitle", { name: row.name })}
          onConfirm={async () => { await computeContainerApi.removeSSHKey(row.id); refresh(); }}
          trigger={<TableAction icon="delete" label={t("keys.remove", { name: row.name })} />}>
          <p>{t("keys.removeBody")}</p>
        </ConfirmPopover>
      ),
    },
  ];
  return (
    <>
      <ResourceTable<SSHKey>
        tableId="compute-container-ssh-keys"
        rowKey="id"
        columns={columns}
        data={list.data?.items ?? []}
        loading={list.loading}
        loadingRows={2}
        error={!list.loading && !list.data ? list.error : null}
        errorContent={<Notice tone="danger" role="alert" title={t("loadFailed")} action={<Button variant="secondary" onClick={() => void list.refetch()}>{t("retry")}</Button>}>{list.error?.message}</Notice>}
        onRefresh={() => void list.refetch()}
        updatedAt={list.updatedAt}
        search={{ label: t("keys.search"), text: (row) => [row.name, row.fingerprint], emptyDescription: t("keys.noMatch") }}
        emptyDescription={t("keys.empty")}
        emptyAction={<Button variant="primary" onClick={() => onAddOpen(true)}>{t("keys.add")}</Button>}
      />
      {addOpen && <AddKeyDialog onClose={() => onAddOpen(false)} onDone={refresh} />}
    </>
  );
}

function AddKeyDialog({ onClose, onDone }: { onClose: () => void; onDone: () => void }) {
  const { t } = useTranslation("computeContainers");
  const schema = z.object({ name: z.string(), publicKey: z.string().trim().min(1, t("keys.publicKeyRequired")) });
  const form = useForm<z.infer<typeof schema>>({ resolver: zodResolver(schema), shouldFocusError: false, defaultValues: { name: "", publicKey: "" } });
  return (
    <FormDialog title={t("keys.add")} submitLabel={t("keys.add")} form={form} onClose={onClose} onSubmit={async ({ name, publicKey }) => {
      await computeContainerApi.addSSHKey({ ...(name.trim() ? { name: name.trim() } : {}), public_key: publicKey });
      onDone();
    }}>
      <FormField control={form.control} name="publicKey" label={t("keys.publicKey")} description={t("keys.publicKeyPaste")} required>
        {(binding) => <Textarea {...binding} rows={4} autoFocus />}
      </FormField>
      <FormField control={form.control} name="name" label={t("keys.name")} description={t("keys.nameEmpty")}>
        {(binding) => <Input {...binding} />}
      </FormField>
    </FormDialog>
  );
}
