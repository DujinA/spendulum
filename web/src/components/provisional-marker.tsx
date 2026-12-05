import { Popover } from "radix-ui";
import { useState } from "react";

import { longDate } from "@/lib/dates";

// A tap shows the rate date, as iPhone has no hover tooltip, without opening the entry row the marker sits in.
export function ProvisionalMarker({ rateDate }: { rateDate: string | undefined }) {
  const [open, setOpen] = useState(false);
  const label = `uses rate from ${rateDate ? longDate(rateDate) : "an earlier day"}`;
  return (
    <Popover.Root open={open} onOpenChange={setOpen}>
      <Popover.Trigger
        aria-label={label}
        title={label}
        className="relative cursor-help after:absolute after:-inset-3"
        onClick={(event) => {
          event.preventDefault();
          event.stopPropagation();
          setOpen((o) => !o);
        }}
      >
        *
      </Popover.Trigger>
      <Popover.Portal>
        <Popover.Content
          side="top"
          sideOffset={6}
          collisionPadding={16}
          className="bg-popover text-popover-foreground z-50 rounded-md border px-3 py-2 text-sm shadow-md"
          onClick={(event) => {
            event.stopPropagation();
          }}
        >
          {label}
        </Popover.Content>
      </Popover.Portal>
    </Popover.Root>
  );
}
