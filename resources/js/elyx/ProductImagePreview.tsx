import type { ComponentProps } from 'react';
import { ProductImage } from '../components/Catalog';
import { photoUrl, type ProductPhoto } from './productPhotos';

/** ProductImage for Elyx designs, with its photo picked by name instead of a URL. */
export function ProductImagePreview({
    photo = 'none',
    ...props
}: Omit<ComponentProps<typeof ProductImage>, 'src'> & {
    /** Mock product photo; `none` shows the empty placeholder. */
    photo?: ProductPhoto;
}) {
    return <ProductImage {...props} src={photoUrl(photo)} />;
}
