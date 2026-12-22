// Phone cameras produce 3 to 12 MB photos and the catalog shows them at 800px, so shrink
// them here: the upload is quick on a bad signal and stays far under the server's limit.
const maxSide = 1600;
const smallEnough = 400 * 1024;
const webTypes = ['image/jpeg', 'image/png', 'image/webp', 'image/gif'];

/** A light JPEG of `file`, or `file` itself when it is already light or this browser can't read it. */
export async function shrinkPhoto(file: File): Promise<File> {
    if (file.size <= smallEnough && webTypes.includes(file.type)) return file;
    try {
        const bitmap = await createImageBitmap(file);
        const scale = Math.min(1, maxSide / Math.max(bitmap.width, bitmap.height));
        const canvas = document.createElement('canvas');
        canvas.width = Math.round(bitmap.width * scale);
        canvas.height = Math.round(bitmap.height * scale);
        const context = canvas.getContext('2d');
        if (!context) return file;
        // JPEG has no transparency; without this, clear areas of a PNG turn black.
        context.fillStyle = '#fff';
        context.fillRect(0, 0, canvas.width, canvas.height);
        context.drawImage(bitmap, 0, 0, canvas.width, canvas.height);
        bitmap.close();
        const blob = await new Promise<Blob | null>((resolve) => canvas.toBlob(resolve, 'image/jpeg', 0.85));
        if (!blob || (blob.size >= file.size && webTypes.includes(file.type))) return file;
        return new File([blob], 'foto.jpg', { type: 'image/jpeg' });
    } catch {
        return file;
    }
}

const maxLogoSide = 512;

/** Downscales oversized logo uploads while preserving transparency for PNG/WebP logos. */
export async function shrinkLogo(file: File): Promise<File> {
    if (file.size <= smallEnough && webTypes.includes(file.type)) return file;
    try {
        const bitmap = await createImageBitmap(file);
        const scale = Math.min(1, maxLogoSide / Math.max(bitmap.width, bitmap.height));
        const canvas = document.createElement('canvas');
        canvas.width = Math.max(1, Math.round(bitmap.width * scale));
        canvas.height = Math.max(1, Math.round(bitmap.height * scale));
        const context = canvas.getContext('2d');
        if (!context) {
            bitmap.close();
            return file;
        }
        context.drawImage(bitmap, 0, 0, canvas.width, canvas.height);
        bitmap.close();
        const isJpeg = file.type === 'image/jpeg';
        const mime = isJpeg ? 'image/jpeg' : 'image/png';
        const blob = await new Promise<Blob | null>((resolve) =>
            canvas.toBlob(resolve, mime, isJpeg ? 0.9 : undefined),
        );
        if (!blob || (blob.size >= file.size && webTypes.includes(file.type))) return file;
        return new File([blob], isJpeg ? 'logo.jpg' : 'logo.png', { type: mime });
    } catch {
        return file;
    }
}
