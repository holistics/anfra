/** How long something took: "12s", "3m 05s", "1h 02m". */
export function formatDuration (ms: number): string {
  const seconds = Math.max(1, Math.floor(ms / 1000)); // never "0s", which reads as nothing happened
  const minutes = Math.floor(seconds / 60);
  const pad = (count: number) => String(count).padStart(2, '0');
  if (!minutes) return `${seconds}s`;
  return minutes < 60 ? `${minutes}m ${pad(seconds % 60)}s` : `${Math.floor(minutes / 60)}h ${pad(minutes % 60)}m`;
}
