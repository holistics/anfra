/**
 * Whether the reader just clicked or typed in the frame (the browser's transient user activation),
 * for what the frame should start only on a reader's gesture, such as opening the panel or a mail
 * draft. It guards against slips, such as a call on load, and enforces nothing, because the
 * definition shares the frame's realm. True where the browser can't tell.
 */
export function activated (win: Window): boolean {
  const activation = (win.navigator as Navigator & { userActivation?: { isActive: boolean } }).userActivation;
  return activation ? activation.isActive : true;
}
