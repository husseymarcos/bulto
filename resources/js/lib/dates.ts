// Dates as the business reads them. Bulto's days run in Argentina (UTC-3 all
// year), as in Go's reports, whatever time zone the phone is set to. An
// instant is an ISO timestamp; a day is a plain "2026-12-24".

const OFFSET_MS = 3 * 3_600_000;
const DAY_MS = 86_400_000;

/** The instant moved so that its UTC fields read as Argentine time. */
const local = (instant: string | number) => new Date(new Date(instant).getTime() - OFFSET_MS);

const dayNumber = (instant: string | number) => Math.floor(local(instant).getTime() / DAY_MS);

const dateTime = new Intl.DateTimeFormat('es-AR', {
    day: 'numeric',
    month: 'numeric',
    year: 'numeric',
    hour: '2-digit',
    minute: '2-digit',
    hourCycle: 'h23',
    timeZone: 'UTC',
});

/** "23/12/2026, 23:30": some browsers print es-AR hours up to 12 with no a. m. or p. m. */
export const formatDateTime = (instant: string) => dateTime.format(local(instant));

/** "24/12/2026" */
export const formatDate = (instant: string) => local(instant).toLocaleDateString('es-AR', { timeZone: 'UTC' });

/** "hoy", "ayer", "hace 5 días"… counted in calendar days. */
export function ago(instant: string, now = Date.now()): string {
    const days = Math.max(0, dayNumber(now) - dayNumber(instant));
    if (days === 0) return 'hoy';
    if (days === 1) return 'ayer';
    if (days < 60) return `hace ${days} días`;
    if (days < 730) return `hace ${Math.floor(days / 30)} meses`;
    return `hace ${Math.floor(days / 365)} años`;
}

/** The value a datetime-local input shows for an instant. */
export const toDateTimeInput = (instant?: string | null) => (instant ? local(instant).toISOString().slice(0, 16) : '');

/** The instant typed in a datetime-local input, or null when it is empty. */
export const fromDateTimeInput = (value: string) => (value ? new Date(`${value}-03:00`).toISOString() : null);

export const today = (now = Date.now()) => local(now).toISOString().slice(0, 10);

const midnight = (day: string) => new Date(`${day}T00:00:00Z`);

export const addDays = (day: string, days: number) =>
    new Date(midnight(day).getTime() + days * DAY_MS).toISOString().slice(0, 10);

const shortDay = new Intl.DateTimeFormat('es-AR', { day: 'numeric', month: 'short', timeZone: 'UTC' });
const longDay = new Intl.DateTimeFormat('es-AR', {
    weekday: 'short',
    day: 'numeric',
    month: 'short',
    timeZone: 'UTC',
});

/** "24 dic" */
export const formatDay = (day: string) => shortDay.format(midnight(day));

/** "jue, 24 dic" */
export const formatLongDay = (day: string) => longDay.format(midnight(day));
