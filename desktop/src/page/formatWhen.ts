// When something last happened, for a list: the time today, "Yesterday", then the day and month.
const TIME = new Intl.DateTimeFormat('en-GB', { hour: '2-digit', minute: '2-digit' });
const DAY = new Intl.DateTimeFormat('en-GB', { day: 'numeric', month: 'short' });

export function formatWhen (at: Date, now: Date): string {
  const midnight = (daysAgo: number) => new Date(now.getFullYear(), now.getMonth(), now.getDate() - daysAgo);
  if (at >= midnight(0)) return TIME.format(at);
  return at >= midnight(1) ? 'Yesterday' : DAY.format(at);
}
