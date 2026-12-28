import { useState } from "react";
import { useTranslation } from "react-i18next";
import { useSearchParams } from "react-router-dom";
import PageHeader from "../../components/PageHeader";
import { Button } from "../../components/ui/button";
import { manifestGrants, useConsoleActions } from "../../extensions/featureAccess";
import { ConsoleIcon } from "../../ui-kit/consoleIcons";
import { TabItem, TabPanel, Tabs, TabsList } from "../../ui-kit/Tabs";
import ContainersTab from "./ContainersTab";
import ImagesTab from "./ImagesTab";
import SSHKeysTab from "./SSHKeysTab";
import VolumesTab from "./VolumesTab";

// Compute containers: the containers, their data volumes, the images saved from
// them and the SSH keys that log in to them. ?tab= names the tab, ?detail= the container whose drawer is open.
export default function ComputeContainersPage({ pollMs }: { pollMs?: number }) {
  const { t } = useTranslation("computeContainers");
  const { manifest } = useConsoleActions();
  const [params, setParams] = useSearchParams();
  const [creating, setCreating] = useState<"container" | "volume" | "key" | null>(null);
  const [image, setImage] = useState("");
  const canCreate = manifestGrants(manifest, "compute_containers.create");
  const canKeys = manifestGrants(manifest, "ssh_keys.manage");
  const asked = params.get("tab");
  const tab = asked === "volumes" || asked === "images" || (asked === "keys" && canKeys) ? asked : "containers";
  const change = (next: string) => {
    setCreating(null);
    setParams(next === "containers" ? {} : { tab: next });
  };
  const createFrom = (from: string) => {
    change("containers");
    setImage(from);
    setCreating("container");
  };
  const add = tab === "keys"
    ? { label: t("keys.add"), open: () => setCreating("key"), shown: canKeys }
    : tab === "volumes"
      ? { label: t("volumes.create"), open: () => setCreating("volume"), shown: canCreate }
      : { label: t("action.create"), open: () => createFrom(""), shown: canCreate && tab === "containers" };
  const closer = (open: boolean, kind: "container" | "volume" | "key") => setCreating(open ? kind : null);

  return (
    <>
      <PageHeader title={t("page.title")} description={t("page.description")}
        extra={add.shown ? <Button variant="primary" leadingIcon={ConsoleIcon.add} onClick={add.open}>{add.label}</Button> : undefined} />
      <Tabs value={tab} onValueChange={change} variant="underline">
        <TabsList activationMode="manual" aria-label={t("page.title")} className="mx-0 my-0">
          <TabItem value="containers" label={t("tabs.containers")} />
          <TabItem value="volumes" label={t("tabs.volumes")} />
          <TabItem value="images" label={t("tabs.images")} />
          {canKeys && <TabItem value="keys" label={t("tabs.sshKeys")} />}
        </TabsList>
        <TabPanel value="containers" className="pt-4">
          <ContainersTab createOpen={creating === "container"} createImage={image} onCreateOpen={(open) => { setImage(""); closer(open, "container"); }} pollMs={pollMs} />
        </TabPanel>
        <TabPanel value="volumes" className="pt-4">
          <VolumesTab createOpen={creating === "volume"} onCreateOpen={(open) => closer(open, "volume")} canCreate={canCreate} pollMs={pollMs} />
        </TabPanel>
        <TabPanel value="images" className="pt-4">
          <ImagesTab canCreate={canCreate} onCreateFrom={createFrom} pollMs={pollMs} />
        </TabPanel>
        {canKeys && (
          <TabPanel value="keys" className="pt-4">
            <SSHKeysTab addOpen={creating === "key"} onAddOpen={(open) => closer(open, "key")} />
          </TabPanel>
        )}
      </Tabs>
    </>
  );
}
