import { useState } from "react";
import { useTranslation } from "react-i18next";
import { APIError, apiErrorText } from "../../apiError";
import { computeContainerApi, type ComputeContainer, type GPURequest, type StartOption } from "../../computeContainerApi";
import { message } from "../../ui-kit/feedback";
import { applyStartOption, startOptionsOf } from "./startOptions";

export type StartRequest = { gpu?: GPURequest; wait?: boolean };
/** A start refused for want of cards, with what the server offers instead. */
export type RefusedStart = { container: ComputeContainer; request: StartRequest; options: StartOption[]; reason: string };

/** The calls that change a container, shared by the list's rows and the drawer. */
export function useContainerActions(changed: () => void) {
  const { t: tCommon } = useTranslation("common");
  const [pending, setPending] = useState<string | null>(null);
  const [refused, setRefused] = useState<RefusedStart | null>(null);

  const run = async (id: string, call: () => Promise<unknown>) => {
    setPending(id);
    try {
      await call();
      changed();
      return true;
    } catch (error) {
      message.error(apiErrorText(tCommon, error));
      return false;
    } finally {
      setPending(null);
    }
  };

  const start = async (container: ComputeContainer, request: StartRequest = {}) => {
    setPending(container.id);
    try {
      await computeContainerApi.start(container.id, request);
      setRefused(null);
      changed();
    } catch (error) {
      const options = startOptionsOf(error);
      if (error instanceof APIError && options.length) setRefused({ container, request, options, reason: apiErrorText(tCommon, error) });
      else {
        setRefused(null);
        message.error(apiErrorText(tCommon, error));
      }
    } finally {
      setPending(null);
    }
  };

  return {
    pending,
    refused,
    dismiss: () => setRefused(null),
    start,
    chooseOption: (option: StartOption) => (refused ? start(refused.container, applyStartOption(refused.request, option)) : Promise.resolve()),
    stop: (id: string) => run(id, () => computeContainerApi.stop(id)),
    restart: (id: string) => run(id, () => computeContainerApi.restart(id)),
    remove: (id: string) => run(id, () => computeContainerApi.remove(id)),
  };
}

export type ContainerActions = ReturnType<typeof useContainerActions>;
