import { useEffect, useState } from "react";
import { api, type ImageCatalogEntry, type Model, type Storage } from "../../api";
import { computeContainerApi, type ComputeContainerOffer, type ComputeContainerVolume, type SharedDir } from "../../computeContainerApi";

export interface CreateOptions {
  offers: ComputeContainerOffer[];
  storages: Storage[];
  volumes: ComputeContainerVolume[];
  models: Model[];
  sharedDirs: SharedDir[];
  /** Suggestions for the image field; any reference may be typed. */
  images: ImageCatalogEntry[];
}

async function read(): Promise<CreateOptions> {
  const [offers, storages, volumes, models, sharedDirs, images] = await Promise.all([
    computeContainerApi.offers(),
    api.storages(),
    computeContainerApi.volumes(true),
    api.models(),
    computeContainerApi.sharedDirs(),
    // Without the catalog the image is still typed by hand.
    api.imageVersions().catch(() => ({ items: [] as ImageCatalogEntry[], total: 0 })),
  ]);
  return { offers: offers.items, storages: storages.items, volumes: volumes.items, models: models.items, sharedDirs: sharedDirs.items, images: images.items };
}

/** What a container can be created with, read when the dialog opens. */
export function useCreateOptions() {
  const [options, setOptions] = useState<CreateOptions | null>(null);
  const [error, setError] = useState<Error | null>(null);
  const [attempt, setAttempt] = useState(0);
  useEffect(() => {
    let live = true;
    setError(null);
    read().then(
      (found) => { if (live) setOptions(found); },
      (cause: unknown) => { if (live) setError(cause instanceof Error ? cause : new Error(String(cause))); },
    );
    return () => { live = false; };
  }, [attempt]);
  return { options, error, retry: () => setAttempt((n) => n + 1) };
}
