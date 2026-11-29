import { periodRange, type Period } from "@/lib/periods";

describe("period presets", () => {
  it.each<[Period, string, { from: string; to: string }]>([
    ["this-month", "2026-03-02", { from: "2026-03-01", to: "2026-03-31" }],
    ["this-month", "2028-02-10", { from: "2028-02-01", to: "2028-02-29" }],
    ["last-month", "2026-03-31", { from: "2026-02-01", to: "2026-02-28" }],
    ["last-month", "2026-01-15", { from: "2025-12-01", to: "2025-12-31" }],
    ["year-to-date", "2026-03-02", { from: "2026-01-01", to: "2026-03-31" }],
    ["year-to-date", "2026-12-31", { from: "2026-01-01", to: "2026-12-31" }],
    ["last-12-months", "2026-03-02", { from: "2025-03-01", to: "2026-02-28" }],
    ["last-12-months", "2026-01-01", { from: "2025-01-01", to: "2025-12-31" }],
  ])("%s on %s covers whole months, as #10 sets them", (period, today, range) => {
    expect(periodRange(period, today)).toEqual(range);
  });

  it("leaves All without bounds", () => {
    expect(periodRange(undefined, "2026-03-02")).toEqual({});
  });

  it("takes a custom range as given, to the day, with either end open", () => {
    expect(periodRange("custom", "2026-03-02", { from: "2026-02-10", to: "2026-02-20" })).toEqual({
      from: "2026-02-10",
      to: "2026-02-20",
    });
    expect(periodRange("custom", "2026-03-02", { from: "2026-02-10" })).toEqual({ from: "2026-02-10" });
    expect(periodRange("custom", "2026-03-02", {})).toEqual({});
  });
});
