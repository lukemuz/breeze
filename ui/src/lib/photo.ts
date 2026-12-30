/** Longest side of a photo after shrinking. Models look at no more than about this. */
const EDGE = 2048;
/** Four of these still fit in one message. */
const KEEP = 2 * 1024 * 1024;
const READY = ['image/png', 'image/jpeg', 'image/webp', 'image/gif'];

/** The size a picture shrinks to. Small ones stay as they are. */
export function fitPhoto(width: number, height: number, edge = EDGE) {
  const scale = Math.min(1, edge / Math.max(width, height));
  return { width: Math.max(1, Math.round(width * scale)), height: Math.max(1, Math.round(height * scale)) };
}

/** Makes a photo from a camera small enough to send, in a format every model reads. */
export async function shrinkPhoto(file: File): Promise<File> {
  if (file.size <= KEEP && READY.includes(file.type)) return file;
  const url = URL.createObjectURL(file);
  const canvas = document.createElement('canvas');
  try {
    const picture = new Image();
    picture.src = url;
    await picture.decode();
    Object.assign(canvas, fitPhoto(picture.naturalWidth, picture.naturalHeight));
    const paint = canvas.getContext('2d')!;
    // JPEG has no transparency, which would turn black.
    paint.fillStyle = '#fff';
    paint.fillRect(0, 0, canvas.width, canvas.height);
    paint.drawImage(picture, 0, 0, canvas.width, canvas.height);
    const small = await new Promise<Blob | null>((done) => canvas.toBlob(done, 'image/jpeg', 0.85));
    if (!small) throw new Error();
    return new File([small], file.name.replace(/\.[^.]*$/, '') + '.jpg', { type: 'image/jpeg' });
  } catch {
    throw new Error(`Could not read ${file.name}. Save it as a JPEG or PNG and try again.`);
  } finally {
    URL.revokeObjectURL(url);
    canvas.width = canvas.height = 0; // iOS keeps canvas memory for a long time.
  }
}
