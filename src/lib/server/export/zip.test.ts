import { strFromU8, unzipSync } from "fflate";
import { describe, expect, it } from "vitest";
import { zipStream, type ZipEntry } from "./zip";

/** Bytes that neither repeat nor compress away, the same in every run. */
function noise(length: number): Uint8Array {
  const out = new Uint8Array(length);
  let x = 2463534242;
  for (let i = 0; i < length; i++) {
    x ^= x << 13;
    x ^= x >>> 17;
    x ^= x << 5;
    out[i] = x & 0xff;
  }
  return out;
}

async function bytesOf(stream: ReadableStream<Uint8Array>) {
  return new Uint8Array(await new Response(stream).arrayBuffer());
}

async function* from(entries: ZipEntry[]) {
  yield* entries;
}

describe("zipStream", () => {
  it("round-trips stored and compressed entries of any size", async () => {
    const entries: ZipEntry[] = [
      { name: "empty.txt", bytes: new Uint8Array(0) },
      { name: "empty.pdf", bytes: new Uint8Array(0), stored: true },
      { name: "text.csv", bytes: new TextEncoder().encode("a;b\r\n") },
      { name: "documents/Zürich 1.pdf", bytes: noise(3_000_000), stored: true },
      { name: "big.pdf", bytes: noise(256 * 1024), stored: true },
      { name: "compressed.bin", bytes: noise(700_001) },
      { name: "small.pdf", bytes: noise(1), stored: true },
    ];
    const files = unzipSync(await bytesOf(zipStream(from(entries))));
    expect(Object.keys(files)).toEqual(entries.map((e) => e.name));
    for (const entry of entries) {
      expect(Buffer.compare(files[entry.name]!, entry.bytes), entry.name).toBe(
        0,
      );
    }
    expect(strFromU8(files["text.csv"]!)).toBe("a;b\r\n");
  });

  it("asks for the next entry only when the reader wants more", async () => {
    let asked = 0;
    let closed = false;
    async function* lazy() {
      try {
        while (asked < 50) {
          asked++;
          yield { name: `${asked}.pdf`, bytes: noise(600_000), stored: true };
        }
      } finally {
        closed = true;
      }
    }
    const reader = zipStream(lazy()).getReader();
    await reader.read();
    await new Promise((resolve) => setTimeout(resolve, 20));
    expect(asked).toBeLessThanOrEqual(2);
    await reader.cancel();
    expect(closed).toBe(true);
  });

  it("fails the download when reading the entries fails", async () => {
    async function* broken(): AsyncGenerator<ZipEntry> {
      yield { name: "a.txt", bytes: new Uint8Array(1) };
      throw new Error("boom");
    }
    await expect(bytesOf(zipStream(broken()))).rejects.toThrow("boom");
  });
});
