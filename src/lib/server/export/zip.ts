import { Zip, ZipDeflate } from "fflate";

export interface ZipEntry {
  name: string;
  bytes: Uint8Array;
  /** Already compressed (documents): kept as it is. */
  stored?: boolean;
}

/** How much of an entry goes into the archive per read of the response. */
const SLICE_BYTES = 256 * 1024;

/**
 * A ZIP written while it is downloaded: the next entry is only asked for when
 * the reader has taken the last one, so memory holds one file at a time.
 * fflate writes no ZIP64, so the caller keeps the total below 4 GB.
 *
 * Stored entries are DEFLATE level 0, not the ZIP method "stored": the sizes
 * follow the data here, which some unzippers only accept for DEFLATE.
 */
export function zipStream(
  entries: AsyncIterable<ZipEntry>,
): ReadableStream<Uint8Array> {
  const iterator = entries[Symbol.asyncIterator]();
  let zip: Zip;
  let current: { file: ZipDeflate; bytes: Uint8Array; offset: number } | null =
    null;
  let written = false;
  return new ReadableStream<Uint8Array>({
    start(controller) {
      zip = new Zip((err, chunk) => {
        if (err) throw err;
        if (chunk.length === 0) return;
        written = true;
        controller.enqueue(chunk);
      });
    },
    async pull(controller) {
      written = false;
      // A pull that writes nothing is not repeated, so go on until it does.
      while (!written) {
        if (!current) {
          const next = await iterator.next();
          if (next.done) {
            zip.end();
            controller.close();
            return;
          }
          const file = new ZipDeflate(next.value.name, {
            level: next.value.stored ? 0 : 6,
          });
          zip.add(file);
          current = { file, bytes: next.value.bytes, offset: 0 };
        }
        const { file, bytes, offset } = current;
        const end = Math.min(offset + SLICE_BYTES, bytes.length);
        const last = end === bytes.length;
        current = last ? null : { file, bytes, offset: end };
        file.push(bytes.subarray(offset, end), last);
      }
    },
    async cancel() {
      current = null;
      await iterator.return?.();
    },
  });
}
