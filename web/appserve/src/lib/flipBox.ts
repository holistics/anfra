// Per frame rather than keyframed: two interpolated scales multiply to 1 only at their ends, so a
// keyframed inverse would stretch the content in between.

/** A cubic-bezier easing, solved for x by Newton's method, with bisection where its slope is flat. */
export function cubicBezier (x1: number, y1: number, x2: number, y2: number): (t: number) => number {
  const ax = 1 + 3 * x1 - 3 * x2;
  const bx = 3 * x2 - 6 * x1;
  const cx = 3 * x1;
  const ay = 1 + 3 * y1 - 3 * y2;
  const by = 3 * y2 - 6 * y1;
  const cy = 3 * y1;
  const x = (s: number): number => ((ax * s + bx) * s + cx) * s;
  const y = (s: number): number => ((ay * s + by) * s + cy) * s;
  const dx = (s: number): number => (3 * ax * s + 2 * bx) * s + cx;
  return (t: number): number => {
    if (t <= 0) return 0;
    if (t >= 1) return 1;
    let s = t;
    for (let i = 0; i < 8; i++) {
      const err = x(s) - t;
      if (Math.abs(err) < 1e-5) return y(s);
      const d = dx(s);
      if (Math.abs(d) < 1e-6) break;
      s -= err / d;
    }
    let lo = 0;
    let hi = 1;
    s = t;
    while (hi - lo > 1e-5) {
      if (x(s) < t) lo = s;
      else hi = s;
      s = (lo + hi) / 2;
    }
    return y(s);
  };
}

/** The UI's ease-out, `--anfra-ease-out`. */
export const easeOut = cubicBezier(0.22, 1, 0.36, 1);

/**
 * Plays `box` from the rect it had (`first`, read before it changed) to the one it has now, while
 * `content`, which fills it about the same centre, is scaled by the inverse so text and corners
 * never stretch. Answers a function that stops it, leaving the box at its new size.
 */
export function flipBox (box: HTMLElement, content: HTMLElement, first: DOMRect, radius: number, duration: number): () => void {
  const last = box.getBoundingClientRect();
  const sx0 = first.width / last.width;
  const sy0 = first.height / last.height;
  if (!Number.isFinite(sx0) || !Number.isFinite(sy0) || (Math.abs(sx0 - 1) < 0.005 && Math.abs(sy0 - 1) < 0.005)) return () => {};
  // The scale property, not transform: an opening animation's transform would override an inline
  // one on the box, leaving only the content's inverse, while scale composes with it.
  const apply = (sx: number, sy: number): void => {
    box.style.scale = `${sx} ${sy}`;
    content.style.scale = `${1 / sx} ${1 / sy}`;
    box.style.borderRadius = `${radius / sx}px / ${radius / sy}px`;
  };
  const clear = (): void => {
    box.style.scale = '';
    content.style.scale = '';
    box.style.borderRadius = '';
  };
  let frame = 0;
  const start = performance.now();
  const step = (now: number): void => {
    const p = Math.min(1, (now - start) / duration);
    const e = easeOut(p);
    apply(sx0 + (1 - sx0) * e, sy0 + (1 - sy0) * e);
    if (p < 1) frame = requestAnimationFrame(step);
    else clear();
  };
  apply(sx0, sy0);
  frame = requestAnimationFrame(step);
  return () => {
    cancelAnimationFrame(frame);
    clear();
  };
}
