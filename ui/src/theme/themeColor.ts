import palette from "./palette.json";

/** Also read by the script in index.html, so that a page opens in the colour it had last time. */
const STORAGE_KEY = "gpuworks.theme-color";

/** Preview changes only the current document, never the next page's first paint. */
export function previewThemeColor(id: string) {
  if (!Object.hasOwn(palette.themeColors, id)) id = "";
  if (id) document.documentElement.dataset.themeColor = id;
  else delete document.documentElement.dataset.themeColor;
  return id;
}

export function applyThemeColor(id: string) {
  id = previewThemeColor(id);
  try {
    if (id) localStorage.setItem(STORAGE_KEY, id);
    else localStorage.removeItem(STORAGE_KEY);
  } catch { /* The next page starts in the default colour until the branding loads. */ }
}

export function themeColorPalette(id: string) {
  if (!Object.hasOwn(palette.themeColors, id)) return undefined;
  return palette.themeColors[id as keyof typeof palette.themeColors];
}
