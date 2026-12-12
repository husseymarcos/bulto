export function formatMoney(
    cents: string | number | bigint | null | undefined,
    currency: string,
    hidden = false,
): string {
    if (hidden || cents === null || cents === undefined) return 'A cotizar';
    const value = typeof cents === 'bigint' ? cents : BigInt(String(cents));
    const negative = value < 0n;
    const abs = negative ? -value : value;
    const whole = (abs / 100n).toString().replace(/\B(?=(\d{3})+(?!\d))/g, '.');
    const fraction = (abs % 100n).toString().padStart(2, '0');
    return `${negative ? '-' : ''}${currency === 'USD' ? 'US$' : '$'} ${whole},${fraction}`;
}

/**
 * Reads a price as an Argentine wholesaler types it ("18.900", "12,50",
 * "1.234,5") into minor units. A separator followed by one or two digits is
 * the decimal mark; any other is a thousands separator. Blank reads as null.
 */
export function parseMoney(input: string): number | null {
    const cleaned = input.replace(/[^\d.,]/g, '');
    if (!/\d/.test(cleaned)) return null;
    const decimal = cleaned.match(/^(.*)[.,](\d{1,2})$/);
    const whole = (decimal ? decimal[1] : cleaned).replace(/[.,]/g, '') || '0';
    const fraction = decimal ? decimal[2].padEnd(2, '0') : '00';
    return Number(whole) * 100 + Number(fraction);
}

/** The editable form of a price: "18900" or "12,50", never a currency sign. */
export function moneyInput(cents: number | null | undefined): string {
    if (cents === null || cents === undefined) return '';
    const whole = Math.floor(cents / 100);
    const fraction = cents % 100;
    return fraction ? `${whole},${String(fraction).padStart(2, '0')}` : String(whole);
}
