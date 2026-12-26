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
  context: {
    typing: boolean;
    /** The field typed in belongs to a form that would lose its entries. */
    unsaved: boolean;
    dialogOpen: boolean;
    apple: boolean;
  },
): boolean {
  const { key, ctrlKey, metaKey, altKey, shiftKey } = event;
  if (event.defaultPrevented || event.isComposing) return false;
  if (context.dialogOpen || context.unsaved) return false;
  const [modifier, other] = context.apple
    ? [metaKey, ctrlKey]
    : [ctrlKey, metaKey];
  if (modifier && !other && !altKey && !shiftKey) {
    return key.toLowerCase() === "k";
  }
  // Shift stays allowed: several layouts type "/" with it.
  if (key !== "/" || metaKey || (ctrlKey && !altKey)) return false;
  return !context.typing;
}
