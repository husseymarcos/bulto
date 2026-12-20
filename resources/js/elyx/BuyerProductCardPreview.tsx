import type { ComponentProps } from 'react';
import { BuyerProductCard } from '../components/Catalog';
import { photoUrl, type ProductPhoto } from './productPhotos';

type CardProps = ComponentProps<typeof BuyerProductCard>;

/**
 * BuyerProductCard for Elyx designs: Elyx props take text, not lists, so the
 * presentations come in as one string, "Unidad · Caja x12", and are split
 * into the card's `tierLabels`, and the photo is picked by name. Everything
 * else passes straight through.
 */
export function BuyerProductCardPreview({
    tiers = 'Unidad · Caja x12',
    photo = 'none',
    ...props
}: Omit<CardProps, 'tierLabels' | 'thumbUrl' | 'onSelect' | 'nameFallback' | 'tiersFallback'> & {
    /** Presentations separated by " · ", as the card shows them. */
    tiers?: string;
    /** Mock product photo; `none` shows the empty placeholder. */
    photo?: ProductPhoto;
}) {
    const tierLabels = tiers
        .split('·')
        .map((label) => label.trim())
        .filter(Boolean);
    return <BuyerProductCard {...props} thumbUrl={photoUrl(photo)} tierLabels={tierLabels} />;
}
