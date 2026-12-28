/** Keeping what the plugin draws on a chart in place: it sits in the plugin layer, not in the chart. */

/**
 * Run `position` now, and again as the page scrolls, resizes or moves, at most once a frame. What it
 * returns stops that.
 */
export function follow (win: Window & typeof globalThis, elements: readonly Element[], position: () => void): () => void {
  let frame: number | undefined;
  const schedule = () => {
    frame ??= win.requestAnimationFrame(() => {
      frame = undefined;
      position();
    });
  };
  position();
  win.addEventListener('scroll', schedule, true);
  win.addEventListener('resize', schedule);
  const observer = typeof win.ResizeObserver === 'function' ? new win.ResizeObserver(schedule) : undefined;
  elements.forEach((element) => observer?.observe(element));
  // The page around an element moves it without resizing it: a chart above it that grew.
  observer?.observe(win.document.documentElement);
  if (win.document.body) observer?.observe(win.document.body);
  return () => {
    if (frame !== undefined) win.cancelAnimationFrame(frame);
    win.removeEventListener('scroll', schedule, true);
    win.removeEventListener('resize', schedule);
    observer?.disconnect();
  };
}
