import { expect, test } from 'vitest';
import { orderMessage } from './message';

// The Go side of this format is pinned in internal/catalog/whatsapp_test.go.
test('words the order like the WhatsApp message a real one sends', () => {
    const tier = {
        id: 3,
        label: 'Bulto x48',
        units_per_pack: 48,
        min_packs: 1,
        unit_price_cents: 382500,
        hidden: false,
    };
    const line = {
        product: { sku: 'AND-009', name: 'Vaso térmico 350 ml' },
        tier,
        packs: 2,
        packCents: 18360000n,
    };

    expect(orderMessage({ buyerName: ' Bazar Mitre ', buyerNote: 'Entregar martes', lines: [line] })).toBe(
        `*Nuevo pedido* de Bazar Mitre

1. *AND-009* · Vaso térmico 350 ml
   2 × Bulto x48 = 96 u.
   $ 3.825,00 c/u · Subtotal: $ 367.200,00

Total unidades: 96
*Total: $ 367.200,00*

Nota: Entregar martes`,
    );
});
