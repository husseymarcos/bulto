// Phone cameras produce 3 to 12 MB photos and the catalog shows them at 800px, so shrink
// them here: the upload is quick on a bad signal and stays far under the server's limit.
const smallEnough = 400 * 1024;
const webTypes = ['image/jpeg', 'image/png', 'image/webp', 'image/gif'];

/** A light JPEG of `file`, or `file` itself when it is already light or this browser can't read it. */
export function shrinkPhoto(file: File): Promise<File> {
    return shrink(file, 1600, 'image/jpeg', 'foto.jpg');
}

/** Like `shrinkPhoto`, but a PNG: the server needs the transparency to pick a background. */
export function shrinkLogo(file: File): Promise<File> {
    return shrink(file, 1024, 'image/png', 'logo.png');
}

async function shrink(file: File, maxSide: number, type: 'image/jpeg' | 'image/png', name: string): Promise<File> {
    if (file.size <= smallEnough && webTypes.includes(file.type)) return file;
    try {
        const bitmap = await createImageBitmap(file);
        const scale = Math.min(1, maxSide / Math.max(bitmap.width, bitmap.height));
        const canvas = document.createElement('canvas');
        canvas.width = Math.round(bitmap.width * scale);
        canvas.height = Math.round(bitmap.height * scale);
        const context = canvas.getContext('2d');
        if (!context) return file;
        if (type === 'image/jpeg') {
            // JPEG has no transparency; without this, clear areas of a PNG turn black.
            context.fillStyle = '#fff';
            context.fillRect(0, 0, canvas.width, canvas.height);
        }
        context.drawImage(bitmap, 0, 0, canvas.width, canvas.height);
        bitmap.close();
        const blob = await new Promise<Blob | null>((resolve) => canvas.toBlob(resolve, type, 0.85));
        if (!blob || (blob.size >= file.size && webTypes.includes(file.type))) return file;
        return new File([blob], name, { type });
    } catch {
        return file;
    }
}
