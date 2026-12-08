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
