import type { ReactNode } from "react";
import { useTranslation } from "react-i18next";
import type { PortProtocol, PortRequest, PortVisibility } from "../../computeContainerApi";
import { Input } from "../../components/ui/input";
import { NumberInput } from "../../ui-kit/NumberInput";
import { OptionSelect } from "../../ui-kit/OptionSelect";

export type PortDraft = { port: number | null; name: string; protocol: PortProtocol; visibility: PortVisibility };

/** A port is public unless the site allows none, as the server has it. */
export const emptyPort = (publicPorts: boolean): PortDraft => ({ port: null, name: "", protocol: "http", visibility: publicPorts ? "public" : "private" });

/** The request for a port as typed. A TCP connection says nothing about who opened it, so it has no access choice. */
export function portRequest(draft: PortDraft): PortRequest {
  return {
    port: draft.port ?? 0,
    ...(draft.name.trim() ? { name: draft.name.trim() } : {}),
    protocol: draft.protocol,
    ...(draft.protocol === "http" ? { visibility: draft.visibility } : {}),
  };
}

export const visibilityOptions = (t: (key: "port.private" | "port.public") => string, publicPorts: boolean) => [
  ...(publicPorts ? [{ value: "public", label: t("port.public") }] : []),
  { value: "private", label: t("port.private") },
];

export default function PortFields({ value, onChange, publicPorts, children }: { value: PortDraft; onChange: (value: PortDraft) => void; publicPorts: boolean; children?: ReactNode }) {
  const { t } = useTranslation("computeContainers");
  const set = (patch: Partial<PortDraft>) => onChange({ ...value, ...patch });
  return (
    <div className="flex flex-wrap items-center gap-2">
      <div className="w-28">
        <NumberInput aria-label={t("port.number")} placeholder={t("port.number")} min={1} max={65535} precision={0} value={value.port} onChange={(port) => set({ port })} />
      </div>
      <Input aria-label={t("port.name")} placeholder={t("port.name")} className="w-36" value={value.name} onChange={(event) => set({ name: event.target.value })} />
      <div className="w-28">
        <OptionSelect aria-label={t("port.protocol")} value={value.protocol} onChange={(protocol) => set({ protocol: protocol as PortProtocol })} options={[{ value: "http", label: "HTTP" }, { value: "tcp", label: "TCP" }]} />
      </div>
      {value.protocol === "http" && (
        <div className="w-32">
          <OptionSelect aria-label={t("port.visibility")} value={value.visibility} onChange={(visibility) => set({ visibility: visibility as PortVisibility })} options={visibilityOptions(t, publicPorts)} />
        </div>
      )}
      {children}
    </div>
  );
}
