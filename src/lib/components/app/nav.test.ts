import { describe, expect, it } from "vitest";
import { parseNavOpen } from "./nav";

describe("parseNavOpen", () => {
  it("reads the unfolded groups", () => {
    expect(parseNavOpen("year-end.planning")).toEqual(["planning", "year-end"]);
  });

  it("ignores a missing cookie and unknown groups", () => {
    expect(parseNavOpen(undefined)).toEqual([]);
    expect(parseNavOpen("")).toEqual([]);
    expect(parseNavOpen("wealth.<script>")).toEqual(["wealth"]);
  });
});
