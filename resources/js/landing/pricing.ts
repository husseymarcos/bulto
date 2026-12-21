import { formatMoney } from '../lib/money';

// Every number on the landing is illustrative demo data, kept in integer cents like the app.
export const tiers = [
    { name: 'Unidad', units: 1, percent: 100 },
    { name: 'Caja x12', units: 12, percent: 92 },
    { name: 'Bulto x48', units: 48, percent: 85 },
] as const;

export const money = (cents: number) => formatMoney(cents, 'ARS');

export const unitPrice = (cents: number, tier: number) => Math.round((cents * tiers[tier].percent) / 100);
