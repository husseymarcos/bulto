import type { ComponentProps } from 'react';
import { BuyerProductCard } from '../components/Catalog';

type CardProps = ComponentProps<typeof BuyerProductCard>;

/**
 * BuyerProductCard for Elyx designs: Elyx props take text, not lists, so the
 * presentations come in as one string, "Unidad · Caja x12", and are split
 * into the card's `tierLabels`. Everything else passes straight through.
 */
export function BuyerProductCardPreview({
    tiers = 'Unidad · Caja x12',
    ...props
}: Omit<CardProps, 'tierLabels' | 'onSelect' | 'nameFallback' | 'tiersFallback'> & {
    /** Presentations separated by " · ", as the card shows them. */
    tiers?: string;
}) {
    const tierLabels = tiers
        .split('·')
        .map((label) => label.trim())
        .filter(Boolean);
    return <BuyerProductCard {...props} tierLabels={tierLabels} />;
}
