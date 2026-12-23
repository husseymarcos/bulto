export type MoneyCents = string | number | bigint;

function toCents(cents: MoneyCents): bigint {
    return typeof cents === 'bigint' ? cents : BigInt(String(cents));
}

function groupThousands(whole: bigint): string {
    return whole.toString().replace(/\B(?=(\d{3})+(?!\d))/g, '.');
}

export function currencySymbol(currency: string): string {
    return currency === 'USD' ? 'US$' : '$';
}

export function formatMoney(cents: MoneyCents | null | undefined, currency: string, hidden = false): string {
    if (hidden || cents === null || cents === undefined) return 'A cotizar';
    const value = toCents(cents);
    const negative = value < 0n;
    const abs = negative ? -value : value;
    const fraction = (abs % 100n).toString().padStart(2, '0');
    return `${negative ? '-' : ''}${currencySymbol(currency)} ${groupThousands(abs / 100n)},${fraction}`;
}

/** Whole major units only, truncated: "$ 1.234". No float division, no string surgery at call sites. */
export function formatMoneyWhole(cents: MoneyCents | null | undefined, currency: string): string {
    if (cents === null || cents === undefined) return 'A cotizar';
    const value = toCents(cents);
    const negative = value < 0n;
    const abs = negative ? -value : value;
    return `${negative ? '-' : ''}${currencySymbol(currency)} ${groupThousands(abs / 100n)}`;
}

/**
 * The editable form of a price: "18900" or "12,50", never grouped, never a
 * currency sign and with no ",00" tail. Ungrouped on purpose: in a free-text
 * input a thousands separator can be reinterpreted as a decimal mark while
 * the user edits digits ("18.900" minus a zero reads as 18,90). Grouping
 * belongs to read-only display (formatMoney); whatever the user leaves in
 * the input goes back to Go as raw text and is parsed there, grouped or not.
 */
export function formatMoneyInput(cents: MoneyCents | null | undefined): string {
    if (cents === null || cents === undefined) return '';
    const value = toCents(cents);
    const negative = value < 0n;
    const abs = negative ? -value : value;
    const fraction = abs % 100n;
    const whole = `${negative ? '-' : ''}${abs / 100n}`;
    return fraction ? `${whole},${fraction.toString().padStart(2, '0')}` : whole;
}

/** Alias kept for existing imports; formatMoneyInput is the canonical name. */
export const moneyInput = formatMoneyInput;

/** Compact display: "$999", "$12k", "$1.5M". Integer BigInt rounding, no floats. */
export function formatCompactMoney(cents: MoneyCents | null | undefined, currency: string): string {
    if (cents === null || cents === undefined) return 'A cotizar';
    const value = toCents(cents);
    const negative = value < 0n;
    const abs = negative ? -value : value;
    const prefix = `${negative ? '-' : ''}${currencySymbol(currency)}`;
    if (abs >= 100_000_000n) {
        const tenths = (abs + 5_000_000n) / 10_000_000n;
        const whole = tenths / 10n;
        const tenth = tenths % 10n;
        return tenth ? `${prefix}${whole}.${tenth}M` : `${prefix}${whole}M`;
    }
    if (abs >= 100_000n) {
        return `${prefix}${(abs + 50_000n) / 100_000n}k`;
    }
    return `${prefix}${(abs + 50n) / 100n}`;
}

/**
 * Display-only preview parsing for live hints while typing (the savings
 * badge). Lenient and non-authoritative: its result is never submitted.
 * Persisted prices are sent as raw text and parsed solely by Go's
 * ParsePriceText, so a divergence here can only move a hint, never money.
 */
export function parseMoneyPreview(input: string): bigint | null {
    const cleaned = input.replace(/[^\d.,]/g, '');
    if (!/\d/.test(cleaned)) return null;
    const decimal = cleaned.match(/^(.*)[.,](\d{1,2})$/);
    const whole = (decimal ? decimal[1] : cleaned).replace(/[.,]/g, '') || '0';
    const fraction = decimal ? decimal[2].padEnd(2, '0') : '00';
    return BigInt(whole) * 100n + BigInt(fraction);
}
