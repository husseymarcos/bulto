// Mock product photos for Elyx designs (Unsplash, in diseño/imagenes/productos).
// Elyx props are plain text, so a design picks a photo by name instead of a URL.
import aceite from '../../../diseño/imagenes/productos/aceite.jpg?url';
import arroz from '../../../diseño/imagenes/productos/arroz.jpg?url';
import gaseosa from '../../../diseño/imagenes/productos/gaseosa.jpg?url';
import lavandina from '../../../diseño/imagenes/productos/lavandina.jpg?url';
import papel from '../../../diseño/imagenes/productos/papel.jpg?url';
import yerba from '../../../diseño/imagenes/productos/yerba.jpg?url';

export const productPhotos = { yerba, aceite, arroz, lavandina, gaseosa, papel } as const;

/** `none` shows the placeholder the app shows until the wholesaler uploads a photo. */
export type ProductPhoto = keyof typeof productPhotos | 'none';

export function photoUrl(photo: ProductPhoto): string | null {
    return photo === 'none' ? null : productPhotos[photo];
}
