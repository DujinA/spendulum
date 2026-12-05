import { longDate } from "@/lib/dates";

// A provisional conversion uses an earlier day's rate because its own date's rate is not published yet.
export function ProvisionalMarker({ rateDate }: { rateDate: string | undefined }) {
  const label = `uses rate from ${rateDate ? longDate(rateDate) : "an earlier day"}`;
  return (
    <span role="img" aria-label={label} title={label} className="cursor-help">
      *
    </span>
  );
}
