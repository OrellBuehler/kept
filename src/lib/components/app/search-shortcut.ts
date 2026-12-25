export function isSearchShortcut(
  event: {
    key: string;
    ctrlKey: boolean;
    metaKey: boolean;
    altKey: boolean;
    shiftKey: boolean;
    defaultPrevented: boolean;
    isComposing: boolean;
  },
  context: { typing: boolean; dialogOpen: boolean },
): boolean {
  const { key, ctrlKey, metaKey, altKey, shiftKey } = event;
  if (event.defaultPrevented || event.isComposing) return false;
  if ((ctrlKey || metaKey) && !altKey && !shiftKey) {
    return key.toLowerCase() === "k";
  }
  // Shift stays allowed: several layouts type "/" with it.
  if (key !== "/" || metaKey || (ctrlKey && !altKey)) return false;
  return !context.typing && !context.dialogOpen;
}
