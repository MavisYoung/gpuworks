import { z } from "zod";
import type { TFunction } from "i18next";
import type { ComputeContainer, ComputeContainerCreateRequest, ComputeContainerOffer, ComputeContainerStartRequest } from "../../computeContainerApi";
import { portRequest, type PortDraft } from "./PortFields";
import { GIB } from "./volumeDisplay";

export type CreateValues = {
  name: string;
  image: string;
  /** What runs besides SSH: nothing, the image's program, or `command`. */
  launch: "none" | "image" | "command";
  command: string;
  /** offerKey of the chosen GPU model. */
  model: string;
  count: number | null;
  /** Empty lets the server choose. */
  node: string;
  gpuIndexes: string[];
  /** Empty is the site's own size. */
  cpuCores: number | null;
  memoryGiB: number | null;
  volumeMode: "new" | "existing" | "none";
  volumeName: string;
  storageId: string;
  limitGiB: number | null;
  volumeId: string;
  mounts: string[];
  ports: PortDraft[];
  env: { name: string; value: string }[];
  sshUser: string;
};

export const offerKey = (offer: Pick<ComputeContainerOffer, "vendor" | "model">) => `${offer.vendor}/${offer.model}`;

export const createDefaults = (image = ""): CreateValues => ({
  name: "", image, launch: "none", command: "", model: "", count: 1, node: "", gpuIndexes: [], cpuCores: null, memoryGiB: null,
  volumeMode: "new", volumeName: "", storageId: "", limitGiB: null, volumeId: "",
  mounts: [], ports: [], env: [], sshUser: "",
});

/** The form's GPU part as the container has it; cards the site no longer offers are chosen anew. */
export function startDefaults(container: ComputeContainer, offers: ComputeContainerOffer[]): CreateValues {
  const { gpu } = container;
  const offered = offers.some((offer) => offerKey(offer) === offerKey(gpu));
  return { ...createDefaults(container.image), name: container.name, model: offered ? offerKey(gpu) : "", count: gpu.count, volumeMode: "none" };
}

/** Only what the form cannot be sent without; every rule about the values is the server's. */
export function createSchema(t: TFunction<"computeContainers">) {
  return z.custom<CreateValues>().superRefine((values, ctx) => {
    const need = (path: keyof CreateValues, message: string) => ctx.addIssue({ code: "custom", path: [path], message });
    if (!values.name.trim()) need("name", t("create.nameRequired"));
    if (!values.image.trim()) need("image", t("create.imageRequired"));
    if (values.launch === "command" && !values.command.trim()) need("command", t("create.commandRequired"));
    if (values.count !== 0 && !values.model) need("model", t("create.modelRequired"));
    if (values.volumeMode === "new" && !values.storageId) need("storageId", t("create.storageRequired"));
    if (values.volumeMode === "existing" && !values.volumeId) need("volumeId", t("create.volumeRequired"));
  });
}

function gpuRequest(values: CreateValues, offers: ComputeContainerOffer[]): ComputeContainerCreateRequest["gpu"] {
  if (values.count === 0) return { count: 0 };
  const offer = offers.find((item) => offerKey(item) === values.model);
  const indexes = values.node ? values.gpuIndexes.map(Number) : [];
  return {
    vendor: offer?.vendor,
    model: offer?.model,
    count: indexes.length || (values.count ?? 1),
    ...(values.node ? { node_uuid: values.node } : {}),
    ...(indexes.length ? { gpu_indexes: indexes } : {}),
  };
}

function sizeRequest({ cpuCores, memoryGiB }: CreateValues): ComputeContainerCreateRequest["size"] {
  if (cpuCores === null && memoryGiB === null) return undefined;
  return {
    ...(cpuCores === null ? {} : { cpu_millis: Math.round(cpuCores * 1000) }),
    ...(memoryGiB === null ? {} : { memory_bytes: Math.round(memoryGiB * GIB) }),
  };
}

/** Names the size also when it is left empty: that is the site's own, not the one the container had. */
export const startRequest = (values: CreateValues, offers: ComputeContainerOffer[]): ComputeContainerStartRequest =>
  ({ gpu: gpuRequest(values, offers), size: sizeRequest(values) ?? {} });

export function createRequest(values: CreateValues, offers: ComputeContainerOffer[]): ComputeContainerCreateRequest {
  const volume: ComputeContainerCreateRequest["volume"] = values.volumeMode === "existing"
    ? { id: values.volumeId }
    : values.volumeMode === "new"
      // An empty name lets the server take the container's.
      ? { name: values.volumeName.trim(), storage_id: Number(values.storageId), ...(values.limitGiB === null ? {} : { limit_bytes: Math.round(values.limitGiB * GIB) }) }
      : undefined;
  const mounts = values.mounts.map((mount) => {
    const [kind, id] = mount.split(":");
    return { kind: kind as "model" | "shared", id: Number(id) };
  });
  const ports = values.ports.filter((port) => port.port !== null).map(portRequest);
  const env = Object.fromEntries(values.env.filter((item) => item.name.trim()).map((item) => [item.name.trim(), item.value]));
  const size = sizeRequest(values);
  return {
    name: values.name.trim(),
    image: values.image.trim(),
    ...(values.launch === "image" ? { run_program: true } : {}),
    ...(values.launch === "command" ? { entrypoint: ["/bin/sh", "-c", values.command.trim()] } : {}),
    gpu: gpuRequest(values, offers),
    ...(size ? { size } : {}),
    ...(volume ? { volume } : {}),
    ...(mounts.length ? { mounts } : {}),
    ...(ports.length ? { ports } : {}),
    ...(Object.keys(env).length ? { env } : {}),
    ...(values.sshUser.trim() ? { ssh_user: values.sshUser.trim() } : {}),
  };
}
