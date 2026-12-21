import { formatMoney } from '../lib/money';
import type { CartLine, TierLike } from '../pages/Catalog/cart';

export type DemoOrder = {
    buyerName: string;
    buyerNote: string;
    lines: CartLine<{ sku: string; name: string }, TierLike & { label: string }>[];
};

/** The WhatsApp text a real order sends; mirrors Order.WhatsAppMessage in Go. */
export function orderMessage({ buyerName, buyerNote, lines }: DemoOrder): string {
    let units = 0;
    let total = 0n;
    const items = lines.map(({ product, tier, packs, packCents }, i) => {
        const lineUnits = packs * tier.units_per_pack;
        const subtotal = packCents * BigInt(packs);
        units += lineUnits;
        total += subtotal;
        return [
            `${i + 1}. *${product.sku}* · ${product.name}`,
            `   ${packs} × ${tier.label} = ${lineUnits} u.`,
            `   ${formatMoney(tier.unit_price_cents, 'ARS')} c/u · Subtotal: ${formatMoney(subtotal, 'ARS')}`,
        ].join('\n');
    });
    const name = buyerName.trim();
    const note = buyerNote.trim();
    return [
        `*Nuevo pedido*${name && ` de ${name}`}`,
        ...items,
        `Total unidades: ${units}\n*Total: ${formatMoney(total, 'ARS')}*`,
        ...(note ? [`Nota: ${note}`] : []),
    ].join('\n\n');
}
