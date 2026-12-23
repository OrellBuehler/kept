import { render } from "svelte/server";
import { describe, expect, it } from "vitest";
import { minor } from "$lib/money";
import SlipPicker from "./SlipPicker.svelte";

const slip = (number: number, over = {}) => ({
  number,
  page: number,
  amount: minor(100000),
  currency: "CHF",
  creditorName: "Example Energy Ltd",
  reference: null,
  message: `Instalment ${number}`,
  selected: false,
  billId: null,
  ...over,
});

const html = () =>
  render(SlipPicker, {
    props: {
      documentId: "doc 1",
      slips: [
        slip(1, { billId: "b1" }),
        slip(2, { selected: true }),
        slip(3, { amount: null }),
      ],
    },
  }).body;

describe("SlipPicker", () => {
  it("offers each slip as a link that fills the form from it", () => {
    const out = html();
    expect(out).toContain("This PDF has 3 payment slips");
    for (const n of [1, 2, 3]) {
      expect(out).toContain(`/bills/new?document=doc%201&amp;slip=${n}`);
      expect(out).toContain(`Instalment ${n}`);
    }
  });

  it("marks the chosen slip, slips with a bill and open amounts", () => {
    const out = html();
    expect(out.match(/aria-current="true"/g)).toHaveLength(1);
    expect(out.match(/Bill added/g)).toHaveLength(1);
    expect(out).toContain("No fixed amount");
  });
});
